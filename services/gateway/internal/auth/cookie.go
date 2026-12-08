package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

const txnTTL = 10 * time.Minute

// Txn is the OIDC state kept in a short-lived signed cookie between
// /auth/login and /auth/callback. The browser never sees the PKCE verifier.
type Txn struct {
	State    string
	Verifier string
	Nonce    string
	Redirect string
	Exp      time.Time
}

// Cookies reads and writes the session cookie and the OIDC transaction cookie.
type Cookies struct {
	SessionName string
	TxnName     string
	Secret      []byte
	Secure      bool
	Now         func() time.Time
}

type txnPayload struct {
	State    string `json:"s"`
	Verifier string `json:"v"`
	Nonce    string `json:"n"`
	Redirect string `json:"r"`
	Exp      int64  `json:"e"`
}

// SetSession stores the opaque session id.
func (c Cookies) SetSession(w http.ResponseWriter, id string, exp time.Time) {
	http.SetCookie(w, c.base(c.SessionName, id, exp, "/"))
}

// ClearSession removes the session cookie.
func (c Cookies) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, c.cleared(c.SessionName, "/"))
}

// SessionID returns the session cookie value.
func (c Cookies) SessionID(r *http.Request) string {
	ck, err := r.Cookie(c.SessionName)
	if err != nil || ck.Value == "" {
		return ""
	}
	return ck.Value
}

// SetTxn stores a signed transaction. The cookie is limited to /auth.
func (c Cookies) SetTxn(w http.ResponseWriter, txn Txn) error {
	raw, err := c.seal(txn)
	if err != nil {
		return err
	}
	http.SetCookie(w, c.base(c.TxnName, raw, txn.Exp, "/auth"))
	return nil
}

// ClearTxn removes the transaction cookie.
func (c Cookies) ClearTxn(w http.ResponseWriter) {
	http.SetCookie(w, c.cleared(c.TxnName, "/auth"))
}

// Txn opens and checks the transaction cookie.
func (c Cookies) Txn(r *http.Request) (Txn, error) {
	ck, err := r.Cookie(c.TxnName)
	if err != nil {
		return Txn{}, err
	}
	return c.open(ck.Value)
}

func (c Cookies) base(name, value string, exp time.Time, path string) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		Expires:  exp,
		MaxAge:   int(time.Until(exp).Seconds()),
		HttpOnly: true,
		Secure:   c.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func (c Cookies) cleared(name, path string) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   c.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func (c Cookies) seal(txn Txn) (string, error) {
	payload, err := json.Marshal(txnPayload{
		State:    txn.State,
		Verifier: txn.Verifier,
		Nonce:    txn.Nonce,
		Redirect: txn.Redirect,
		Exp:      txn.Exp.Unix(),
	})
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, c.Secret)
	_, _ = mac.Write(payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func (c Cookies) open(raw string) (Txn, error) {
	encPayload, encMAC, ok := strings.Cut(raw, ".")
	if !ok {
		return Txn{}, errors.New("malformed transaction cookie")
	}
	payload, err := base64.RawURLEncoding.DecodeString(encPayload)
	if err != nil {
		return Txn{}, err
	}
	got, err := base64.RawURLEncoding.DecodeString(encMAC)
	if err != nil {
		return Txn{}, err
	}
	mac := hmac.New(sha256.New, c.Secret)
	_, _ = mac.Write(payload)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return Txn{}, errors.New("bad transaction cookie signature")
	}
	var p txnPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return Txn{}, err
	}
	if c.now().Unix() > p.Exp {
		return Txn{}, errors.New("transaction cookie expired")
	}
	return Txn{
		State:    p.State,
		Verifier: p.Verifier,
		Nonce:    p.Nonce,
		Redirect: p.Redirect,
		Exp:      time.Unix(p.Exp, 0).UTC(),
	}, nil
}

func (c Cookies) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// RandomURLToken returns a URL-safe random string.
func RandomURLToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Same reports whether a and b are equal without leaking the difference
// through a short-circuit. Both values are the same length when they were
// produced by RandomURLToken.
func Same(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
