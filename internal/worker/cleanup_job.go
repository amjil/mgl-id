package worker

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/account"
	"github.com/amjil/mgl-id/internal/domain/oauth"
	"github.com/riverqueue/river"
)

// CleanupExpiredArgs is a periodic maintenance job.
type CleanupExpiredArgs struct{}

func (CleanupExpiredArgs) Kind() string { return "cleanup_expired" }

func (CleanupExpiredArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3}
}

// CleanupExpiredWorker purges due deletions, retired JWKS keys, and stale auth rows.
type CleanupExpiredWorker struct {
	river.WorkerDefaults[CleanupExpiredArgs]
	DB       *sql.DB
	Store    *db.Store
	Accounts *account.Service
}

func (w *CleanupExpiredWorker) Work(ctx context.Context, _ *river.Job[CleanupExpiredArgs]) error {
	if w.Accounts != nil {
		n, err := w.Accounts.PurgeDueDeletions(ctx, 100)
		if err != nil {
			return err
		}
		if n > 0 {
			slog.Info("purged deleted accounts", "count", n)
		}
	}
	if w.DB != nil {
		n, err := oauth.CleanupExpiredRetiredJWKs(ctx, w.DB)
		if err != nil {
			return err
		}
		if n > 0 {
			slog.Info("cleaned retired jwks", "count", n)
		}
	}
	if w.Store != nil {
		sessions, resets, initiations, err := w.Store.CleanupExpiredAuthData(ctx)
		if err != nil {
			return err
		}
		if sessions+resets+initiations > 0 {
			slog.Info("cleaned auth data",
				"sessions", sessions,
				"password_resets", resets,
				"link_initiations", initiations,
			)
		}
	}
	return nil
}
