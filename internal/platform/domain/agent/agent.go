// Package agent models agent identities, credentials and enrollment tokens
// (AGENTS.md §11.2). Secrets are only ever stored hashed.
package agent

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"
)

// Default lifetimes.
const (
	DefaultEnrollmentTTL = time.Hour
	MaxEnrollmentTTL     = 7 * 24 * time.Hour
	CredentialLifetime   = 90 * 24 * time.Hour
	StaleAfter           = 90 * time.Second // 3 missed heartbeats at the default 30s interval
)

// Status of an agent.
const (
	StatusOnline  = "online"
	StatusOffline = "offline"
	StatusPending = "pending"
	StatusRevoked = "revoked"
)

// EnrollmentToken is a short-lived, single-use, hashed, project-scoped and
// revocable token.
type EnrollmentToken struct {
	ID             string
	OrganizationID string
	ProjectID      string
	TokenHash      string
	Description    string
	Labels         map[string]string
	ExpiresAt      time.Time
	UsedAt         *time.Time
	UsedByAgent    string
	RevokedAt      *time.Time
	CreatedBy      string
	CreatedAt      time.Time
}

// Usable reports whether the token can be redeemed now.
func (t EnrollmentToken) Usable(now time.Time) bool {
	return t.UsedAt == nil && t.RevokedAt == nil && now.Before(t.ExpiresAt)
}

// Agent is a dedicated machine identity (never a human token).
type Agent struct {
	ID                  string
	OrganizationID      string
	ProjectID           string
	ServerID            string
	Hostname            string
	HostID              string
	Mode                string
	Version             string
	DesiredVersion      string
	CredentialHash      string
	PrevCredentialHash  string // accepted briefly during rotation
	CredentialExpiresAt time.Time
	RotateRequested     bool
	LastHeartbeat       *time.Time
	AppliedConfig       int64
	StatusJSON          []byte // last heartbeat payload (collectors, capabilities, stats)
	RevokedAt           *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Status computes the connectivity status.
func (a Agent) Status(now time.Time) string {
	switch {
	case a.RevokedAt != nil:
		return StatusRevoked
	case a.LastHeartbeat == nil:
		return StatusPending
	case now.Sub(*a.LastHeartbeat) > StaleAfter:
		return StatusOffline
	default:
		return StatusOnline
	}
}

// CredentialMatches verifies a presented credential in constant time.
func (a Agent) CredentialMatches(secret string) bool {
	h := HashSecret(secret)
	if subtle.ConstantTimeCompare([]byte(h), []byte(a.CredentialHash)) == 1 {
		return true
	}
	return a.PrevCredentialHash != "" && subtle.ConstantTimeCompare([]byte(h), []byte(a.PrevCredentialHash)) == 1
}

// GenerateSecret creates a random secret with the given prefix.
func GenerateSecret(prefix string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// HashSecret hashes a high-entropy secret. Tokens are 256-bit random values,
// so a fast hash is appropriate (no password stretching needed).
func HashSecret(secret string) string {
	h := sha256.Sum256([]byte(strings.TrimSpace(secret)))
	return hex.EncodeToString(h[:])
}

// RemoteConfig is the versioned agent configuration managed centrally.
type RemoteConfig struct {
	ProjectID string
	AgentID   string // empty = project default
	Version   int64
	Document  []byte // JSON contract.RemoteConfig (without version)
	UpdatedBy string
	UpdatedAt time.Time
}

// Release describes an agent build available for upgrades.
type Release struct {
	Version string
	OS      string
	Arch    string
	URL     string
	SHA256  string
}
