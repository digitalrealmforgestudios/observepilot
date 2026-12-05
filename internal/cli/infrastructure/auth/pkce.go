// Package auth implements the OAuth 2.0 Authorization Code flow with PKCE
// using the system browser and a loopback redirect (AGENTS.md §18.1, RFC 8252).
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// CallbackPort is the preferred loopback port for the OAuth redirect.
const CallbackPort = "18765"

// Result of a successful login.
type Result struct {
	Token  *oauth2.Token
	Issuer string
}

// Login performs the PKCE flow. openBrowser=false prints the URL instead.
func Login(ctx context.Context, issuer, clientID string, openBrowser bool, printf func(string, ...any)) (*Result, error) {
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("discover %s: %w", issuer, err)
	}
	// A fixed loopback port lets identity providers register an exact
	// redirect URI (http://127.0.0.1:18765/callback); fall back to a random
	// port if it is busy (requires a wildcard redirect URI on the IdP).
	ln, err := net.Listen("tcp", "127.0.0.1:"+CallbackPort)
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, err
		}
	}
	defer ln.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", ln.Addr().(*net.TCPAddr).Port)
	conf := &oauth2.Config{ClientID: clientID, Endpoint: provider.Endpoint(), RedirectURL: redirect, Scopes: []string{oidc.ScopeOpenID, "profile", "email", "offline_access"}}

	verifier := oauth2.GenerateVerifier()
	state := randString()
	authURL := conf.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))

	type res struct {
		code string
		err  error
	}
	ch := make(chan res, 1)
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		switch {
		case q.Get("state") != state:
			ch <- res{err: errors.New("state mismatch")}
			http.Error(w, "state mismatch", http.StatusBadRequest)
		case q.Get("error") != "":
			ch <- res{err: fmt.Errorf("%s: %s", q.Get("error"), q.Get("error_description"))}
			fmt.Fprintf(w, "<h3>Login failed: %s</h3>", html.EscapeString(q.Get("error_description")))
		default:
			ch <- res{code: q.Get("code")}
			fmt.Fprint(w, "<h3>ObservePilot CLI login successful. You can close this window.</h3>")
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	printf("Opening browser for login. If it does not open, visit:\n\n  %s\n\n", authURL)
	if openBrowser {
		_ = browse(authURL)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Minute):
		return nil, errors.New("login timed out")
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		tok, err := conf.Exchange(ctx, r.code, oauth2.VerifierOption(verifier))
		if err != nil {
			return nil, fmt.Errorf("token exchange: %w", err)
		}
		return &Result{Token: tok, Issuer: issuer}, nil
	}
}

// Refresh refreshes an expired access token.
func Refresh(ctx context.Context, issuer, clientID string, tok *oauth2.Token) (*oauth2.Token, error) {
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err
	}
	conf := &oauth2.Config{ClientID: clientID, Endpoint: provider.Endpoint()}
	return conf.TokenSource(ctx, tok).Token()
}

func browse(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

func randString() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
