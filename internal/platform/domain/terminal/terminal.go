// Package terminal models browser SSH terminal access to monitored servers:
// the per-server SSH credential (stored encrypted) and the recorded sessions.
package terminal

import (
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Authentication methods.
const (
	AuthPassword = "password"
	AuthKey      = "key"
)

// Session states.
const (
	StatusPending = "pending" // ticket issued, WebSocket not attached yet
	StatusActive  = "active"
	StatusClosed  = "closed"
	StatusFailed  = "failed"
)

// Credential is the SSH login used to open a terminal on a server. Secret
// holds the encrypted password / private key / passphrase; it never leaves
// the platform.
type Credential struct {
	ServerID       string
	OrganizationID string
	ProjectID      string
	Host           string
	Port           int
	Username       string
	AuthType       string
	Secret         []byte // ciphertext of Secrets
	// HostKey is the SHA256 fingerprint of the server's SSH host key, pinned
	// on first connection (trust on first use). Empty = not pinned yet.
	HostKey   string
	UpdatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Secrets is the plaintext of Credential.Secret.
type Secrets struct {
	Password   string `json:"password,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

var (
	userRe = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._@-]{0,63}$`)
	// RFC 1123 host names; underscores are tolerated (common in private DNS).
	hostnameRe = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?(\.[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?)*\.?$`)
)

// NormalizeHost validates an SSH host: an IPv4 / IPv6 address (public,
// private, VPN — any address the Platform API can route to) or a DNS name.
// IPv6 brackets are removed; a zone (fe80::1%eth0) is kept.
func NormalizeHost(h string) (string, error) {
	h = strings.TrimSpace(h)
	h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	if h == "" || len(h) > 253 {
		return "", fmt.Errorf("%w: SSH host is required", domain.ErrInvalid)
	}
	ip := h
	if i := strings.IndexByte(h, '%'); i > 0 {
		ip = h[:i]
	}
	if net.ParseIP(ip) != nil {
		return h, nil
	}
	switch {
	case strings.Contains(h, "/"):
		return "", fmt.Errorf("%w: SSH host %q looks like a network (CIDR); enter a single IP address", domain.ErrInvalid, h)
	case strings.Contains(h, "@"):
		return "", fmt.Errorf("%w: SSH host %q contains a user name; put it in the Username field", domain.ErrInvalid, h)
	case strings.Contains(h, ":"):
		return "", fmt.Errorf("%w: SSH host %q contains a port; put the port in the Port field", domain.ErrInvalid, h)
	case !hostnameRe.MatchString(h):
		return "", fmt.Errorf("%w: invalid SSH host %q (expected an IP address or a host name)", domain.ErrInvalid, h)
	}
	return h, nil
}

// Validate checks the non-secret fields.
func (c Credential) Validate() error {
	if _, err := NormalizeHost(c.Host); err != nil {
		return err
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("%w: SSH port must be between 1 and 65535", domain.ErrInvalid)
	}
	if !userRe.MatchString(c.Username) {
		return fmt.Errorf("%w: invalid SSH username %q", domain.ErrInvalid, c.Username)
	}
	switch c.AuthType {
	case AuthPassword, AuthKey:
	default:
		return fmt.Errorf("%w: auth_type must be password or key", domain.ErrInvalid)
	}
	return nil
}

// Validate checks that the secret matches the authentication method.
func (s Secrets) Validate(authType string) error {
	switch authType {
	case AuthPassword:
		if s.Password == "" {
			return fmt.Errorf("%w: password is required", domain.ErrInvalid)
		}
	case AuthKey:
		if strings.TrimSpace(s.PrivateKey) == "" {
			return fmt.Errorf("%w: private key is required", domain.ErrInvalid)
		}
	}
	return nil
}

// Address returns host:port (IPv6 hosts are bracketed).
func (c Credential) Address() string {
	h := strings.TrimSuffix(strings.TrimPrefix(c.Host, "["), "]")
	return net.JoinHostPort(h, fmt.Sprint(c.Port))
}

// Session is one terminal session. Output is recorded to a recording
// (asciicast v2) stored outside PostgreSQL.
type Session struct {
	ID             string
	OrganizationID string
	ProjectID      string
	ServerID       string
	ServerName     string
	UserID         string
	UserEmail      string
	Username       string // SSH login
	Address        string // host:port
	TicketHash     string // single-use WebSocket ticket (SHA-256)
	Status         string
	Cols, Rows     int
	ClientIP       string
	Recording      string // recording key; empty when not recorded
	RecordingBytes int64
	ExitCode       *int
	Error          string
	CreatedAt      time.Time
	ExpiresAt      time.Time // ticket expiry
	StartedAt      *time.Time
	EndedAt        *time.Time
}

// Filter selects sessions.
type Filter struct {
	OrganizationID string
	ServerID       string
	Limit          int
}

// ClampSize bounds terminal dimensions.
func ClampSize(cols, rows int) (int, int) {
	if cols < 10 {
		cols = 80
	}
	if rows < 2 {
		rows = 24
	}
	if cols > 1000 {
		cols = 1000
	}
	if rows > 500 {
		rows = 500
	}
	return cols, rows
}
