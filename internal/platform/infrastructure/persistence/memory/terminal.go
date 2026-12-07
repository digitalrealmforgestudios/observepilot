package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/terminal"
)

// TerminalRepo is the in-memory port.TerminalRepository.
type TerminalRepo struct {
	mu       sync.RWMutex
	creds    map[string]terminal.Credential
	sessions map[string]terminal.Session
}

// NewTerminalRepo creates an empty repository.
func NewTerminalRepo() *TerminalRepo {
	return &TerminalRepo{creds: map[string]terminal.Credential{}, sessions: map[string]terminal.Session{}}
}

func (r *TerminalRepo) PutCredential(_ context.Context, c terminal.Credential) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.Secret = append([]byte(nil), c.Secret...)
	r.creds[c.ServerID] = c
	return nil
}

func (r *TerminalRepo) GetCredential(_ context.Context, serverID string) (terminal.Credential, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.creds[serverID]
	if !ok {
		return c, domain.ErrNotFound
	}
	return c, nil
}

func (r *TerminalRepo) ListCredentials(_ context.Context, orgID string) ([]terminal.Credential, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []terminal.Credential
	for _, c := range r.creds {
		if c.OrganizationID == orgID {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out, nil
}

func (r *TerminalRepo) DeleteCredential(_ context.Context, serverID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.creds[serverID]; !ok {
		return domain.ErrNotFound
	}
	delete(r.creds, serverID)
	return nil
}

func (r *TerminalRepo) PinHostKey(_ context.Context, serverID, fp string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.creds[serverID]; ok && c.HostKey == "" {
		c.HostKey = fp
		r.creds[serverID] = c
	}
	return nil
}

func (r *TerminalRepo) CreateSession(_ context.Context, s terminal.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.sessions[s.ID]; ok {
		return domain.ErrConflict
	}
	r.sessions[s.ID] = s
	return nil
}

func (r *TerminalRepo) GetSession(_ context.Context, id string) (terminal.Session, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.sessions[id]
	if !ok {
		return s, domain.ErrNotFound
	}
	return s, nil
}

func (r *TerminalRepo) ActivateSession(_ context.Context, id string, at time.Time, clientIP string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[id]
	if !ok || s.Status != terminal.StatusPending || at.After(s.ExpiresAt) {
		return domain.ErrConflict
	}
	s.Status, s.StartedAt, s.ClientIP = terminal.StatusActive, &at, clientIP
	r.sessions[id] = s
	return nil
}

func (r *TerminalRepo) UpdateSession(_ context.Context, s terminal.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.sessions[s.ID]; !ok {
		return domain.ErrNotFound
	}
	r.sessions[s.ID] = s
	return nil
}

func (r *TerminalRepo) ListSessions(_ context.Context, f terminal.Filter) ([]terminal.Session, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []terminal.Session
	for _, s := range r.sessions {
		if s.OrganizationID == f.OrganizationID && s.Status != terminal.StatusPending && (f.ServerID == "" || s.ServerID == f.ServerID) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (r *TerminalRepo) PurgeSessionsBefore(_ context.Context, before time.Time) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var keys []string
	for id, s := range r.sessions {
		t := s.CreatedAt
		if s.EndedAt != nil {
			t = *s.EndedAt
		}
		if t.Before(before) {
			keys = append(keys, s.Recording)
			delete(r.sessions, id)
		}
	}
	return keys, nil
}
