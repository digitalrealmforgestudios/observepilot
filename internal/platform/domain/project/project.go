// Package project models projects inside an organization.
package project

import (
	"fmt"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Project groups infrastructure inside an organization.
type Project struct {
	ID             string
	OrganizationID string
	Slug           string
	Name           string
	CreatedAt      time.Time
}

// Validate checks invariants.
func (p Project) Validate() error {
	if p.OrganizationID == "" {
		return fmt.Errorf("%w: organization is required", domain.ErrInvalid)
	}
	if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Slug) == "" {
		return fmt.Errorf("%w: project name and slug are required", domain.ErrInvalid)
	}
	return nil
}
