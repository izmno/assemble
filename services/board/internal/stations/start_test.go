package stations

import "testing"

func TestStartStation(t *testing.T) {
	all := []Station{
		{ID: "spec", LineID: "main", Position: 1},
		{ID: "proposal", LineID: "main", Position: 2},
		{ID: "build", LineID: "ground", Position: 1},
		{ID: "release", LineID: "ground", Position: 2},
	}
	first := []string{"spec", "proposal"}
	if got, ok := StartStation(all, first, nil); !ok || got != "spec" {
		t.Fatalf("first line %s %v", got, ok)
	}
	empty := ""
	if got, ok := StartStation(all, first, &empty); !ok || got != "spec" {
		t.Fatalf("empty line %s %v", got, ok)
	}
	ground := "ground"
	if got, ok := StartStation(all, first, &ground); !ok || got != "build" {
		t.Fatalf("project line %s %v", got, ok)
	}
	missing := "missing"
	if _, ok := StartStation(all, first, &missing); ok {
		t.Fatal("missing line")
	}
	if _, ok := StartStation(all, nil, nil); ok {
		t.Fatal("empty first line")
	}
}
