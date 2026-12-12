package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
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

func TestListUsersByIdentity(t *testing.T) {
	ada := identity.User{ID: "user-ada", Email: "ada@example.com", DisplayName: "Ada Lovelace"}
	users := &fakeUsers{lookup: ada}
	srv := httptest.NewServer(httpapi.Router(httpapi.New(users, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	issuer := "https://idp.example"
	over := strings.Repeat("a", 256)
	tests := []struct {
		path        string
		status      int
		code        string
		lookups     int
		userLookups int
	}{
		{"/v1/users?issuer=" + issuer, http.StatusBadRequest, "invalid_request", 0, 0},
		{"/v1/users?subject=ada", http.StatusBadRequest, "invalid_request", 0, 0},
		{"/v1/users?issuer=&subject=ada", http.StatusBadRequest, "invalid_request", 1, 0},
		{"/v1/users?issuer=" + issuer + "&subject=", http.StatusBadRequest, "invalid_request", 1, 0},
		{"/v1/users?issuer=%20%20&subject=ada", http.StatusBadRequest, "invalid_request", 1, 0},
		{"/v1/users?issuer=" + issuer + "&subject=%20%20", http.StatusBadRequest, "invalid_request", 1, 0},
		{"/v1/users?issuer=" + over + "&subject=ada", http.StatusBadRequest, "invalid_request", 1, 0},
		{"/v1/users?issuer=" + issuer + "&subject=" + over, http.StatusBadRequest, "invalid_request", 1, 0},
		{"/v1/users?issuer=a&issuer=b&subject=ada", http.StatusBadRequest, "invalid_request", 0, 0},
		{"/v1/users?issuer=" + issuer + "&subject=a&subject=b", http.StatusBadRequest, "invalid_request", 0, 0},
		{"/v1/users?id=user-ada&issuer=" + issuer + "&subject=ada", http.StatusBadRequest, "invalid_request", 0, 0},
		{"/v1/users", http.StatusBadRequest, "invalid_request", 0, 1},
		{"/v1/users?issuer=" + issuer + "&subject=ada", http.StatusOK, "", 1, 0},
		{"/v1/users?id=&issuer=" + issuer + "&subject=ada", http.StatusOK, "", 1, 0},
		{"/v1/users?issuer=" + issuer + "&subject=missing", http.StatusNotFound, "not_found", 1, 0},
		{"/v1/users?issuer=" + issuer + "&subject=boom", http.StatusInternalServerError, "internal", 1, 0},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			users.lookups, users.userLookups = 0, 0
			resp, err := http.Get(srv.URL + tc.path)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.status || (tc.code != "" && !strings.Contains(string(raw), `"`+tc.code+`"`)) {
				t.Fatalf("status %d body %s", resp.StatusCode, raw)
			}
			if users.lookups != tc.lookups || users.userLookups != tc.userLookups {
				t.Fatalf("lookups %d userLookups %d", users.lookups, users.userLookups)
			}
			if strings.Contains(tc.path, "issuer=%20%20") && users.lastIssuer != "  " {
				t.Fatalf("issuer %q", users.lastIssuer)
			}
			if strings.Contains(tc.path, "subject=%20%20") && users.lastSubject != "  " {
				t.Fatalf("subject %q", users.lastSubject)
			}
			if tc.status != http.StatusOK {
				return
			}
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			if body["id"] != ada.ID || body["email"] != ada.Email || body["users"] != nil {
				t.Fatalf("body %s", raw)
			}
		})
	}
}

func TestListUsersHandlerRejectsRepeatedIdentity(t *testing.T) {
	users := &fakeUsers{}
	h := httpapi.New(users, nil, nil, nil, nil)
	for _, path := range []string{
		"/v1/users?issuer=a&issuer=b&subject=ada",
		"/v1/users?issuer=https://idp.example&subject=a&subject=b",
	} {
		users.lookups, users.userLookups = 0, 0
		rec := httptest.NewRecorder()
		h.ListUsers(rec, httptest.NewRequest(http.MethodGet, path, nil), httpapi.ListUsersParams{})
		if rec.Code != http.StatusBadRequest || users.lookups != 0 || users.userLookups != 0 || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
			t.Fatalf("%s -> %d lookups %d body %s", path, rec.Code, users.lookups, rec.Body.Bytes())
		}
	}
}

// fakeUsers applies the identity rules for Users: an empty id is invalid,
// unknown ids are left out.
type fakeUsers struct {
	known       map[string]identity.User
	asked       []string
	lookup      identity.User
	lookups     int
	userLookups int
	lastIssuer  string
	lastSubject string
}

func (f *fakeUsers) Users(_ context.Context, ids []string) ([]identity.User, error) {
	f.userLookups++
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

func (f *fakeUsers) Lookup(_ context.Context, issuer, subject string) (identity.User, error) {
	f.lookups++
	f.lastIssuer, f.lastSubject = issuer, subject
	if strings.TrimSpace(issuer) == "" || strings.TrimSpace(subject) == "" || len(issuer) > 255 || len(subject) > 255 {
		return identity.User{}, identity.ErrInvalid
	}
	if subject == "boom" {
		return identity.User{}, errors.New("database down")
	}
	if issuer == "https://idp.example" && subject == "ada" {
		return f.lookup, nil
	}
	return identity.User{}, identity.ErrNotFound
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
