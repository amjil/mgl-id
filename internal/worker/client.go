package worker

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/account"
	"github.com/amjil/mgl-id/internal/mail"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Client wraps a River client for enqueue + background work.
type Client struct {
	River *river.Client[pgx.Tx]
	Pool  *pgxpool.Pool
}

// MailQueue enqueues outbound email jobs.
type MailQueue interface {
	EnqueueMail(ctx context.Context, msg mail.Message) error
}

// Deps wires workers that need app services.
type Deps struct {
	SQLDB    *sql.DB
	Store    *db.Store
	Accounts *account.Service
	Mailer   mail.Mailer
}

// Migrate applies River's schema migrations (safe to re-run).
func Migrate(ctx context.Context, databaseURL string) error {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("river migrate pool: %w", err)
	}
	defer pool.Close()

	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("river migrator: %w", err)
	}
	res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, &rivermigrate.MigrateOpts{})
	if err != nil {
		return fmt.Errorf("river migrate: %w", err)
	}
	_ = res
	return nil
}

// Start builds a River client, registers workers, and starts processing.
func Start(ctx context.Context, databaseURL string, deps Deps) (*Client, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("river pool: %w", err)
	}

	workers := river.NewWorkers()
	river.AddWorker(workers, &DeliverEmailWorker{Mailer: deps.Mailer})
	river.AddWorker(workers, &CleanupExpiredWorker{
		DB:       deps.SQLDB,
		Store:    deps.Store,
		Accounts: deps.Accounts,
	})

	riverClient, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 10},
			QueueMailers:       {MaxWorkers: 5},
		},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(
				river.PeriodicInterval(time.Hour),
				func() (river.JobArgs, *river.InsertOpts) {
					return CleanupExpiredArgs{}, nil
				},
				&river.PeriodicJobOpts{RunOnStart: true},
			),
		},
	})
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("river client: %w", err)
	}

	if err := riverClient.Start(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("river start: %w", err)
	}

	return &Client{River: riverClient, Pool: pool}, nil
}

// EnqueueMail inserts a deliver_email job.
func (c *Client) EnqueueMail(ctx context.Context, msg mail.Message) error {
	if c == nil || c.River == nil {
		return fmt.Errorf("river client not started")
	}
	_, err := c.River.Insert(ctx, DeliverEmailArgs{
		To:       msg.To,
		Subject:  msg.Subject,
		TextBody: msg.Body,
	}, nil)
	return err
}

// Stop gracefully stops River and closes the pool.
func (c *Client) Stop(ctx context.Context) error {
	if c == nil {
		return nil
	}
	var first error
	if c.River != nil {
		if err := c.River.Stop(ctx); err != nil && first == nil {
			first = err
		}
	}
	if c.Pool != nil {
		c.Pool.Close()
	}
	return first
}
