package accounts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/accounts" // pragma: allowlist secret
)

func TestDisplayNamesBatchesAndSkipsUnknown(t *testing.T) {
	var requests [][]string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/users" {
			http.NotFound(w, r)
			return
		}
		ids := r.URL.Query()["id"]
		requests = append(requests, ids)
		type user struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
		}
		out := struct {
			Users []user `json:"users"`
		}{Users: []user{}}
		for _, id := range ids {
			if strings.HasPrefix(id, "user-") {
				out.Users = append(out.Users, user{ID: id, DisplayName: "Name " + id})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	c := accounts.NewWithClient(inproc.BaseURL, inproc.Client(h))

	ids := []string{"missing"}
	for i := 0; i < 250; i++ {
		ids = append(ids, fmt.Sprintf("user-%03d", i))
	}
	names, err := c.DisplayNames(context.Background(), ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || len(requests[0]) != 200 || len(requests[1]) != 51 {
		t.Fatalf("requests %d", len(requests))
	}
	if len(names) != 250 || names["user-249"] != "Name user-249" {
		t.Fatalf("names %d %q", len(names), names["user-249"])
	}
	if _, ok := names["missing"]; ok {
		t.Fatal("unknown id resolved")
	}

	requests = nil
	names, err = c.DisplayNames(context.Background(), nil)
	if err != nil || len(names) != 0 || len(requests) != 0 {
		t.Fatalf("empty: %v %v %d", err, names, len(requests))
	}
}

func TestDisplayNamesReportsErrors(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":"invalid_request","message":"invalid request"}}`)
	})
	c := accounts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	_, err := c.DisplayNames(context.Background(), []string{"user-1"})
	if err == nil || !strings.Contains(err.Error(), "400 invalid_request") {
		t.Fatalf("err %v", err)
	}
}
