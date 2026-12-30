package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"    // pragma: allowlist secret
)

func TestRulesByProjectIDsBatchMixedAndEmpty(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	withRules, err := svc.Create(ctx, "WithRules", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cleared, err := svc.Create(ctx, "Cleared", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	never, err := svc.Create(ctx, "Never", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	unrelated, err := svc.Create(ctx, "Unrelated", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewProjects(db)
	if _, err := st.PutRules(ctx, withRules.ID, "keep this", 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutRules(ctx, cleared.ID, "gone", 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutRules(ctx, cleared.ID, "", 1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutRules(ctx, unrelated.ID, "other project", 0, nil); err != nil {
		t.Fatal(err)
	}

	got, err := st.RulesByProjectIDs(ctx, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("nil ids %v %+v", err, got)
	}
	got, err = st.RulesByProjectIDs(ctx, []string{})
	if err != nil || len(got) != 0 {
		t.Fatalf("empty ids %v %+v", err, got)
	}
	got, err = st.RulesByProjectIDs(ctx, []string{withRules.ID, never.ID, cleared.ID, withRules.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got[withRules.ID] != "keep this" {
		t.Fatalf("saved %+v", got)
	}
	if rules, ok := got[cleared.ID]; !ok || rules != "" {
		t.Fatalf("cleared %+v", got)
	}
	if _, ok := got[never.ID]; ok {
		t.Fatalf("never saved should be omitted %+v", got)
	}
	if _, ok := got[unrelated.ID]; ok {
		t.Fatalf("unrelated leaked %+v", got)
	}

	workStore := store.NewWork(db)
	got, err = workStore.RulesByProjectIDs(ctx, []string{never.ID, withRules.ID})
	if err != nil || got[withRules.ID] != "keep this" {
		t.Fatalf("work store %v %+v", err, got)
	}
	if _, ok := got[never.ID]; ok {
		t.Fatalf("work store never %+v", got)
	}
}
