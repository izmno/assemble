package mcp_test

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/groundwork/app"         // pragma: allowlist secret
	"github.com/Izmno/groundwork/app/apptest" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/runtime"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp" // pragma: allowlist secret
)

func TestMountDisabledOpensNoListener(t *testing.T) {
	a := mount(t, "")
	if len(services(t, a)) != 0 {
		t.Fatal("listener registered while MCP_PUBLIC_URL is unset")
	}
}

func TestMountDiscover(t *testing.T) {
	a := mount(t, "http://127.0.0.1:9/mcp")
	stop := apptest.Start(t, a)
	defer stop()
	addr := ""
	for _, svc := range services(t, a) {
		if s, ok := svc.(interface{ Addr() string }); ok {
			addr = s.Addr()
		}
	}
	if addr == "" {
		t.Fatal("listener did not bind")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"server/discover","id":"1"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"name":"assemble"`) {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
}

func mount(t *testing.T, publicURL string) *app.App {
	t.Helper()
	t.Setenv("MCP_PUBLIC_URL", publicURL)
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	t.Setenv("MCP_HTTP_ADDR", "127.0.0.1:0")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	h, err := mcp.Mount(context.Background(), a, runtime.Deps{})
	if err != nil || h != nil {
		t.Fatalf("handler %v err %v", h, err)
	}
	return a
}

func services(t *testing.T, a *app.App) []app.Service {
	t.Helper()
	v := reflect.ValueOf(a).Elem().FieldByName("services")
	out := reflect.NewAt(v.Type(), v.Addr().UnsafePointer()).Elem().Interface()
	svcs, ok := out.([]app.Service)
	if !ok {
		t.Fatalf("services %T", out)
	}
	return svcs
}
