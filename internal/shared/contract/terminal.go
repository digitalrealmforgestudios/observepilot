package contract

import "time"

// TerminalCredential describes the SSH login configured for a server. The
// password / private key never leave the platform.
type TerminalCredential struct {
	ServerID           string     `json:"server_id"`
	Configured         bool       `json:"configured"`
	Host               string     `json:"host,omitempty"`
	Port               int        `json:"port,omitempty"`
	Username           string     `json:"username,omitempty"`
	AuthType           string     `json:"auth_type,omitempty"` // password | key
	HostKeyFingerprint string     `json:"host_key_fingerprint,omitempty"`
	UpdatedBy          string     `json:"updated_by,omitempty"`
	UpdatedAt          *time.Time `json:"updated_at,omitempty"`
}

// PutTerminalCredentialRequest creates or updates a server's SSH login.
// Empty secret fields keep the stored secret when the auth type is unchanged.
type PutTerminalCredentialRequest struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	AuthType     string `json:"auth_type"`
	Password     string `json:"password,omitempty"`
	PrivateKey   string `json:"private_key,omitempty"`
	Passphrase   string `json:"passphrase,omitempty"`
	ResetHostKey bool   `json:"reset_host_key,omitempty"`
}

// TestTerminalCredentialResult is the outcome of a connection test from the
// Platform API host: reachability, SSH handshake and login (no shell).
type TestTerminalCredentialResult struct {
	OK                 bool   `json:"ok"`
	Stage              string `json:"stage"` // ok | validate | connect | host_key | auth
	Message            string `json:"message"`
	Address            string `json:"address"`
	HostKeyFingerprint string `json:"host_key_fingerprint,omitempty"`
	LatencyMS          int64  `json:"latency_ms"`
}

// OpenTerminalRequest asks for a terminal session ticket.
type OpenTerminalRequest struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// TerminalTicket lets the browser attach to a session over WebSocket once,
// within a short time.
type TerminalTicket struct {
	SessionID    string    `json:"session_id"`
	Ticket       string    `json:"ticket"`
	WebSocketURL string    `json:"websocket_url"`
	ExpiresAt    time.Time `json:"expires_at"`
	Recorded     bool      `json:"recorded"`
}

// TerminalSession is one (recorded) terminal session.
type TerminalSession struct {
	ID             string     `json:"id"`
	ServerID       string     `json:"server_id"`
	ServerName     string     `json:"server_name"`
	User           string     `json:"user"`
	Username       string     `json:"username"`
	Address        string     `json:"address"`
	Status         string     `json:"status"`
	ClientIP       string     `json:"client_ip,omitempty"`
	Recorded       bool       `json:"recorded"`
	RecordingBytes int64      `json:"recording_bytes"`
	ExitCode       *int       `json:"exit_code,omitempty"`
	Error          string     `json:"error,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
}

// Terminal WebSocket protocol: binary frames carry raw terminal bytes in
// both directions; text frames carry TerminalControl JSON messages.
const (
	TerminalMsgResize = "resize" // client -> server: cols, rows
	TerminalMsgPing   = "ping"   // client -> server (keepalive)
	TerminalMsgReady  = "ready"  // server -> client: shell started
	TerminalMsgExit   = "exit"   // server -> client: code
	TerminalMsgError  = "error"  // server -> client: message
)

// TerminalControl is a text frame of the terminal WebSocket.
type TerminalControl struct {
	Type    string `json:"type"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Code    *int   `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	// ready: what the session is connected to.
	Address  string `json:"address,omitempty"`
	Username string `json:"username,omitempty"`
	Recorded bool   `json:"recorded,omitempty"`
}
