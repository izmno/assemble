package httpapi

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

// Bucket is the object store checked by /readyz.
type Bucket interface {
	Ping(ctx context.Context) error
}

// Server serves the artifacts API.
type Server struct {
	db     *sql.DB
	bucket Bucket
	ready  func() bool
	log    *slog.Logger
}

// New builds the handler. ready reports whether the process should take
// traffic; a nil ready func is treated as ready. db and bucket are checked
// by /readyz.
func New(db *sql.DB, bucket Bucket, ready func() bool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{db: db, bucket: bucket, ready: ready, log: log}
}

// Router is the HTTP handler, including logging and panic recovery.
func Router(h *Server) http.Handler {
	r := chi.NewRouter()
	r.Use(h.recover, h.logRequest)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	return HandlerWithOptions(h, ChiServerOptions{BaseRouter: r})
}

// Healthz implements ServerInterface.
func (h *Server) Healthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

// Readyz implements ServerInterface.
func (h *Server) Readyz(w http.ResponseWriter, r *http.Request) {
	if h.ready != nil && !h.ready() {
		writeNotReady(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if h.db == nil || h.db.PingContext(ctx) != nil {
		writeNotReady(w)
		return
	}
	if h.bucket == nil || h.bucket.Ping(ctx) != nil {
		writeNotReady(w)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

func writeNotReady(w http.ResponseWriter) {
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, "not ready\n")
}

func (h *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				h.log.Error("panic", "err", v)
				http.Error(w, "internal error\n", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (h *Server) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		level := slog.LevelInfo
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			level = slog.LevelDebug
		}
		h.log.Log(r.Context(), level, "request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration", time.Since(start).String(),
		)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.status = code
	w.wrote = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.wrote = true
	}
	return w.ResponseWriter.Write(b)
}

var _ ServerInterface = (*Server)(nil)
