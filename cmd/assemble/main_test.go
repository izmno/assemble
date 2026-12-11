package main

import (
	"testing"
)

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
