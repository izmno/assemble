package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/runtime" // pragma: allowlist secret
)

func TestServiceListOrder(t *testing.T) {
	at := func(name string) int {
		t.Helper()
		for i, cmd := range serviceList {
			if cmd.name == name {
				return i
			}
		}
		t.Fatalf("missing %s", name)
		return -1
	}
	if at(runtime.Board) >= at(runtime.MCP) || at(runtime.MCP) >= at(runtime.Gateway) {
		t.Fatal("mcp must follow board and precede gateway")
	}
	if at("artifacts") >= at(runtime.Gateway) {
		t.Fatal("artifacts must precede gateway")
	}
}

func TestUsage(t *testing.T) {
	if code := dispatch(nil); code != 2 {
		t.Fatalf("no args: %d", code)
	}
	if code := dispatch([]string{"help"}); code != 0 {
		t.Fatalf("help: %d", code)
	}
	if code := dispatch([]string{"nope"}); code != 2 {
		t.Fatalf("unknown: %d", code)
	}
	if code := dispatch([]string{"all", "extra"}); code != 2 {
		t.Fatalf("all extra: %d", code)
	}
	if code := dispatch([]string{"gateway", "migrate"}); code != 2 {
		t.Fatalf("gateway migrate: %d", code)
	}
	if code := dispatch([]string{"accounts", "serve", "extra"}); code != 2 {
		t.Fatalf("extra arg: %d", code)
	}
	if code := dispatch([]string{"stations", "nope"}); code != 2 {
		t.Fatalf("stations nope: %d", code)
	}
}

func TestMigrateRejectsBadConfig(t *testing.T) {
	t.Setenv("ACCOUNTS_DB_DSN", "not a dsn")
	if code := dispatch([]string{"accounts", "migrate"}); code != 1 {
		t.Fatalf("accounts migrate: %d", code)
	}
}

func TestMCPDisabled(t *testing.T) {
	t.Setenv("MCP_PUBLIC_URL", "")
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	if code := dispatch([]string{"mcp", "migrate"}); code != 2 {
		t.Fatalf("migrate %d", code)
	}
	if code := dispatch([]string{"mcp", "healthcheck"}); code != 1 {
		t.Fatalf("healthcheck %d", code)
	}
	stderr := capture(t, &os.Stderr, func() {
		if code := dispatch([]string{"mcp"}); code != 1 {
			t.Fatalf("serve %d", code)
		}
	})
	if !strings.Contains(stderr, "MCP_PUBLIC_URL") {
		t.Fatalf("serve stderr %q", stderr)
	}
	stdout := capture(t, &os.Stdout, func() {
		if code := dispatch([]string{"help"}); code != 0 {
			t.Fatalf("help %d", code)
		}
	})
	if !strings.Contains(stdout, "mcp [serve|healthcheck]") || !strings.Contains(stdout, "MCP endpoint for AI assistants") {
		t.Fatalf("help:\n%s", stdout)
	}
}

func capture(t *testing.T, target **os.File, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := *target
	*target = w
	defer func() { *target = old }()
	fn()
	_ = w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestBoardMigrateRejectsBadConfig(t *testing.T) {
	t.Setenv("BOARD_DB_DSN", "not a dsn")
	if code := dispatch([]string{"board", "migrate"}); code != 1 {
		t.Fatalf("board migrate: %d", code)
	}
	if code := dispatch([]string{"board", "nope"}); code != 2 {
		t.Fatalf("board subcommand: %d", code)
	}
	t.Setenv("STATIONS_DB_DSN", "not a dsn")
	if code := dispatch([]string{"stations", "migrate"}); code != 1 {
		t.Fatalf("stations migrate: %d", code)
	}
}
