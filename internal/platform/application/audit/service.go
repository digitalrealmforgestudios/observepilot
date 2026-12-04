// Package audit records security-relevant actions (AGENTS.md §14.2, Phase 9).
package audit

import (
	"context"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

type actorKey struct{}

// Actor identifies who performed an action.
type Actor struct {
	ID   string
	Type string // user, agent, system
}

// WithActor stores the actor in ctx.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

func actorFrom(ctx context.Context) Actor {
	if a, ok := ctx.Value(actorKey{}).(Actor); ok {
		return a
	}
	return Actor{ID: "system", Type: "system"}
}

// Service writes audit entries. Failures are logged but never block the action.
type Service struct {
	repo port.AuditRepository
	log  *zap.Logger
	now  port.Clock
}

// NewService creates the audit service.
func NewService(repo port.AuditRepository, log *zap.Logger, now port.Clock) *Service {
	return &Service{repo: repo, log: log, now: now}
}

// Record appends an audit entry.
func (s *Service) Record(ctx context.Context, orgID, action, target string, meta map[string]any) {
	if s == nil {
		return
	}
	a := actorFrom(ctx)
	e := contract.AuditLog{ID: application.NewID("aud"), OrganizationID: orgID, Actor: a.ID, ActorType: a.Type, Action: action, Target: target, Metadata: meta, CreatedAt: s.now()}
	if err := s.repo.Append(context.WithoutCancel(ctx), e); err != nil {
		s.log.Warn("audit append failed", zap.String("action", action), zap.Error(err))
	}
}

// List returns recent audit entries of an organization.
func (s *Service) List(ctx context.Context, orgID string, limit int) ([]contract.AuditLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	return s.repo.List(ctx, orgID, limit)
}
