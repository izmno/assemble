// Package auth verifies bearer JWTs for the MCP resource server.
//
// Discovery runs on the first authenticated request and is cached only
// after it succeeds. Tokens, issuers, and subjects are not logged.
package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// ErrUnavailable means the OIDC provider could not be discovered.
// The failure is not cached.
var ErrUnavailable = errors.New("oidc provider unavailable")

// ErrInvalidToken means the bearer token was rejected.
var ErrInvalidToken = errors.New("invalid token")

// Token is a verified bearer token.
// ClientID is the client_id claim, or azp when client_id is empty.
type Token struct {
	Issuer, Subject, ClientID string
	IssuedAt                  time.Time
}

// Verifier checks bearer JWTs against one OIDC issuer.
type Verifier struct {
	issuer    string
	audiences []string
	client    *http.Client
	mu        sync.Mutex
	verifier  *oidc.IDTokenVerifier
}

// NewVerifier returns a verifier that discovers issuer on first use.
// client timeouts are 10 seconds. audiences are copied.
func NewVerifier(issuer string, audiences []string) *Verifier {
	return &Verifier{
		issuer:    issuer,
		audiences: append([]string(nil), audiences...),
		client:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Verify checks raw. Discovery failures return ErrUnavailable.
// Every other failure, including an empty subject or an audience that
// matches none of the accepted audiences, returns ErrInvalidToken.
func (v *Verifier) Verify(ctx context.Context, raw string) (Token, error) {
	idv, err := v.cached(ctx)
	if err != nil {
		return Token{}, err
	}
	tok, err := idv.Verify(ctx, raw)
	if err != nil || !audienceOK(tok.Audience, v.audiences) || tok.Subject == "" {
		return Token{}, ErrInvalidToken
	}
	var claims struct {
		ClientID string `json:"client_id"`
		Azp      string `json:"azp"`
	}
	if err := tok.Claims(&claims); err != nil {
		return Token{}, ErrInvalidToken
	}
	clientID := claims.ClientID
	if clientID == "" {
		clientID = claims.Azp
	}
	return Token{Issuer: tok.Issuer, Subject: tok.Subject, ClientID: clientID, IssuedAt: tok.IssuedAt}, nil
}

func (v *Verifier) cached(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.verifier != nil {
		return v.verifier, nil
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, v.client), v.issuer)
	if err != nil {
		return nil, ErrUnavailable
	}
	v.verifier = provider.Verifier(&oidc.Config{SkipClientIDCheck: true})
	return v.verifier, nil
}

func audienceOK(got, want []string) bool {
	for _, aud := range got {
		if aud == "" {
			continue
		}
		for _, accepted := range want {
			if aud == accepted {
				return true
			}
		}
	}
	return false
}

// BearerToken reads exactly one Authorization header.
// sent is true when a header was present. ok is true when that header is
// a single non-empty Bearer token. The scheme is case-insensitive.
// Query and body tokens are ignored.
func BearerToken(r *http.Request) (token string, sent, ok bool) {
	vals := r.Header.Values("Authorization")
	if len(vals) == 0 {
		return "", false, false
	}
	if len(vals) != 1 {
		return "", true, false
	}
	scheme, rest, found := strings.Cut(vals[0], " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", true, false
	}
	token = strings.TrimSpace(rest)
	if token == "" || strings.ContainsAny(token, " \t") {
		return "", true, false
	}
	return token, true, true
}
