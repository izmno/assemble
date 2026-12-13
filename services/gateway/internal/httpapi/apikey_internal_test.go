package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRejectKey(t *testing.T) {
	h := &Server{}
	plain := httptest.NewRequest(http.MethodPost, "/api/me", nil)
	rec := httptest.NewRecorder()
	if h.rejectKey(rec, plain) {
		t.Fatal("cookie caller")
	}
	if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
		t.Fatalf("wrote %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}

	keyed := httptest.NewRequest(http.MethodPost, "/api/me", nil)
	keyed.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 8))
	rec = httptest.NewRecorder()
	if !h.rejectKey(rec, keyed) {
		t.Fatal("key caller")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d", rec.Code)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "session_required" || body.Error.Message != "this action requires a browser session" {
		t.Fatalf("%+v", body.Error)
	}
}

func TestBearerToken(t *testing.T) {
	cases := []struct {
		header string
		token  string
		ok     bool
	}{
		{header: "Bearer abc", token: "abc", ok: true},
		{header: "bearer abc", token: "abc", ok: true},
		{header: "BEARER abc", token: "abc", ok: true},
		{header: "BeArEr  tok  ", token: "tok", ok: true},
		{header: "Bearer    ", token: "", ok: true},
		{header: "Bearer", ok: false},
		{header: "Basic abc", ok: false},
		{header: "Token abc", ok: false},
		{ok: false},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if tc.header != "" {
			req.Header.Set("Authorization", tc.header)
		}
		token, ok := bearerToken(req)
		if token != tc.token || ok != tc.ok {
			t.Fatalf("header %q token %q ok %v", tc.header, token, ok)
		}
	}
}
