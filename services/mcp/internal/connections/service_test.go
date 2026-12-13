package connections_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/mcp/internal/connections"                 // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/connections/connectionstest" // pragma: allowlist secret
)

func TestClientKeys(t *testing.T) {
	long := strings.Repeat("a", 129)
	sum := sha256.Sum256([]byte(long))
	for _, tc := range []struct{ in, want string }{
		{"", "oauth:unknown"},
		{"app", "oauth:app"},
		{strings.Repeat("b", 128), "oauth:" + strings.Repeat("b", 128)},
		{long, "oauth:" + hex.EncodeToString(sum[:])},
	} {
		if got := connections.OAuthClient(tc.in); got != tc.want {
			t.Fatalf("%q %q", got, tc.want)
		}
	}
	if connections.APIKeyClient("kid") != "key:kid" {
		t.Fatal(connections.APIKeyClient("kid"))
	}
}

func TestObserve(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	svc := connections.New(connectionstest.New(), func() time.Time { return clock })
	const user, other = "11111111-1111-4111-8111-111111111111", "44444444-4444-4444-8444-444444444444"
	key := connections.OAuthClient("app")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	got := func() connections.Record { t.Helper(); return find(t, svc, user, key) }
	must(svc.Observe(ctx, user, connections.Client{Key: key, IssuedAt: clock}))
	g := got()
	if g.ClientName != "Unknown client" || g.ClientVersion != "" || !g.ConnectedAt.Equal(clock) || !g.LastActivityAt.Equal(clock) {
		t.Fatalf("first %+v", g)
	}
	id, connected := g.ID, g.ConnectedAt
	name, version := strings.Repeat("名", 130), strings.Repeat("版", 80)
	must(svc.Observe(ctx, user, connections.Client{Key: key, Name: " " + name + " ", Version: " " + version, IssuedAt: clock}))
	g = got()
	if g.ID != id || !g.ConnectedAt.Equal(connected) || utf8.RuneCountInString(g.ClientName) != 120 || utf8.RuneCountInString(g.ClientVersion) != 64 || g.ClientName != string([]rune(name)[:120]) || g.ClientVersion != string([]rune(version)[:64]) {
		t.Fatalf("truncated %+v", g)
	}
	clock = clock.Add(time.Minute - time.Second)
	must(svc.Observe(ctx, user, connections.Client{Key: key, Name: name, Version: version, IssuedAt: clock}))
	if g = got(); !g.LastActivityAt.Equal(connected) {
		t.Fatalf("throttled %+v", g)
	}
	clock = g.LastActivityAt.Add(connections.Throttle)
	must(svc.Observe(ctx, user, connections.Client{Key: key, Name: name, Version: version, IssuedAt: clock}))
	if g = got(); !g.ConnectedAt.Equal(connected) || !g.LastActivityAt.Equal(clock) {
		t.Fatalf("after minute %+v", g)
	}
	clock = clock.Add(time.Second)
	must(svc.Observe(ctx, user, connections.Client{Key: key, Name: name, Version: "next", IssuedAt: clock}))
	if g = got(); g.ClientVersion != "next" || !g.LastActivityAt.Equal(clock) || !g.ConnectedAt.Equal(connected) {
		t.Fatalf("version %+v", g)
	}
	clock = clock.Add(connections.Throttle)
	must(svc.Observe(ctx, user, connections.Client{Key: key, Name: " ", Version: "", IssuedAt: clock}))
	if g = got(); g.ClientName != string([]rune(name)[:120]) || g.ClientVersion != "next" || !g.ConnectedAt.Equal(connected) || !g.LastActivityAt.Equal(clock) {
		t.Fatalf("empty %+v", g)
	}
	must(svc.Observe(ctx, user, connections.Client{Key: connections.OAuthClient("other"), Name: "Other", Version: "1", IssuedAt: clock}))
	must(svc.Observe(ctx, other, connections.Client{Key: key, Name: "Elsewhere", Version: "1", IssuedAt: clock}))
	listed, err := svc.List(ctx, user)
	must(err)
	elsewhere, err := svc.List(ctx, other)
	must(err)
	if len(listed) != 2 || len(elsewhere) != 1 || elsewhere[0].ClientName != "Elsewhere" {
		t.Fatalf("second record %d %d", len(listed), len(elsewhere))
	}
	endedAt := clock
	must(svc.End(ctx, user, id))
	for _, tc := range []struct {
		name, uid, id string
	}{{"ended", user, id}, {"unknown", user, "99999999-9999-4999-8999-999999999999"}, {"other", user, elsewhere[0].ID}} {
		if err := svc.End(ctx, tc.uid, tc.id); !errors.Is(err, connections.ErrNotFound) {
			t.Fatalf("%s %v", tc.name, err)
		}
	}
	for _, issued := range []time.Time{endedAt.Add(-time.Hour), endedAt, {}} {
		if err := svc.Observe(ctx, user, connections.Client{Key: key, Name: "Codex", Version: "9", IssuedAt: issued}); !errors.Is(err, connections.ErrEnded) {
			t.Fatalf("issued %s %v", issued, err)
		}
	}
	must(svc.Observe(ctx, user, connections.Client{Key: key, Name: "Codex", Version: "9", IssuedAt: endedAt.Add(time.Second)}))
	if g = got(); g.ID != id || !g.ConnectedAt.Equal(endedAt) || g.ClientName != "Codex" {
		t.Fatalf("relist %+v", g)
	}
	if err := svc.Observe(ctx, user, connections.Client{Key: key, IssuedAt: endedAt}); !errors.Is(err, connections.ErrEnded) {
		t.Fatalf("older still %v", err)
	}
	clock = clock.Add(connections.IdleLimit + time.Second)
	if listed, err = svc.List(ctx, user); err != nil || len(listed) != 0 {
		t.Fatalf("idle %v %d", err, len(listed))
	}
	if err := svc.End(ctx, user, id); !errors.Is(err, connections.ErrNotFound) {
		t.Fatalf("idle end %v", err)
	}
	must(svc.Observe(ctx, user, connections.Client{Key: key, Name: "Again", Version: "1", IssuedAt: clock}))
	if g = got(); !g.ConnectedAt.Equal(clock) {
		t.Fatalf("restart %+v", g)
	}
}

func TestListOrderAndLimit(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	svc := connections.New(connectionstest.New(), func() time.Time { return clock })
	const user = "11111111-1111-4111-8111-111111111111"
	var oldest string
	for i := 0; i < connections.MaxList+1; i++ {
		if i != 2 {
			clock = clock.Add(time.Millisecond)
		}
		key := connections.OAuthClient(strconv.Itoa(i))
		if err := svc.Observe(ctx, user, connections.Client{Key: key, Name: key, Version: "1", IssuedAt: clock}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			oldest = find(t, svc, user, key).ID
		}
	}
	listed, err := svc.List(ctx, user)
	if err != nil || len(listed) != connections.MaxList || listed[0].ClientKey != connections.OAuthClient("50") {
		t.Fatalf("%v %d", err, len(listed))
	}
	for i, rec := range listed {
		if rec.ID == oldest {
			t.Fatal("oldest listed")
		}
		if i > 0 && (listed[i-1].LastActivityAt.Before(rec.LastActivityAt) || (listed[i-1].LastActivityAt.Equal(rec.LastActivityAt) && listed[i-1].ID > rec.ID)) {
			t.Fatalf("order %+v %+v", listed[i-1], rec)
		}
	}
}

func find(t *testing.T, svc *connections.Service, user, key string) connections.Record {
	t.Helper()
	recs, err := svc.List(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range recs {
		if rec.ClientKey == key {
			return rec
		}
	}
	t.Fatalf("missing %s", key)
	return connections.Record{}
}
