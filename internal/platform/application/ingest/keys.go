package ingest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/ingestkey"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// KeyCache authenticates ingestion keys. Lookups are cached briefly so the
// data plane does not hit PostgreSQL for every OTLP request; a revoked key
// stops working within the cache TTL.
type KeyCache struct {
	store port.Store
	ttl   time.Duration
	now   func() time.Time

	mu      sync.Mutex
	entries map[string]keyEntry
}

type keyEntry struct {
	key     ingestkey.Key
	err     error
	expires time.Time
	touched time.Time
}

// NewKeyCache creates the authenticator.
func NewKeyCache(store port.Store) *KeyCache {
	return &KeyCache{store: store, ttl: 30 * time.Second, now: time.Now, entries: map[string]keyEntry{}}
}

// Authenticate resolves an ingestion key secret into a tenant.
func (c *KeyCache) Authenticate(ctx context.Context, secret string) (Tenant, error) {
	secret = strings.TrimSpace(secret)
	if !ingestkey.IsKey(secret) || c.store.IngestKeys == nil {
		return Tenant{}, domain.ErrUnauthorized
	}
	hash := ingestkey.Hash(secret)
	now := c.now()
	c.mu.Lock()
	e, ok := c.entries[hash]
	c.mu.Unlock()
	if !ok || now.After(e.expires) {
		k, err := c.store.IngestKeys.GetByHash(ctx, hash)
		e = keyEntry{key: k, err: err, expires: now.Add(c.ttl), touched: e.touched}
		if len(c.entries) > 10000 {
			c.mu.Lock()
			c.entries = map[string]keyEntry{}
			c.mu.Unlock()
		}
	}
	if e.err != nil || !e.key.Active(now) {
		c.put(hash, e)
		return Tenant{}, domain.ErrUnauthorized
	}
	if now.Sub(e.touched) > time.Minute {
		e.touched = now
		_ = c.store.IngestKeys.Touch(context.WithoutCancel(ctx), e.key.ID, now)
	}
	c.put(hash, e)
	return Tenant{OrganizationID: e.key.OrganizationID, ProjectID: e.key.ProjectID, KeyID: e.key.ID}, nil
}

func (c *KeyCache) put(hash string, e keyEntry) {
	c.mu.Lock()
	c.entries[hash] = e
	c.mu.Unlock()
}

// Forget drops cached entries (after a revocation on this replica).
func (c *KeyCache) Forget() {
	c.mu.Lock()
	c.entries = map[string]keyEntry{}
	c.mu.Unlock()
}

// KeyService manages ingestion keys (agents:manage permission).
type KeyService struct {
	store port.Store
	cache *KeyCache
	audit *audit.Service
	now   port.Clock
}

// NewKeyService creates the service.
func NewKeyService(store port.Store, cache *KeyCache, a *audit.Service, now port.Clock) *KeyService {
	return &KeyService{store: store, cache: cache, audit: a, now: now}
}

// Create creates a key; the secret is only returned here.
func (s *KeyService) Create(ctx context.Context, in contract.CreateIngestKeyRequest, ttl time.Duration) (contract.IngestKey, error) {
	p, err := s.store.Projects.Get(ctx, in.ProjectID)
	if err != nil {
		return contract.IngestKey{}, err
	}
	pr, err := auth.Require(ctx, p.OrganizationID, organization.PermManageAgents)
	if err != nil {
		return contract.IngestKey{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return contract.IngestKey{}, fmt.Errorf("%w: name required (max 100 characters)", domain.ErrInvalid)
	}
	secret, hash := ingestkey.Generate()
	now := s.now()
	k := ingestkey.Key{ID: application.NewID("ink"), OrganizationID: p.OrganizationID, ProjectID: p.ID, Name: name,
		Hint: secret[:len(ingestkey.Prefix)+6], Hash: hash, CreatedBy: firstNonEmpty(pr.User.Email, pr.User.ID), CreatedAt: now}
	if ttl > 0 {
		exp := now.Add(ttl)
		k.ExpiresAt = &exp
	}
	if err := s.store.IngestKeys.Create(ctx, k); err != nil {
		return contract.IngestKey{}, err
	}
	s.audit.Record(ctx, p.OrganizationID, "ingest_key.create", k.ID, map[string]any{"name": k.Name, "project": p.ID})
	out := KeyDTO(k)
	out.Secret = secret
	return out, nil
}

// List lists keys of the scope.
func (s *KeyService) List(ctx context.Context, scope port.Scope) ([]contract.IngestKey, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	ks, err := s.store.IngestKeys.List(ctx, scope.OrganizationID, scope.ProjectID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.IngestKey, 0, len(ks))
	for _, k := range ks {
		out = append(out, KeyDTO(k))
	}
	return out, nil
}

// Revoke revokes a key.
func (s *KeyService) Revoke(ctx context.Context, id string) error {
	k, err := s.store.IngestKeys.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := auth.Require(ctx, k.OrganizationID, organization.PermManageAgents); err != nil {
		return err
	}
	if err := s.store.IngestKeys.Revoke(ctx, id, s.now()); err != nil {
		return err
	}
	s.cache.Forget()
	s.audit.Record(ctx, k.OrganizationID, "ingest_key.revoke", k.ID, map[string]any{"name": k.Name})
	return nil
}

// KeyDTO maps a key (never the hash).
func KeyDTO(k ingestkey.Key) contract.IngestKey {
	return contract.IngestKey{ID: k.ID, ProjectID: k.ProjectID, Name: k.Name, Hint: k.Hint, CreatedBy: k.CreatedBy, CreatedAt: k.CreatedAt,
		ExpiresAt: k.ExpiresAt, RevokedAt: k.RevokedAt, LastUsedAt: k.LastUsedAt}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
