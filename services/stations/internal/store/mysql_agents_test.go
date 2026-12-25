package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
)

func TestAgentsMigrationUpDown(t *testing.T) {
	db := reset(t)
	var lockRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM stations_agent_lock`).Scan(&lockRows); err != nil {
		t.Fatal(err)
	}
	if lockRows != 1 {
		t.Fatalf("lock rows %d", lockRows)
	}
	var tables int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name IN ('stations_agents', 'stations_agent_lock')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 2 {
		t.Fatalf("tables %d", tables)
	}
	var collation string
	if err := db.QueryRow(`
		SELECT table_collation FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name = 'stations_agents'`).Scan(&collation); err != nil {
		t.Fatal(err)
	}
	if collation != "utf8mb4_0900_as_ci" {
		t.Fatalf("collation %s", collation)
	}
	if err := apply(testDSN, false); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name IN ('stations_agents', 'stations_agent_lock')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatalf("tables left %d", tables)
	}
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLAgentsInsertListAndDuplicate(t *testing.T) {
	db := reset(t)
	svc := agents.New(NewAgents(db))
	ctx := context.Background()
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })
	name := strings.Repeat("ü", agents.MaxName)
	got, err := svc.Create(ctx, "  "+name+"  ", "  keep spaces  ")
	if err != nil {
		t.Fatal(err)
	}
	if utf8.RuneCountInString(got.Name) != agents.MaxName || got.Instructions != "  keep spaces  " || got.Revision != 1 {
		t.Fatalf("got %+v", got)
	}
	if _, err := svc.Create(ctx, "zebra", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "Alpha", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "beta", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "  ALPHA ", ""); !errors.Is(err, agents.ErrNameTaken) {
		t.Fatalf("dup %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 4 {
		t.Fatalf("list %+v %v", list, err)
	}
	if list[0].Name != "Alpha" || list[1].Name != "beta" || list[2].Name != "zebra" || list[3].Name != name {
		t.Fatalf("order %+v", list)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	again, err := agents.New(NewAgents(reopened)).List(ctx)
	if err != nil || len(again) != 4 || again[3].Name != name || again[3].Instructions != "  keep spaces  " {
		t.Fatalf("reopened %+v %v", again, err)
	}
	if !again[3].UpdatedAt.Equal(now) {
		t.Fatalf("updated %s", again[3].UpdatedAt)
	}
}

func TestMySQLAgentsLimitAndConcurrentCreates(t *testing.T) {
	db := reset(t)
	svc := agents.New(NewAgents(db))
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Create(ctx, "SameName", "")
		}(i)
	}
	close(start)
	wg.Wait()
	var created, taken int
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, agents.ErrNameTaken):
			taken++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if created != 1 || taken != 1 {
		t.Fatalf("created %d taken %d %v", created, taken, errs)
	}

	for i := 1; i < agents.MaxAgents-1; i++ {
		if _, err := svc.Create(ctx, fmt.Sprintf("N%03d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != agents.MaxAgents-1 {
		t.Fatalf("filled %d %v", len(list), err)
	}
	errs = make([]error, 2)
	start = make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Create(ctx, fmt.Sprintf("Race%d", i), "")
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, limit int
	for _, err := range errs {
		var invalid *agents.Invalid
		switch {
		case err == nil:
			ok++
		case errors.As(err, &invalid):
			limit++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || limit != 1 {
		t.Fatalf("ok %d limit %d %v", ok, limit, errs)
	}
	_, err = svc.Create(ctx, "SameName", "")
	var invalid *agents.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("limit before taken: %v", err)
	}
	list, err = svc.List(ctx)
	if err != nil || len(list) != agents.MaxAgents {
		t.Fatalf("len %d %v", len(list), err)
	}
}
