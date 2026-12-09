// Package inproc calls an http.Handler without leaving the process.
//
// All-in-one mode uses it so the gateway keeps its HTTP accounts client
// while accounts itself is not listening on a port. The transport never
// dials. BaseURL is only a valid absolute URL for the client to join paths
// to; the reserved .invalid TLD does not resolve.
package inproc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/go-chi/chi/v5"
)

// BaseURL is the origin passed to HTTP clients that use Transport.
const BaseURL = "http://inproc.invalid"

// Transport serves req with Handler.
type Transport struct {
	Handler http.Handler
}

// RoundTrip implements http.RoundTripper.
func (t Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.Handler == nil {
		return nil, errors.New("inproc: nil handler")
	}
	// The caller is often itself a chi router, which stores the matched route
	// on the request context. Chi will not match again when that value is
	// present, so the callee would answer 405. Hide it. Cancellation and
	// every other value stay.
	req = req.WithContext(hideValue(req.Context(), chi.RouteCtxKey))
	if req.Body != nil {
		defer req.Body.Close()
	}
	rec := httptest.NewRecorder()
	t.Handler.ServeHTTP(rec, req)
	return rec.Result(), nil
}

// hideValueCtx is a context that reports no value for one key.
type hideValueCtx struct {
	context.Context
	key any
}

func (h hideValueCtx) Value(key any) any {
	if key == h.key {
		return nil
	}
	return h.Context.Value(key)
}

// hideValue returns a context that reports no value for key.
func hideValue(ctx context.Context, key any) context.Context {
	return hideValueCtx{Context: ctx, key: key}
}

// Client is an HTTP client that serves h in-process.
func Client(h http.Handler) *http.Client {
	return &http.Client{
		Transport: Transport{Handler: h},
		Timeout:   10 * time.Second,
	}
}
