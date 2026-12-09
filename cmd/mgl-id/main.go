package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/amjil/mgl-id/internal/config"
	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/account"
	"github.com/amjil/mgl-id/internal/domain/oauth"
	"github.com/amjil/mgl-id/internal/domain/policy"
	httpapi "github.com/amjil/mgl-id/internal/http"
	"github.com/amjil/mgl-id/internal/mail"
	"github.com/amjil/mgl-id/internal/worker"
)

func main() {
	migrateOnly := flag.Bool("migrate", false, "run goose + River migrations and exit")
	seedOnly := flag.Bool("seed", false, "seed OAuth clients and exit")
	rotateKeys := flag.Bool("rotate-signing-key", false, "rotate OIDC RSA signing key and exit")
	jwksOverlap := flag.Duration("jwks-overlap", time.Hour, "overlap window for retired JWKS public keys")
	keyOut := flag.String("key-out", "", "write new RSA PEM to this path (default: OIDC_RSA_PRIVATE_KEY_FILE)")
	migrationsDir := flag.String("migrations", defaultMigrationsDir(), "path to goose SQL migrations")
	staticDir := flag.String("static", defaultStaticDir(), "path to static assets")
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	if *jwksOverlap == time.Hour && cfg.JWKSOverlapSecs > 0 {
		*jwksOverlap = time.Duration(cfg.JWKSOverlapSecs) * time.Second
	}

	if *migrateOnly {
		mustDB(cfg)
		if err := db.MigrateUp(cfg.DatabaseURL, *migrationsDir); err != nil {
			slog.Error("migrate", "err", err)
			os.Exit(1)
		}
		if err := worker.Migrate(context.Background(), cfg.DatabaseURL); err != nil {
			slog.Error("river migrate", "err", err)
			os.Exit(1)
		}
		slog.Info("migrations applied", "dir", *migrationsDir, "river", true)
		return
	}

	if *seedOnly {
		sqlDB := mustOpen(cfg)
		defer sqlDB.Close()
		store := &db.Store{DB: sqlDB}
		admin, err := account.SeedAdminUser(context.Background(), store)
		if err != nil {
			slog.Error("seed admin", "err", err)
			os.Exit(1)
		}
		slog.Info("admin user", "username", admin.Username, "password", admin.Password, "created", admin.Created)
		if err := (&policy.Service{Store: store}).EnsureDefaultRoles(context.Background()); err != nil {
			slog.Error("seed roles", "err", err)
			os.Exit(1)
		}

		repo := &oauth.ClientRepo{DB: sqlDB}
		seeded, err := oauth.SeedProductClients(context.Background(), repo)
		if err != nil {
			slog.Error("seed", "err", err)
			os.Exit(1)
		}
		for _, c := range seeded {
			slog.Info("oauth client", "name", c.Name, "id", c.ID, "secret", c.Secret)
		}
		return
	}

	if *rotateKeys {
		sqlDB := mustOpen(cfg)
		defer sqlDB.Close()
		result, err := oauth.RotateSigningKey(context.Background(), sqlDB, *jwksOverlap, *keyOut)
		if err != nil {
			slog.Error("rotate signing key", "err", err)
			os.Exit(1)
		}
		slog.Info("signing key rotated",
			"old_kid", result.OldKeyID,
			"new_kid", result.NewKeyID,
			"overlap_until", result.ExpiresAt.Format(time.RFC3339),
			"key_file", result.KeyFile,
		)
		if result.KeyFile == "" {
			fmt.Fprintln(os.Stdout, result.NewPEMP)
			slog.Info("set OIDC_RSA_PRIVATE_KEY or write the PEM above to OIDC_RSA_PRIVATE_KEY_FILE, then restart")
		} else {
			slog.Info("restart the server to load the new signing key")
		}
		return
	}

	mailer := mail.New(cfg.SMTP)
	if cfg.SMTP.Host != "" {
		slog.Info("mailer", "driver", "smtp", "host", cfg.SMTP.Host, "port", cfg.SMTP.Port, "from", cfg.SMTP.From)
	} else {
		slog.Info("mailer", "driver", "log")
	}

	var sqlDB *sql.DB
	if cfg.DatabaseURL != "" {
		sqlDB, err = db.Open(cfg.DatabaseURL)
		if err != nil {
			slog.Error("database", "err", err)
			os.Exit(1)
		}
		defer sqlDB.Close()

		if os.Getenv("AUTO_MIGRATE") == "true" {
			if err := db.MigrateUp(cfg.DatabaseURL, *migrationsDir); err != nil {
				slog.Error("auto-migrate", "err", err)
				os.Exit(1)
			}
			slog.Info("auto-migrate ok", "dir", *migrationsDir)
		}
	} else {
		slog.Warn("DATABASE_URL unset; auth/oidc need a database")
	}

	store, accounts, sessions, mfaSvc, auditSvc, reviews, policies := httpapi.NewServices(sqlDB, cfg)
	if policies != nil {
		if err := policies.EnsureDefaultRoles(context.Background()); err != nil {
			slog.Warn("ensure roles (run migrations if tables missing)", "err", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var jobs *worker.Client
	riverOK := false
	if sqlDB != nil {
		if err := worker.Migrate(ctx, cfg.DatabaseURL); err != nil {
			slog.Error("river migrate", "err", err)
			os.Exit(1)
		}
		jobs, err = worker.Start(ctx, cfg.DatabaseURL, worker.Deps{
			SQLDB:    sqlDB,
			Store:    store,
			Accounts: accounts,
			Mailer:   mailer,
		})
		if err != nil {
			slog.Error("river start", "err", err)
			os.Exit(1)
		}
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := jobs.Stop(stopCtx); err != nil {
				slog.Error("river stop", "err", err)
			}
		}()
		riverOK = true
		slog.Info("river ready", "queues", "default,mailers")
	}

	var provider *oauth.Provider
	if sqlDB != nil {
		key, err := oauth.LoadOrGenerateRSAKey()
		if err != nil {
			slog.Error("rsa key", "err", err)
			os.Exit(1)
		}
		clients := &oauth.ClientRepo{DB: sqlDB}
		consents := &oauth.ConsentRepo{DB: sqlDB}
		provider, err = oauth.NewProvider(cfg.Issuer, key, sqlDB, clients, consents, cfg.HMACSecret)
		if err != nil {
			slog.Error("oauth provider", "err", err)
			os.Exit(1)
		}
		if os.Getenv("AUTO_SEED") == "true" {
			admin, err := account.SeedAdminUser(context.Background(), store)
			if err != nil {
				slog.Error("seed admin", "err", err)
				os.Exit(1)
			}
			slog.Info("admin user", "username", admin.Username, "password", admin.Password, "created", admin.Created)
			seeded, err := oauth.SeedProductClients(context.Background(), clients)
			if err != nil {
				slog.Error("seed", "err", err)
				os.Exit(1)
			}
			for _, c := range seeded {
				slog.Info("oauth client", "name", c.Name, "id", c.ID, "secret", c.Secret)
			}
		}
		nClients, err := provider.ClientCount(context.Background())
		if err != nil {
			slog.Error("list clients", "err", err)
			os.Exit(1)
		}
		slog.Info("oidc ready", "kid", provider.KeyID, "clients", nClients, "token_store", "postgres")
	}

	var mailQueue worker.MailQueue
	if jobs != nil {
		mailQueue = jobs
	}

	deps := httpapi.Deps{
		Cfg:      cfg,
		DB:       sqlDB,
		Store:    store,
		Accounts: accounts,
		Sessions: sessions,
		MFA:      mfaSvc,
		Audit:    auditSvc,
		Reviews:  reviews,
		Policies: policies,
		OAuth:    provider,
		Mail:     mailer,
		Jobs:     mailQueue,
		RiverOK:  riverOK,
		StaticFS: http.Dir(*staticDir),
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouter(deps),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		slog.Info("listening", "addr", cfg.HTTPAddr, "issuer", cfg.Issuer, "env", cfg.Env, "static", *staticDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("shutdown", "err", err)
	}
	slog.Info("stopped")
}

func mustDB(cfg config.Config) {
	if cfg.DatabaseURL == "" {
		slog.Error("DATABASE_URL is required")
		os.Exit(1)
	}
}

func mustOpen(cfg config.Config) *sql.DB {
	mustDB(cfg)
	sqlDB, err := db.Open(cfg.DatabaseURL)
	if err != nil {
		slog.Error("database", "err", err)
		os.Exit(1)
	}
	return sqlDB
}

func defaultMigrationsDir() string {
	return firstExistingDir("sql/schema", filepath.Join("go", "sql", "schema"))
}

func defaultStaticDir() string {
	return firstExistingDir("static", filepath.Join("go", "static"))
}

func firstExistingDir(candidates ...string) string {
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return candidates[0]
}
