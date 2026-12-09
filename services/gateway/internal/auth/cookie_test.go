package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTxnCookieRoundTripAndTamper(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	c := Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Now:         func() time.Time { return now },
	}
	txn := Txn{
		State:    "state",
		Verifier: "verifier",
		Nonce:    "nonce",
		Redirect: "/pipelines",
		Exp:      now.Add(txnTTL),
	}
	rec := httptest.NewRecorder()
	if err := c.SetTxn(rec, txn); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://localhost/auth/callback", nil)
	req.AddCookie(rec.Result().Cookies()[0])
	got, err := c.Txn(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != txn.State || got.Verifier != txn.Verifier || got.Nonce != txn.Nonce || got.Redirect != txn.Redirect {
		t.Fatalf("got %+v", got)
	}

	tampered := *rec.Result().Cookies()[0]
	_, mac, _ := strings.Cut(tampered.Value, ".")
	tampered.Value = "aaaa." + mac
	req = httptest.NewRequest(http.MethodGet, "http://localhost/auth/callback", nil)
	req.AddCookie(&tampered)
	if _, err := c.Txn(req); err == nil {
		t.Fatal("expected tampered cookie to fail")
	}

	c.Now = func() time.Time { return now.Add(txnTTL + time.Second) }
	req = httptest.NewRequest(http.MethodGet, "http://localhost/auth/callback", nil)
	req.AddCookie(rec.Result().Cookies()[0])
	if _, err := c.Txn(req); err == nil {
		t.Fatal("expected expired cookie to fail")
	}
}

func TestSessionCookieFlags(t *testing.T) {
	c := Cookies{SessionName: "assemble_session", Secure: true}
	rec := httptest.NewRecorder()
	exp := time.Now().Add(time.Hour)
	c.SetSession(rec, "session-id", exp)
	ck := rec.Result().Cookies()[0]
	if !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" {
		t.Fatalf("cookie %+v", ck)
	}
	if ck.Value != "session-id" {
		t.Fatalf("value %q", ck.Value)
	}
}
