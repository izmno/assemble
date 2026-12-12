package line

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestConfigDefaultsUntilSaved(t *testing.T) {
	svc := New(NewMemory())
	created := addStation(t, svc, "Proposal", "proposal")
	cfg, err := svc.Config(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertDefault(t, cfg)
	if _, err := svc.Config(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing %v", err)
	}
}

func TestSaveConfigReplacesAndBumpsRevision(t *testing.T) {
	svc := New(NewMemory())
	now := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	created := addStation(t, svc, "Proposal", "proposal")

	saved, err := svc.SaveConfig(context.Background(), created.ID, sampleUpdate(0))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Guidelines != "A proposal has a goal" || saved.Revision != 1 || saved.UpdatedAt == nil {
		t.Fatalf("saved %+v", saved)
	}
	if !saved.UpdatedAt.Equal(now) || saved.UpdatedAt.Location() != time.UTC {
		t.Fatalf("updated %s", saved.UpdatedAt)
	}
	got, err := svc.Config(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Guidelines != saved.Guidelines || got.Revision != 1 || got.UpdatedAt == nil || !got.UpdatedAt.Equal(now) {
		t.Fatalf("loaded %+v", got)
	}
	if got.Builder.Instructions != "Draft the proposal" || !got.Inspector.Enabled || !got.Inspector.BlocksApproval {
		t.Fatalf("agents %+v", got)
	}
	if got.Inspector.Instructions != "Check against the guidelines" || got.SendBack != "previous_only" {
		t.Fatalf("rest %+v", got)
	}
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "Proposal" || rows[0].ID != created.ID {
		t.Fatalf("line changed %+v", rows)
	}
}

func TestSaveConfigRejectsStaleRevisionWithoutWriting(t *testing.T) {
	svc := New(NewMemory())
	created := addStation(t, svc, "Proposal", "proposal")
	first := sampleUpdate(0)
	first.Guidelines = "A"
	if _, err := svc.SaveConfig(context.Background(), created.ID, first); err != nil {
		t.Fatal(err)
	}
	stale := sampleUpdate(0)
	stale.Guidelines = "B"
	if _, err := svc.SaveConfig(context.Background(), created.ID, stale); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale %v", err)
	}
	got, err := svc.Config(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Guidelines != "A" || got.Revision != 1 {
		t.Fatalf("changed %+v", got)
	}
}

func TestSaveConfigValidatesTextAndSendBack(t *testing.T) {
	svc := New(NewMemory())
	created := addStation(t, svc, "Proposal", "proposal")
	exact := sampleUpdate(0)
	exact.Guidelines = strings.Repeat("ü", maxGuidelines)
	exact.Builder.Instructions = strings.Repeat("a", maxInstructions)
	exact.Inspector.Instructions = strings.Repeat("b", maxInstructions)
	saved, err := svc.SaveConfig(context.Background(), created.ID, exact)
	if err != nil {
		t.Fatal(err)
	}
	if utf8.RuneCountInString(saved.Guidelines) != maxGuidelines || saved.Revision != 1 {
		t.Fatalf("exact %+v", saved.Revision)
	}

	cases := []ConfigUpdate{
		withGuidelines(strings.Repeat("ü", maxGuidelines+1)),
		withBuilder(strings.Repeat("a", maxInstructions+1)),
		withInspector(strings.Repeat("😀", maxInstructions+1)),
		withSendBack("later"),
		withSendBack(""),
		withRevision(-1),
	}
	for _, in := range cases {
		if _, err := svc.SaveConfig(context.Background(), created.ID, in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v err %v", in.SendBack, err)
		}
	}
	got, err := svc.Config(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 1 || got.Guidelines != exact.Guidelines {
		t.Fatalf("mutated %+v", got.Revision)
	}

	empty := ConfigUpdate{SendBack: sendBackNone, Revision: 1}
	saved, err = svc.SaveConfig(context.Background(), created.ID, empty)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Guidelines != "" || saved.Builder.Instructions != "" || saved.Inspector.Instructions != "" || saved.SendBack != sendBackNone || saved.Revision != 2 {
		t.Fatalf("empty %+v", saved)
	}
	if _, err := svc.SaveConfig(context.Background(), "00000000-0000-4000-8000-000000000000", sampleUpdate(0)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing station %v", err)
	}
}

func TestConcurrentSavesOneRevisionWins(t *testing.T) {
	svc := New(NewMemory())
	created := addStation(t, svc, "Proposal", "proposal")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			in := sampleUpdate(0)
			in.Guidelines = string(rune('A' + i))
			_, errs[i] = svc.SaveConfig(context.Background(), created.ID, in)
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, conflict int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrRevisionConflict):
			conflict++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("errs %v", errs)
	}
	got, err := svc.Config(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 1 {
		t.Fatalf("revision %d", got.Revision)
	}
}

func TestChangedSections(t *testing.T) {
	prev := DefaultConfig()
	builder := prev
	builder.Builder.Instructions = "draft"
	if got := ChangedSections(prev, builder); len(got) != 1 || got[0] != "builder" {
		t.Fatalf("one %#v", got)
	}
	all := builder
	all.Guidelines = "g"
	all.Inspector.Enabled = true
	all.SendBack = sendBackNone
	if strings.Join(ChangedSections(prev, all), ",") != "guidelines,builder,inspector,sendBack" {
		t.Fatalf("all %#v", ChangedSections(prev, all))
	}
	if got := ChangedSections(all, all); len(got) != 0 || got == nil {
		t.Fatalf("none %#v", got)
	}
}

func TestConfigHistory(t *testing.T) {
	svc := New(NewMemory())
	created := addStation(t, svc, "Proposal", "proposal")
	ctx := context.Background()
	if rows, err := svc.History(ctx, created.ID); err != nil || len(rows) != 0 {
		t.Fatalf("empty %#v %v", rows, err)
	}
	firstAt := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	secondAt := firstAt.Add(time.Minute)
	svc.now = func() time.Time { return firstAt }
	user := "user-ada"
	in := sampleUpdate(0)
	in.SavedBy = &user
	if _, err := svc.SaveConfig(ctx, created.ID, in); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.History(ctx, created.ID)
	if err != nil || len(rows) != 1 || rows[0].Number != 1 || rows[0].SavedBy == nil || *rows[0].SavedBy != user {
		t.Fatalf("first %#v %v", rows, err)
	}
	if !rows[0].SavedAt.Equal(firstAt) || strings.Join(rows[0].Changed, ",") != "guidelines,builder,inspector,sendBack" {
		t.Fatalf("meta %#v", rows[0])
	}
	rows[0].Changed[0] = "mutated"
	*rows[0].SavedBy = "mutated"
	svc.now = func() time.Time { return secondAt }
	next := sampleUpdate(1)
	next.Guidelines = "B"
	if _, err := svc.SaveConfig(ctx, created.ID, next); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveConfig(ctx, created.ID, sampleUpdate(0)); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	rows, err = svc.History(ctx, created.ID)
	if err != nil || len(rows) != 2 || rows[0].Number != 2 || rows[1].Number != 1 {
		t.Fatalf("order %#v %v", rows, err)
	}
	if rows[0].SavedBy != nil || strings.Join(rows[0].Changed, ",") != "guidelines" || !rows[0].SavedAt.Equal(secondAt) {
		t.Fatalf("second %#v", rows[0])
	}
	if rows[1].SavedBy == nil || *rows[1].SavedBy != user || rows[1].Changed[0] != "guidelines" {
		t.Fatalf("copy %#v", rows[1])
	}
	got, err := svc.ConfigAt(ctx, created.ID, 1)
	if err != nil || got.Revision != 1 || got.Guidelines != in.Guidelines || got.UpdatedAt == nil || !got.UpdatedAt.Equal(firstAt) {
		t.Fatalf("at1 %+v %v", got, err)
	}
	got, err = svc.ConfigAt(ctx, created.ID, 2)
	if err != nil || got.Guidelines != "B" || got.UpdatedAt == nil || !got.UpdatedAt.Equal(secondAt) {
		t.Fatalf("at2 %+v %v", got, err)
	}
	for _, rev := range []int{0, -1, 3} {
		if _, err := svc.ConfigAt(ctx, created.ID, rev); !errors.Is(err, ErrRevisionNotFound) {
			t.Fatalf("rev %d %v", rev, err)
		}
	}
	if _, err := svc.History(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.ConfigAt(ctx, "missing", 0); !errors.Is(err, ErrNotFound) || errors.Is(err, ErrRevisionNotFound) {
		t.Fatal(err)
	}
	same := next
	same.Revision = 2
	if _, err := svc.SaveConfig(ctx, created.ID, same); err != nil {
		t.Fatal(err)
	}
	rows, err = svc.History(ctx, created.ID)
	if err != nil || len(rows) != 3 || len(rows[0].Changed) != 0 {
		t.Fatalf("unchanged %#v %v", rows, err)
	}
}

func addStation(t *testing.T, svc *Service, name, artifact string) Station {
	t.Helper()
	created, err := svc.Add(context.Background(), Create{Name: name, Artifact: artifact})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func assertDefault(t *testing.T, cfg Config) {
	t.Helper()
	want := DefaultConfig()
	if cfg.Guidelines != want.Guidelines || cfg.Builder != want.Builder || cfg.Inspector != want.Inspector {
		t.Fatalf("default text %+v", cfg)
	}
	if cfg.SendBack != want.SendBack || cfg.Revision != 0 || cfg.UpdatedAt != nil {
		t.Fatalf("default meta %+v", cfg)
	}
}

func sampleUpdate(revision int) ConfigUpdate {
	return ConfigUpdate{
		Guidelines: "A proposal has a goal",
		Builder:    Builder{Instructions: "Draft the proposal"},
		Inspector: Inspector{
			Enabled:        true,
			Instructions:   "Check against the guidelines",
			BlocksApproval: true,
		},
		SendBack: sendBackPreviousOnly,
		Revision: revision,
	}
}

func withGuidelines(value string) ConfigUpdate {
	in := sampleUpdate(1)
	in.Guidelines = value
	return in
}

func withBuilder(value string) ConfigUpdate {
	in := sampleUpdate(1)
	in.Builder.Instructions = value
	return in
}

func withInspector(value string) ConfigUpdate {
	in := sampleUpdate(1)
	in.Inspector.Instructions = value
	return in
}

func withSendBack(value string) ConfigUpdate {
	in := sampleUpdate(1)
	in.SendBack = value
	return in
}

func withRevision(revision int) ConfigUpdate {
	in := sampleUpdate(revision)
	return in
}
