package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/Izmno/assemble/services/gateway/internal/config" // pragma: allowlist secret
)

// Identity is the verified caller the gateway hands to the accounts service.
type Identity struct {
	Issuer      string
	Subject     string
	Email       string
	DisplayName string
	AvatarURL   *string
}

// Service discovers the OIDC provider during startup and then signs users in.
type Service struct {
	cfg    config.Config
	client *http.Client

	mu       sync.RWMutex
	provider *oidc.Provider
	oauth    oauth2.Config
}

// NewService returns a service that discovers cfg's issuer when started.
func NewService(cfg config.Config) *Service {
	return &Service{
		cfg: cfg,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// Name is the lifecycle log name.
func (s *Service) Name() string { return "oidc" }

// Start fetches the provider discovery document, retrying for up to a minute
// so a local IdP can come up after the gateway.
func (s *Service) Start(ctx context.Context) error {
	deadline := time.Now().Add(60 * time.Second)
	var last error
	for {
		provider, err := oidc.NewProvider(oidcContext(ctx, s.client), s.cfg.OIDC.Issuer)
		if err == nil {
			s.mu.Lock()
			s.provider = provider
			s.oauth = oauth2.Config{
				ClientID:     s.cfg.OIDC.ClientID,
				ClientSecret: s.cfg.OIDC.ClientSecret,
				RedirectURL:  s.cfg.OIDC.RedirectURL,
				Endpoint:     provider.Endpoint(),
				Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
			}
			s.mu.Unlock()
			return nil
		}
		last = err
		if time.Now().After(deadline) {
			return fmt.Errorf("oidc discovery: %w", last)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("oidc discovery: %w", ctx.Err())
		case <-time.After(time.Second):
		}
	}
}

// Stop releases nothing. Discovery has no connection of its own.
func (s *Service) Stop(context.Context) error { return nil }

// Begin starts an authorization-code request with PKCE and a nonce.
func (s *Service) Begin() (string, Txn, error) {
	s.mu.RLock()
	oauthCfg := s.oauth
	ready := s.provider != nil
	s.mu.RUnlock()
	if !ready {
		return "", Txn{}, errors.New("oidc provider is not ready")
	}
	state, err := RandomURLToken()
	if err != nil {
		return "", Txn{}, err
	}
	nonce, err := RandomURLToken()
	if err != nil {
		return "", Txn{}, err
	}
	verifier := oauth2.GenerateVerifier()
	u := oauthCfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce))
	return u, Txn{
		State:    state,
		Verifier: verifier,
		Nonce:    nonce,
		Exp:      time.Now().Add(txnTTL),
	}, nil
}

// Complete exchanges the code and verifies the ID token.
func (s *Service) Complete(ctx context.Context, code string, txn Txn) (Identity, error) {
	s.mu.RLock()
	provider := s.provider
	oauthCfg := s.oauth
	s.mu.RUnlock()
	if provider == nil {
		return Identity{}, errors.New("oidc provider is not ready")
	}
	if code == "" {
		return Identity{}, errors.New("missing authorization code")
	}
	ctx = oidcContext(ctx, s.client)
	tok, err := oauthCfg.Exchange(ctx, code, oauth2.VerifierOption(txn.Verifier))
	if err != nil {
		return Identity{}, fmt.Errorf("exchange code: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return Identity{}, errors.New("token response has no id_token")
	}
	idToken, err := provider.Verifier(&oidc.Config{ClientID: oauthCfg.ClientID}).Verify(ctx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("verify id token: %w", err)
	}
	var claims struct {
		Email             string `json:"email"`
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
		Picture           string `json:"picture"`
		Nonce             string `json:"nonce"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, err
	}
	if !Same(claims.Nonce, txn.Nonce) {
		return Identity{}, errors.New("id token nonce mismatch")
	}
	id := Identity{
		Issuer:      idToken.Issuer,
		Subject:     idToken.Subject,
		Email:       claims.Email,
		DisplayName: firstNonEmpty(claims.Name, claims.PreferredUsername),
		AvatarURL:   optional(claims.Picture),
	}
	if id.Email == "" {
		filled, err := s.userInfo(ctx, provider, tok)
		if err != nil {
			return Identity{}, err
		}
		if id.DisplayName == "" {
			id.DisplayName = filled.DisplayName
		}
		if id.AvatarURL == nil {
			id.AvatarURL = filled.AvatarURL
		}
		id.Email = filled.Email
	}
	if id.Subject == "" || id.Email == "" {
		return Identity{}, errors.New("id token is missing subject or email")
	}
	return id, nil
}

func (s *Service) userInfo(ctx context.Context, provider *oidc.Provider, tok *oauth2.Token) (Identity, error) {
	info, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(tok))
	if err != nil {
		return Identity{}, fmt.Errorf("userinfo: %w", err)
	}
	var claims struct {
		Email             string `json:"email"`
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
		Picture           string `json:"picture"`
	}
	if err := info.Claims(&claims); err != nil {
		return Identity{}, err
	}
	return Identity{
		Email:       claims.Email,
		DisplayName: firstNonEmpty(claims.Name, claims.PreferredUsername),
		AvatarURL:   optional(claims.Picture),
	}, nil
}

func oidcContext(ctx context.Context, client *http.Client) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, client)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func optional(v string) *string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return &v
}
