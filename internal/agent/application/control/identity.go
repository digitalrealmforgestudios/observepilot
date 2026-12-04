package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// EnrollmentInfo describes the host for an enrollment request.
type EnrollmentInfo struct {
	Hostname     string
	HostID       string
	OS           string
	Platform     string
	Arch         string
	AgentVersion string
	Mode         string
	Labels       map[string]string
}

// TokenSource returns the enrollment token (from config, env or file).
type TokenSource func() string

// Identity manages the agent identity lifecycle. Enrollment happens in the
// background so local collection never waits for the platform.
type Identity struct {
	log         *zap.Logger
	client      PlatformClient
	store       CredentialStore
	token       TokenSource
	info        EnrollmentInfo
	platformURL string

	mu        sync.RWMutex
	creds     *Credentials
	listeners []func(Credentials)
	ready     chan struct{}
	readyOnce sync.Once
}

// NewIdentity creates the identity service.
func NewIdentity(log *zap.Logger, client PlatformClient, store CredentialStore, token TokenSource, info EnrollmentInfo, platformURL string) *Identity {
	return &Identity{log: log, client: client, store: store, token: token, info: info, platformURL: platformURL, ready: make(chan struct{})}
}

// Load loads persisted credentials, if any.
func (i *Identity) Load() error {
	c, err := i.store.Load()
	if err != nil {
		return err
	}
	if c.Valid() {
		i.set(*c)
	}
	return nil
}

// Current returns the active credentials.
func (i *Identity) Current() (Credentials, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	if i.creds == nil {
		return Credentials{}, false
	}
	return *i.creds, true
}

// Ready is closed once credentials are available.
func (i *Identity) Ready() <-chan struct{} { return i.ready }

// OnChange registers a callback invoked whenever credentials change.
func (i *Identity) OnChange(fn func(Credentials)) {
	i.mu.Lock()
	i.listeners = append(i.listeners, fn)
	c := i.creds
	i.mu.Unlock()
	if c != nil {
		fn(*c)
	}
}

// EnsureEnrolled blocks until the agent is enrolled or ctx is cancelled,
// retrying with exponential backoff.
func (i *Identity) EnsureEnrolled(ctx context.Context) error {
	if _, ok := i.Current(); ok {
		return nil
	}
	backoff := 5 * time.Second
	warned := false
	for {
		err := i.Enroll(ctx)
		if err == nil {
			return nil
		}
		if errors.Is(err, ErrNoEnrollmentToken) {
			if !warned {
				i.log.Warn("agent is not enrolled and no enrollment token is configured; collecting locally and buffering telemetry until enrolled",
					zap.String("hint", "set platform.enrollment_token or run `observe-agent enroll --token <token>`"))
				warned = true
			}
		} else {
			i.log.Warn("enrollment failed; retrying", zap.Error(err), zap.Duration("retry_in", backoff))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < 5*time.Minute {
			backoff *= 2
		}
	}
}

// Enroll exchanges the enrollment token for credentials and persists them.
func (i *Identity) Enroll(ctx context.Context) error {
	tok := strings.TrimSpace(i.token())
	if tok == "" {
		return ErrNoEnrollmentToken
	}
	resp, err := i.client.Enroll(ctx, contract.EnrollRequest{
		Token: tok, Hostname: i.info.Hostname, HostID: i.info.HostID, OS: i.info.OS, Platform: i.info.Platform,
		Arch: i.info.Arch, AgentVersion: i.info.AgentVersion, Mode: i.info.Mode, Labels: i.info.Labels,
	})
	if err != nil {
		return fmt.Errorf("enroll: %w", err)
	}
	c := Credentials{
		AgentID: resp.AgentID, ServerID: resp.ServerID, OrganizationID: resp.OrganizationID, ProjectID: resp.ProjectID,
		Credential: resp.Credential, ExpiresAt: resp.CredentialExpiresAt, PlatformURL: i.platformURL,
		IngestURL: resp.IngestURL, ControlGRPCAddress: resp.ControlGRPCAddress, EnrolledAt: time.Now().UTC(),
	}
	if err := i.store.Save(c); err != nil {
		return fmt.Errorf("persist credentials: %w", err)
	}
	i.log.Info("agent enrolled", zap.String("agent_id", c.AgentID), zap.String("organization_id", c.OrganizationID), zap.String("project_id", c.ProjectID))
	i.set(c)
	return nil
}

// Rotate obtains a new credential and persists it (AGENTS.md §11.2 "rotatable").
func (i *Identity) Rotate(ctx context.Context) error {
	c, ok := i.Current()
	if !ok {
		return ErrNotEnrolled
	}
	resp, err := i.client.RotateCredential(ctx, c)
	if err != nil {
		return err
	}
	c.Credential = resp.Credential
	c.ExpiresAt = resp.CredentialExpiresAt
	if err := i.store.Save(c); err != nil {
		return err
	}
	i.log.Info("agent credential rotated", zap.Time("expires_at", c.ExpiresAt))
	i.set(c)
	return nil
}

// NeedsRotation reports whether the credential is close to expiry.
func (i *Identity) NeedsRotation(now time.Time) bool {
	c, ok := i.Current()
	if !ok || c.ExpiresAt.IsZero() {
		return false
	}
	// rotate when less than 20% of a 90-day lifetime (≈18 days) remains
	return c.ExpiresAt.Sub(now) < 18*24*time.Hour
}

// Invalidate drops credentials after the platform rejected them (e.g. the
// agent was deleted). The agent will re-enroll if a token is available.
func (i *Identity) Invalidate() {
	i.mu.Lock()
	i.creds = nil
	i.mu.Unlock()
	_ = i.store.Delete()
}

func (i *Identity) set(c Credentials) {
	i.mu.Lock()
	i.creds = &c
	listeners := append([]func(Credentials){}, i.listeners...)
	i.mu.Unlock()
	i.readyOnce.Do(func() { close(i.ready) })
	for _, fn := range listeners {
		fn(c)
	}
}
