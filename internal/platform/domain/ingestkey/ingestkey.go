// Package ingestkey models project-scoped ingestion keys. Applications that
// do not run next to an ObservePilot agent (serverless, PaaS, other clouds)
// send OTLP directly to the data plane with an ingestion key. Keys are
// stored hashed and are write-only: they cannot read any data.
package ingestkey

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"
)

// Prefix identifies ingestion keys (vs. agent credentials).
const Prefix = "opk_"

// Key is an ingestion key.
type Key struct {
	ID             string
	OrganizationID string
	ProjectID      string
	Name           string
	// Hint is the first characters of the secret, shown to identify the key.
	Hint       string
	Hash       string
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	RevokedAt  *time.Time
	LastUsedAt *time.Time
}

// Active reports whether the key may be used at now.
func (k Key) Active(now time.Time) bool {
	return k.RevokedAt == nil && (k.ExpiresAt == nil || now.Before(*k.ExpiresAt))
}

// Generate returns a new random secret (shown once) and its hash.
func Generate() (secret, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	secret = Prefix + strings.TrimRight(base64.RawURLEncoding.EncodeToString(b), "=")
	return secret, Hash(secret)
}

// Hash returns the stored representation of a secret.
func Hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// IsKey reports whether a bearer token looks like an ingestion key.
func IsKey(token string) bool { return strings.HasPrefix(token, Prefix) }
