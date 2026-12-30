// Package board runs the board service.
//
// Run listens on BOARD_HTTP_ADDR. Mount registers the database on a shared
// groundwork app and returns the HTTP handler for in-process callers. Mount
// does not open a port: assemble all is the only public listener, and that
// listener is the gateway.
//
// BOARD_DB_DSN may name a database of its own or one shared with the other
// services. The migrations do not depend on any other service's schema.
//
// Creator names come from the accounts API. Run expects
// BOARD_ACCOUNTS_BASE_URL; Mount, used by assemble all, calls the in-process
// accounts handler instead and does not read it.
//
// Submit stores Markdown in the artifacts service. Reads fetch the pinned
// version from that service. Run expects BOARD_ARTIFACTS_BASE_URL.
// assemble all ignores that variable and calls the in-process artifacts
// handler on first use.
package board

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                           // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/inproc"                            // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime"                           // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/accounts"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifactstore" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/changes"       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/config"        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/decisions"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/flags"         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/links"         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"          // pragma: allowlist secret
)

// Run serves the board HTTP API until the process is signaled.
func Run() {
	logger := runtime.ProcessLogger()
	slog.SetDefault(logger)
	app.Main(func(ctx context.Context, a *app.App) error {
		h, cfg, err := setup(ctx, a, runtime.Deps{})
		if err != nil {
			return err
		}
		a.Add(httpsvc.New("http", cfg.HTTP.Addr, h))
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(runtime.DrainDelay))
}

// Mount prepares the board service on a and returns its API handler. The
// handler is not listening; callers in the same process use it through
// pkg/inproc. deps must already hold the accounts handler.
func Mount(ctx context.Context, a *app.App, deps runtime.Deps) (http.Handler, error) {
	h, _, err := setup(ctx, a, deps)
	return h, err
}

// Migrate applies the SQL migrations and returns.
func Migrate() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := store.Open(cfg.DB.DSN)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := store.Wait(context.Background(), db, 60*time.Second); err != nil {
		return err
	}
	docs, err := migrateDocs(cfg)
	if err != nil {
		return err
	}
	log := runtime.Logger(runtime.Board, cfg.Log.Level)
	deferred, err := migrateBoard(context.Background(), cfg.DB.DSN, db, docs, runtime.Deps{}, log)
	if err != nil {
		return err
	}
	if deferred {
		return finishLegacyMigration(context.Background(), cfg.DB.DSN, db, docs, log)
	}
	return nil
}

// migrateDocs returns an artifacts client when BOARD_ARTIFACTS_BASE_URL is
// set. A missing URL is allowed until a legacy inline text has to move.
func migrateDocs(cfg config.Config) (artifacts.Docs, error) {
	if cfg.Artifacts.BaseURL == "" {
		return nil, nil
	}
	if err := artifactsBaseURL(cfg.Artifacts.BaseURL); err != nil {
		return nil, err
	}
	return artifactstore.New(cfg.Artifacts.BaseURL, runtime.Logger(runtime.Board, cfg.Log.Level)), nil
}

// Healthcheck exits successfully when this process's /readyz returns 200.
func Healthcheck() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	return httpsvc.Probe(cfg.HTTP.Addr)
}

func setup(ctx context.Context, a *app.App, deps runtime.Deps) (http.Handler, config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, config.Config{}, err
	}
	log := runtime.Logger(runtime.Board, cfg.Log.Level)
	users, err := accountsClient(cfg, deps, log)
	if err != nil {
		return nil, config.Config{}, err
	}
	docs, err := artifactsDocs(cfg, deps, log)
	if err != nil {
		return nil, config.Config{}, err
	}
	db, err := store.Open(cfg.DB.DSN)
	if err != nil {
		return nil, config.Config{}, err
	}
	if err := store.Wait(ctx, db, 60*time.Second); err != nil {
		_ = db.Close()
		return nil, config.Config{}, err
	}
	deferred, err := migrateBoard(ctx, cfg.DB.DSN, db, docs, deps, log)
	if err != nil {
		_ = db.Close()
		return nil, config.Config{}, err
	}
	svc := items.New(store.NewMySQL(db), users)
	msgs := messages.New(store.NewMessages(db), users)
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(docs)
	line := stationsClient(cfg, deps, log)
	projStore := store.NewProjects(db)
	arts.SetProjectLines(projStore)
	if line != nil {
		svc.SetStations(allStationIDs{line})
		arts.SetStations(line)
	}
	revs := review.New(store.NewReviews(db), users, line)
	decs := decisions.New(store.NewDecisions(db), users)
	// A missing stations client is an untyped nil. A typed nil would panic.
	var catalog work.Stations
	if src, ok := line.(work.Stations); ok {
		catalog = src
	}
	jobs := work.New(store.NewWork(db), catalog, users)
	jobs.SetDocs(docs)
	feed := changes.New(store.NewChangeFeed(db))
	edges := links.New(store.NewMySQL(db), users)
	proj := projects.New(projStore)
	if src, ok := line.(projects.Lines); ok {
		proj.SetLines(src)
	}
	handler := httpapi.Router(httpapi.New(svc, msgs, arts, revs, db, func() bool {
		return a.State() == app.StateRunning
	}, log).WithDecisions(decs).WithWork(jobs).WithClaims(newClaims(db, users, line)).WithChanges(feed).WithLinks(edges).WithFlags(flags.New(store.NewFlags(db), users)).WithProjects(proj))
	if deferred {
		handler = deferLegacyMigration(a, cfg.DB.DSN, db, docs, log, handler)
	}
	// The pool is registered before HTTP so it stops last, after requests drain.
	a.Add(app.FromCloser("mysql-board", db))
	return handler, cfg, nil
}

// stationsClient prefers the in-process stations handler. A nil return is an
// untyped nil: a nil *stations.Client must not be stored in an interface,
// or a method call would panic on the typed nil.
func stationsClient(cfg config.Config, deps runtime.Deps, log *slog.Logger) review.Line {
	if h := deps.Handler(runtime.Stations); h != nil {
		log.Info("stations client", "mode", "in-process")
		return stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	}
	if cfg.Stations.BaseURL == "" {
		log.Warn("stations line is unavailable")
		return nil
	}
	log.Info("stations client", "mode", "http")
	return stations.New(cfg.Stations.BaseURL)
}

// allStationIDs lets item create accept a station of any stored line.
// Inbox submit and claims read the item's start line, which is the first
// line when the item has no project line.
type allStationIDs struct{ src review.Line }

func (a allStationIDs) Line(ctx context.Context) ([]string, error) {
	list, err := a.src.Stations(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, station := range list {
		ids[i] = station.ID
	}
	return ids, nil
}

// newClaims keeps a missing stations client as an untyped nil.
func newClaims(db *sql.DB, users *accounts.Client, line review.Line) *claims.Service {
	var gates claims.Stations
	if src, ok := line.(claims.Stations); ok {
		gates = src
	}
	svc := claims.New(store.NewClaims(db), users, gates)
	svc.SetProjectLines(store.NewProjects(db))
	return svc
}

// artifactsDocs prefers a lazy in-process lookup. assemble all mounts board
// before artifacts, so the handler is resolved on first submit. Standalone
// board requires BOARD_ARTIFACTS_BASE_URL.
func artifactsDocs(cfg config.Config, deps runtime.Deps, log *slog.Logger) (artifacts.Docs, error) {
	if deps.Handlers != nil {
		log.Info("artifacts client", "mode", "in-process")
		return artifactstore.NewLazy(deps, log), nil
	}
	if err := artifactsBaseURL(cfg.Artifacts.BaseURL); err != nil {
		return nil, err
	}
	log.Info("artifacts client", "mode", "http")
	return artifactstore.New(cfg.Artifacts.BaseURL, log), nil
}

func artifactsBaseURL(raw string) error {
	if raw == "" {
		return errors.New("board requires BOARD_ARTIFACTS_BASE_URL when it runs on its own")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("BOARD_ARTIFACTS_BASE_URL must be an absolute http or https URL")
	}
	return nil
}

func accountsClient(cfg config.Config, deps runtime.Deps, log *slog.Logger) (*accounts.Client, error) {
	if h := deps.Handler(runtime.Accounts); h != nil {
		log.Info("accounts client", "mode", "in-process")
		return accounts.NewWithClient(inproc.BaseURL, inproc.Client(h)), nil
	}
	if cfg.Accounts.BaseURL == "" {
		return nil, errors.New("board requires BOARD_ACCOUNTS_BASE_URL when it runs on its own")
	}
	log.Info("accounts client", "mode", "http")
	return accounts.New(cfg.Accounts.BaseURL), nil
}
