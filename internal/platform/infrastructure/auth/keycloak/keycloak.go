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
	if err != nil && url != issuer {
		// The internal address is optional (e.g. a bundled Keycloak that is
		// not deployed); fall back to the public issuer.
		url = issuer
		provider, err = oidc.NewProvider(ctx, issuer)
	}
	if err != nil {
		return nil, fmt.Errorf("oidc discovery for %s: %w", issuer, err)
	}
	cfg := &oidc.Config{SkipClientIDCheck: true}
	v := provider.Verifier(cfg)
	if url != issuer {
		// Keycloak advertises jwks_uri under its public hostname. Fetch the
		// signing keys through the internal address as well, so the API does
		// not depend on reaching the public URL from inside the network.
		var meta struct {
			JWKS string `json:"jwks_uri"`
		}
		if err := provider.Claims(&meta); err == nil {
			if jwks := InternalURL(meta.JWKS, issuer, discoveryURL); jwks != meta.JWKS {
				v = oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(ctx, jwks), cfg)
			}
		}
	}
	return &Verifier{verifier: v, audience: audiences}, nil
}

// InternalURL rewrites endpoint from the public issuer prefix to the internal
// discovery prefix; other URLs are returned unchanged.
func InternalURL(endpoint, issuer, discoveryURL string) string {
	pub, internal := strings.TrimRight(issuer, "/"), strings.TrimRight(discoveryURL, "/")
	if internal == "" || !strings.HasPrefix(endpoint, pub+"/") {
		return endpoint
	}
	return internal + strings.TrimPrefix(endpoint, pub)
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
	if c.Sub == "" {
		// The subject is the user ID; never accept tokens without one. Since
		// Keycloak 25 "sub" comes from the "basic" client scope, which the
		// client must include in its default scopes.
		return port.Claims{}, errors.New(`token has no "sub" claim (add the "basic" client scope to the Keycloak client)`)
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
