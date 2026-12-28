package board

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/runtime"                       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

// copyLegacyTexts stores every unlinked inline text in the artifacts
// service and records the reference on the version row. Already linked
// rows are skipped. Content is never written to the log.
func copyLegacyTexts(ctx context.Context, db *sql.DB, docs artifacts.Docs, log *slog.Logger) error {
	rows, err := store.ListLegacyTexts(ctx, db)
	if err != nil {
		return err
	}
	moved := 0
	for _, row := range rows {
		if docs == nil {
			return fmt.Errorf("artifact storage is unavailable")
		}
		id, version, err := docs.StoreMarkdown(ctx, row.CreatedBy, row.Content)
		if err != nil || id == "" || version < 1 {
			return fmt.Errorf("artifact storage is unavailable")
		}
		if err := store.LinkLegacyText(ctx, db, row.ID, id, version); err != nil {
			return err
		}
		moved++
	}
	if log != nil {
		log.Info("moved artifact texts", "count", moved)
	}
	return nil
}

// migrateBoard brings the schema up to date. Inline texts are copied to
// artifact storage after the reference columns exist and before the
// migration that drops those copies. When assemble all has not mounted
// artifacts yet, the copy waits until BeforeStart.
func migrateBoard(ctx context.Context, dsn string, db *sql.DB, docs artifacts.Docs, deps runtime.Deps, log *slog.Logger) (deferred bool, err error) {
	version, dirty, err := store.Version(dsn)
	if err != nil {
		return false, err
	}
	if dirty {
		return false, fmt.Errorf("migrate: dirty database version %d", version)
	}
	if version < store.ArtifactRefsVersion {
		if err := store.MigrateTo(dsn, store.ArtifactRefsVersion); err != nil {
			return false, err
		}
	}
	pending, err := store.ListLegacyTexts(ctx, db)
	if err != nil {
		return false, err
	}
	if len(pending) > 0 && artifactsNotReady(docs, deps) {
		return true, nil
	}
	if err := copyLegacyTexts(ctx, db, docs, log); err != nil {
		return false, err
	}
	if err := store.Migrate(dsn); err != nil {
		return false, err
	}
	return false, nil
}

func artifactsNotReady(docs artifacts.Docs, deps runtime.Deps) bool {
	if deps.Handlers == nil {
		return false
	}
	if docs == nil {
		return true
	}
	return deps.Handler("artifacts") == nil
}

func finishLegacyMigration(ctx context.Context, dsn string, db *sql.DB, docs artifacts.Docs, log *slog.Logger) error {
	if err := copyLegacyTexts(ctx, db, docs, log); err != nil {
		return err
	}
	return store.Migrate(dsn)
}

func deferLegacyMigration(a *app.App, dsn string, db *sql.DB, docs artifacts.Docs, log *slog.Logger, h http.Handler) http.Handler {
	var once sync.Once
	var onceErr error
	finish := func(ctx context.Context) error {
		once.Do(func() {
			onceErr = finishLegacyMigration(ctx, dsn, db, docs, log)
		})
		return onceErr
	}
	if a != nil {
		a.BeforeStart(finish)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := finish(r.Context()); err != nil {
			if log != nil {
				log.Error("legacy artifact texts", "err", err)
			}
			http.Error(w, "not ready\n", http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	})
}
