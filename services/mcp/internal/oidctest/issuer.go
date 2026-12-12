// Package oidctest is a loopback OIDC issuer for mcp tests.
// The server process does not import it.
package oidctest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"
)

// Issuer serves discovery and a JWKS, and signs RS256 tokens.
type Issuer struct {
	URL  string
	mu   sync.Mutex
	srv  *httptest.Server
	key  *rsa.PrivateKey
	alt  *rsa.PrivateKey
	kid  string
	fail bool
	hits int
}

// Start listens on a loopback port. Close releases it.
func Start() (*Issuer, error) {
	key, alt, err := loadKeys()
	if err != nil {
		return nil, err
	}
	s := &Issuer{key: key, alt: alt, kid: "test"}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.srv.URL
	return s, nil
}

// Close stops the listener.
func (s *Issuer) Close() { s.srv.Close() }

// FailDiscovery makes discovery return 500 while set.
func (s *Issuer) FailDiscovery(fail bool) {
	s.mu.Lock()
	s.fail = fail
	s.mu.Unlock()
}

// Discoveries is how many discovery requests this issuer has seen.
func (s *Issuer) Discoveries() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits
}

// Token signs a token for sub and aud that this issuer will accept.
func (s *Issuer) Token(sub, aud string) string {
	return s.Sign(map[string]any{"iss": s.URL, "sub": sub, "aud": aud, "exp": time.Now().Add(time.Hour).Unix()})
}

// Sign signs claims with the issuer key.
func (s *Issuer) Sign(claims map[string]any) string {
	return compact(map[string]string{"alg": "RS256", "typ": "JWT", "kid": s.kid}, claims, s.key)
}

// SignOther signs claims with a key this issuer does not publish.
func (s *Issuer) SignOther(claims map[string]any) string {
	return compact(map[string]string{"alg": "RS256", "typ": "JWT", "kid": s.kid}, claims, s.alt)
}

// Unsigned builds a compact JWT with alg and an empty signature.
func Unsigned(alg string, claims map[string]any) string {
	return compact(map[string]string{"alg": alg, "typ": "JWT"}, claims, nil)
}

func (s *Issuer) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		s.mu.Lock()
		s.hits++
		fail := s.fail
		s.mu.Unlock()
		if fail {
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{
			"issuer": s.URL, "authorization_endpoint": s.URL + "/auth", "token_endpoint": s.URL + "/token",
			"jwks_uri": s.URL + "/jwks", "response_types_supported": []string{"id_token"},
			"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	case "/jwks":
		pub := &s.key.PublicKey
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], uint64(pub.E))
		i := 0
		for i < len(buf)-1 && buf[i] == 0 {
			i++
		}
		writeJSON(w, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": s.kid,
			"n": b64(pub.N.Bytes()), "e": b64(buf[i:]),
		}}})
	default:
		http.NotFound(w, r)
	}
}

func compact(header map[string]string, claims map[string]any, key *rsa.PrivateKey) string {
	unsigned := b64(mustJSON(header)) + "." + b64(mustJSON(claims))
	if key == nil {
		return unsigned + "."
	}
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return unsigned + "." + b64(sig)
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, "encode", http.StatusInternalServerError)
	}
}

var (
	keysOnce sync.Once
	privKey  *rsa.PrivateKey
	altKey   *rsa.PrivateKey
	keysErr  error
)

func loadKeys() (*rsa.PrivateKey, *rsa.PrivateKey, error) {
	keysOnce.Do(func() {
		privKey, keysErr = rsa.GenerateKey(rand.Reader, 2048)
		if keysErr != nil {
			return
		}
		altKey, keysErr = rsa.GenerateKey(rand.Reader, 2048)
	})
	return privKey, altKey, keysErr
}
