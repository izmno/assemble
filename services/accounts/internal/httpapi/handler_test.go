package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/accounts/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/identity" // pragma: allowlist secret
)

func TestListUsers(t *testing.T) {
	users := &fakeUsers{known: map[string]identity.User{
		"user-ada":   {ID: "user-ada", Email: "ada@example.com", DisplayName: "Ada Lovelace"},
		"user-grace": {ID: "user-grace", Email: "grace@example.com", DisplayName: "Grace Hopper"},
	}}
	srv := httptest.NewServer(httpapi.Router(httpapi.New(users, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/v1/users?id=user-ada&id=missing&id=user-grace")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var body struct {
		Users []struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
		} `json:"users"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Users) != 2 || body.Users[0].DisplayName != "Ada Lovelace" || body.Users[1].ID != "user-grace" {
		t.Fatalf("users %+v", body.Users)
	}
	if strings.Join(users.asked, ",") != "user-ada,missing,user-grace" {
		t.Fatalf("asked %v", users.asked)
	}
}

func TestListUsersRequiresID(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(&fakeUsers{}, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	for _, path := range []string{"/v1/users", "/v1/users?id="} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", path, resp.StatusCode, raw)
		}
	}
}

// fakeUsers applies the identity rules for Users: an empty id is invalid,
// unknown ids are left out.
type fakeUsers struct {
	known map[string]identity.User
	asked []string
}

func (f *fakeUsers) Users(_ context.Context, ids []string) ([]identity.User, error) {
	f.asked = ids
	out := []identity.User{}
	for _, id := range ids {
		if id == "" {
			return nil, identity.ErrInvalid
		}
		if u, ok := f.known[id]; ok {
			out = append(out, u)
		}
	}
	if len(ids) == 0 {
		return nil, identity.ErrInvalid
	}
	return out, nil
}

func (f *fakeUsers) Login(context.Context, identity.Identity) (identity.User, identity.Session, error) {
	return identity.User{}, identity.Session{}, identity.ErrInvalid
}

func (f *fakeUsers) Authenticate(context.Context, string) (identity.User, identity.Session, error) {
	return identity.User{}, identity.Session{}, identity.ErrUnauthenticated
}

func (f *fakeUsers) Logout(context.Context, string) error { return nil }

func (f *fakeUsers) UpdateDisplayName(context.Context, string, string) (identity.User, error) {
	return identity.User{}, identity.ErrNotFound
}
