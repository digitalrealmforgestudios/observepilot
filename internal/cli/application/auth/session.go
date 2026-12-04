// Package auth implements CLI login / logout and token resolution.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/api"
	oidcflow "github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/credential"
)

// AuthInfo mirrors the platform's /api/v1/auth/config response.
type AuthInfo struct {
	Mode        string `json:"mode"`
	Issuer      string `json:"issuer"`
	CLIClientID string `json:"cli_client_id"`
}

// Session resolves bearer tokens for API calls.
type Session struct {
	APIURL string
	Store  *credential.Store
}

// TokenFunc returns a function usable by the API client. OBSERVEPILOT_TOKEN
// overrides the stored credential (CI / automation).
func (s *Session) TokenFunc() func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if t := strings.TrimSpace(os.Getenv("OBSERVEPILOT_TOKEN")); t != "" {
			return t, nil
		}
		tok, err := s.Store.Load(s.APIURL)
		if err != nil {
			return "", err
		}
		if tok.Mode == "oidc" && !tok.Expiry.IsZero() && time.Until(tok.Expiry) < 30*time.Second {
			if tok.RefreshToken == "" {
				return "", errors.New("session expired; run `observe login`")
			}
			nt, err := oidcflow.Refresh(ctx, tok.Issuer, tok.ClientID, &oauth2.Token{AccessToken: tok.AccessToken, RefreshToken: tok.RefreshToken, Expiry: tok.Expiry})
			if err != nil {
				return "", fmt.Errorf("refresh session: %w (run `observe login`)", err)
			}
			tok.AccessToken, tok.Expiry = nt.AccessToken, nt.Expiry
			if nt.RefreshToken != "" {
				tok.RefreshToken = nt.RefreshToken
			}
			_, _ = s.Store.Save(tok)
		}
		return tok.AccessToken, nil
	}
}

// Login authenticates the user. For OIDC platforms the Authorization Code +
// PKCE flow runs in the system browser; for development platforms the
// static token is validated and stored.
func (s *Session) Login(ctx context.Context, client *api.Client, devToken string, openBrowser bool, printf func(string, ...any)) (string, error) {
	var info AuthInfo
	anon := *client
	anon.Token = nil
	if err := anon.Get(ctx, "/api/v1/auth/config", nil, &info); err != nil {
		return "", fmt.Errorf("discover authentication: %w", err)
	}
	var tok credential.Token
	switch info.Mode {
	case "dev":
		if devToken == "" {
			return "", errors.New("platform runs in development auth mode: pass --token <dev token>")
		}
		tok = credential.Token{APIURL: s.APIURL, AccessToken: devToken, Mode: "dev"}
	case "oidc":
		res, err := oidcflow.Login(ctx, info.Issuer, info.CLIClientID, openBrowser, printf)
		if err != nil {
			return "", err
		}
		tok = credential.Token{APIURL: s.APIURL, AccessToken: res.Token.AccessToken, RefreshToken: res.Token.RefreshToken,
			Expiry: res.Token.Expiry, Issuer: info.Issuer, ClientID: info.CLIClientID, Mode: "oidc"}
	default:
		return "", fmt.Errorf("unsupported auth mode %q", info.Mode)
	}
	// Validate before persisting.
	check := anon
	check.Token = func(context.Context) (string, error) { return tok.AccessToken, nil }
	var me map[string]any
	if err := check.Get(ctx, "/api/v1/me", nil, &me); err != nil {
		var ae *api.Error
		if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
			return "", errors.New("credentials rejected by the platform")
		}
		return "", err
	}
	return s.Store.Save(tok)
}

// Logout removes the stored credential.
func (s *Session) Logout() error { return s.Store.Delete(s.APIURL) }
