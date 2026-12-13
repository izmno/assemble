package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/mcp/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/oidctest" // pragma: allowlist secret
)

func TestTokenClaims(t *testing.T) {
	idp, err := oidctest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idp.Close)
	const aud = "https://assemble.example.com/mcp"
	v := auth.NewVerifier(idp.URL, []string{aud})
	iat := time.Unix(1_800_000_000, 0)
	cases := []struct {
		name, client string
		extra        map[string]any
	}{
		{name: "client_id", client: "app", extra: map[string]any{"client_id": "app", "azp": "other", "iat": iat.Unix()}},
		{name: "azp", client: "other", extra: map[string]any{"azp": "other", "iat": iat.Unix()}},
		{name: "empty", client: "", extra: map[string]any{"iat": iat.Unix()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := map[string]any{"iss": idp.URL, "sub": "user-1", "aud": aud, "exp": time.Now().Add(time.Hour).Unix()}
			for k, val := range tc.extra {
				claims[k] = val
			}
			tok, err := v.Verify(context.Background(), idp.Sign(claims))
			if err != nil || tok.Issuer != idp.URL || tok.Subject != "user-1" || tok.ClientID != tc.client || !tok.IssuedAt.Equal(iat) {
				t.Fatalf("%+v %v", tok, err)
			}
		})
	}
}
