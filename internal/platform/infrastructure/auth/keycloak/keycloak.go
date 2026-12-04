// Package keycloak verifies Keycloak (OIDC) access tokens for human users.
package keycloak

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
)

// Verifier validates JWT access tokens issued by a Keycloak realm.
type Verifier struct {
	verifier *oidc.IDTokenVerifier
	audience []string
}

// New discovers the issuer configuration (e.g.
// https://keycloak.example.com/realms/observepilot). audiences lists the
// accepted client IDs (dashboard, CLI); Keycloak access tokens carry the
// client in `azp` and often `account` in `aud`, so audience is checked
// against both. discoveryURL optionally points to an internal address of
// the same realm (e.g. http://keycloak:8081/realms/observepilot) while
// tokens keep the public issuer.
func New(ctx context.Context, issuer, discoveryURL string, audiences []string) (*Verifier, error) {
	url := issuer
	if discoveryURL != "" && discoveryURL != issuer {
		ctx = oidc.InsecureIssuerURLContext(ctx, issuer)
		url = discoveryURL
	}
	provider, err := oidc.NewProvider(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery for %s: %w", issuer, err)
	}
	v := provider.Verifier(&oidc.Config{SkipClientIDCheck: true})
	return &Verifier{verifier: v, audience: audiences}, nil
}

// Verify implements port.TokenVerifier.
func (v *Verifier) Verify(ctx context.Context, raw string) (port.Claims, error) {
	tok, err := v.verifier.Verify(ctx, raw)
	if err != nil {
		return port.Claims{}, err
	}
	var c struct {
		Sub               string   `json:"sub"`
		Email             string   `json:"email"`
		Name              string   `json:"name"`
		PreferredUsername string   `json:"preferred_username"`
		Azp               string   `json:"azp"`
		Groups            []string `json:"groups"`
	}
	if err := tok.Claims(&c); err != nil {
		return port.Claims{}, err
	}
	if len(v.audience) > 0 && !v.accepts(tok.Audience, c.Azp) {
		return port.Claims{}, errors.New("token audience not accepted")
	}
	name := c.Name
	if name == "" {
		name = c.PreferredUsername
	}
	return port.Claims{Subject: c.Sub, Email: c.Email, Name: name, Groups: c.Groups}, nil
}

func (v *Verifier) accepts(aud []string, azp string) bool {
	for _, want := range v.audience {
		if azp == want {
			return true
		}
		for _, a := range aud {
			if a == want {
				return true
			}
		}
	}
	return false
}

// Static is a development verifier accepting a single shared token. It must
// only be enabled explicitly (auth.mode=dev) and never in production.
type Static struct {
	Token  string
	Claims port.Claims
}

// Verify implements port.TokenVerifier.
func (s Static) Verify(_ context.Context, raw string) (port.Claims, error) {
	if s.Token == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(raw)), []byte(s.Token)) != 1 {
		return port.Claims{}, errors.New("invalid development token")
	}
	return s.Claims, nil
}
