package httpsvc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret
)

// Server is an HTTP server that groundwork starts and stops.
// Start returns once the listener is open. Stop shuts the server down with
// the context it is given, which carries the service's own deadline.
type Server struct {
	name string
	srv  *http.Server

	mu   sync.RWMutex
	addr string
}

// New builds a server that listens on addr. addr may be ":8080" or
// "127.0.0.1:0". The name is used in lifecycle logs.
func New(name, addr string, h http.Handler) *Server {
	if name == "" {
		name = "http"
	}
	return &Server{
		name: name,
		srv: &http.Server{
			Addr:              addr,
			Handler:           h,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       60 * time.Second,
		},
	}
}

// Name returns the service name.
func (s *Server) Name() string { return s.name }

// Addr returns the address the server is listening on.
// It is empty until Start succeeds. A wildcard port is resolved to the
// actual port.
func (s *Server) Addr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.addr
}

// Start opens the listener and serves in the background.
// A serve error other than a clean shutdown stops the process.
func (s *Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.srv.Addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.srv.Addr, err)
	}
	s.mu.Lock()
	s.addr = ln.Addr().String()
	s.mu.Unlock()

	// WithoutCancel keeps app.Fail reachable if a start timeout cancels ctx
	// when Start returns. Stop cancels in-flight requests via Shutdown.
	runCtx := context.WithoutCancel(ctx)
	go func() {
		err := s.srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			app.Fail(runCtx, fmt.Errorf("http serve: %w", err))
		}
	}()
	return nil
}

// Stop drains in-flight requests and closes the listener.
func (s *Server) Stop(ctx context.Context) error {
	if err := s.srv.Shutdown(ctx); err != nil {
		return fmt.Errorf("http shutdown: %w", err)
	}
	return nil
}

// Probe calls the readiness endpoint on addr and returns an error when the
// response is not 200. A leading colon, as in ":8080", is treated as
// 127.0.0.1.
func Probe(addr string) error {
	host := addr
	if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+"/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readyz status %d", resp.StatusCode)
	}
	return nil
}
