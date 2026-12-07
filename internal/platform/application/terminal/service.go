// Package terminal implements browser SSH terminals to monitored servers.
//
// Flow: an operator (infra:operate) asks for a session; the platform returns
// a single-use, short-lived ticket. The browser opens a WebSocket with that
// ticket; the platform then logs in over SSH with the server's stored
// credential (encrypted at rest, host key pinned on first use), relays the
// PTY and records the output (asciicast v2) for later replay.
package terminal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/terminal"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// ErrDisabled is returned when no encryption key is configured.
var ErrDisabled = fmt.Errorf("%w: web terminal is disabled (set terminal.encryption_key on the Platform API)", domain.ErrUnavailable)

// Options configure the service.
type Options struct {
	// WebSocketBase is the browser-reachable base URL of the API (ws:// or wss://).
	WebSocketBase     string
	TicketTTL         time.Duration
	DialTimeout       time.Duration
	Record            bool
	MaxRecordingBytes int64
}

// Service implements the terminal use cases.
type Service struct {
	store  port.Store
	box    port.SecretBox
	dialer port.SSHDialer
	rec    port.RecordingStore
	audit  *audit.Service
	log    *zap.Logger
	now    port.Clock
	opts   Options
}

// NewService creates the service. box nil disables the terminal.
func NewService(store port.Store, box port.SecretBox, dialer port.SSHDialer, rec port.RecordingStore, a *audit.Service, log *zap.Logger, now port.Clock, o Options) *Service {
	if o.TicketTTL <= 0 {
		o.TicketTTL = time.Minute
	}
	if o.DialTimeout <= 0 {
		o.DialTimeout = 15 * time.Second
	}
	if rec == nil {
		o.Record = false
	}
	return &Service{store: store, box: box, dialer: dialer, rec: rec, audit: a, log: log, now: now, opts: o}
}

// Enabled reports whether the terminal can be used.
func (s *Service) Enabled() bool { return s != nil && s.box != nil && s.dialer != nil }

func (s *Service) guard(ctx context.Context, serverID string, perm organization.Permission) (auth.Principal, string, string, error) {
	if !s.Enabled() {
		return auth.Principal{}, "", "", ErrDisabled
	}
	sv, err := s.store.Servers.Get(ctx, serverID)
	if err != nil {
		return auth.Principal{}, "", "", err
	}
	p, err := auth.Require(ctx, sv.OrganizationID, perm)
	if err != nil {
		return p, "", "", err
	}
	return p, sv.OrganizationID, sv.ProjectID, nil
}

func toDTO(c terminal.Credential) contract.TerminalCredential {
	t := c.UpdatedAt
	return contract.TerminalCredential{
		ServerID: c.ServerID, Configured: true, Host: c.Host, Port: c.Port, Username: c.Username, AuthType: c.AuthType,
		HostKeyFingerprint: c.HostKey, UpdatedBy: c.UpdatedBy, UpdatedAt: &t,
	}
}

// ListCredentials lists the SSH logins configured in an organization.
func (s *Service) ListCredentials(ctx context.Context, orgID string) ([]contract.TerminalCredential, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if _, err := auth.Require(ctx, orgID, organization.PermOperate); err != nil {
		return nil, err
	}
	cs, err := s.store.Terminal.ListCredentials(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.TerminalCredential, 0, len(cs))
	for _, c := range cs {
		out = append(out, toDTO(c))
	}
	return out, nil
}

// GetCredential returns the SSH login of a server (without secrets).
func (s *Service) GetCredential(ctx context.Context, serverID string) (contract.TerminalCredential, error) {
	if _, _, _, err := s.guard(ctx, serverID, organization.PermOperate); err != nil {
		return contract.TerminalCredential{}, err
	}
	c, err := s.store.Terminal.GetCredential(ctx, serverID)
	if errors.Is(err, domain.ErrNotFound) {
		return contract.TerminalCredential{ServerID: serverID}, nil
	}
	if err != nil {
		return contract.TerminalCredential{}, err
	}
	return toDTO(c), nil
}

// draft is a credential built from a request, before it is stored.
type draft struct {
	cred       terminal.Credential
	sec        terminal.Secrets // plaintext (also when the stored secret is kept)
	keepSecret bool
}

// resolve validates a request and merges it with the stored credential:
// empty secret fields keep the stored secret when the auth type is unchanged,
// and the pinned host key stays valid while the target address is unchanged.
func (s *Service) resolve(ctx context.Context, serverID, orgID, projectID, actor string, in contract.PutTerminalCredentialRequest) (draft, error) {
	if in.Port == 0 {
		in.Port = 22
	}
	host, err := terminal.NormalizeHost(in.Host)
	if err != nil {
		return draft{}, err
	}
	now := s.now()
	c := terminal.Credential{
		ServerID: serverID, OrganizationID: orgID, ProjectID: projectID,
		Host: host, Port: in.Port, Username: strings.TrimSpace(in.Username), AuthType: in.AuthType,
		UpdatedBy: actor, CreatedAt: now, UpdatedAt: now,
	}
	if err := c.Validate(); err != nil {
		return draft{}, err
	}
	old, oldErr := s.store.Terminal.GetCredential(ctx, serverID)
	if oldErr != nil && !errors.Is(oldErr, domain.ErrNotFound) {
		return draft{}, oldErr
	}
	exists := oldErr == nil
	if exists {
		c.CreatedAt = old.CreatedAt
		if !in.ResetHostKey && old.Address() == c.Address() {
			c.HostKey = old.HostKey
		}
	}
	d := draft{cred: c, sec: terminal.Secrets{Password: in.Password, PrivateKey: strings.TrimSpace(in.PrivateKey), Passphrase: in.Passphrase}}
	if exists && old.AuthType == c.AuthType && d.sec.Password == "" && d.sec.PrivateKey == "" {
		cur, err := s.openSecrets(old)
		if err != nil {
			return draft{}, err
		}
		if c.AuthType == terminal.AuthKey && in.Passphrase != "" {
			cur.Passphrase = in.Passphrase // passphrase change only: re-sealed below
		} else {
			d.keepSecret = true
			d.cred.Secret = old.Secret
		}
		d.sec = cur
	}
	if err := d.sec.Validate(c.AuthType); err != nil {
		if exists && old.AuthType != c.AuthType {
			return draft{}, fmt.Errorf("%w (the authentication method changed, so the new secret is required)", err)
		}
		return draft{}, err
	}
	if c.AuthType == terminal.AuthKey {
		d.sec.PrivateKey = strings.TrimSpace(d.sec.PrivateKey) + "\n"
		if err := s.dialer.CheckPrivateKey([]byte(d.sec.PrivateKey), []byte(d.sec.Passphrase)); err != nil {
			return draft{}, fmt.Errorf("%w: %v", domain.ErrInvalid, err)
		}
		d.sec.Password = ""
	} else {
		d.sec.PrivateKey, d.sec.Passphrase = "", ""
	}
	return d, nil
}

// PutCredential creates or updates the SSH login of a server. Host may be
// any address the Platform API host can reach: public, private LAN or VPN.
func (s *Service) PutCredential(ctx context.Context, serverID string, in contract.PutTerminalCredentialRequest) (contract.TerminalCredential, error) {
	p, orgID, projectID, err := s.guard(ctx, serverID, organization.PermOperate)
	if err != nil {
		return contract.TerminalCredential{}, err
	}
	d, err := s.resolve(ctx, serverID, orgID, projectID, firstNonEmpty(p.User.Email, p.User.ID), in)
	if err != nil {
		return contract.TerminalCredential{}, err
	}
	c := d.cred
	if !d.keepSecret {
		plain, _ := json.Marshal(d.sec)
		ct, err := s.box.Seal(plain, []byte(serverID))
		if err != nil {
			return contract.TerminalCredential{}, err
		}
		c.Secret = ct
	}
	if err := s.store.Terminal.PutCredential(ctx, c); err != nil {
		return contract.TerminalCredential{}, err
	}
	s.audit.Record(ctx, orgID, "terminal.credential.update", serverID, map[string]any{
		"host": c.Host, "port": c.Port, "username": c.Username, "auth_type": c.AuthType,
		"secret_changed": !d.keepSecret, "host_key_reset": in.ResetHostKey,
	})
	return toDTO(c), nil
}

// TestCredential checks, from the Platform API host, that the server is
// reachable on host:port and that the login works — without saving anything
// and without starting a shell. Empty secret fields use the stored secret.
func (s *Service) TestCredential(ctx context.Context, serverID string, in contract.PutTerminalCredentialRequest) (contract.TestTerminalCredentialResult, error) {
	p, orgID, projectID, err := s.guard(ctx, serverID, organization.PermOperate)
	if err != nil {
		return contract.TestTerminalCredentialResult{}, err
	}
	d, err := s.resolve(ctx, serverID, orgID, projectID, firstNonEmpty(p.User.Email, p.User.ID), in)
	if err != nil {
		if errors.Is(err, domain.ErrInvalid) {
			return contract.TestTerminalCredentialResult{Stage: "validate", Message: err.Error()}, nil
		}
		return contract.TestTerminalCredentialResult{}, err
	}
	res := contract.TestTerminalCredentialResult{Address: d.cred.Address()}
	start := time.Now()
	fp, err := s.dialer.Check(ctx, port.SSHTarget{
		Address: d.cred.Address(), Username: d.cred.Username, Password: d.sec.Password,
		PrivateKey: []byte(d.sec.PrivateKey), Passphrase: []byte(d.sec.Passphrase), HostKey: d.cred.HostKey,
		Timeout: s.opts.DialTimeout,
	})
	res.LatencyMS, res.HostKeyFingerprint = time.Since(start).Milliseconds(), fp
	switch {
	case err == nil:
		res.OK, res.Stage = true, "ok"
		res.Message = fmt.Sprintf("Connected and logged in as %s on %s", d.cred.Username, res.Address)
	case errors.Is(err, domain.ErrUnauthorized):
		res.Stage, res.Message = "auth", err.Error()
	case errors.Is(err, domain.ErrConflict):
		res.Stage, res.Message = "host_key", err.Error()
	case errors.Is(err, domain.ErrInvalid):
		res.Stage, res.Message = "validate", err.Error()
	default:
		res.Stage, res.Message = "connect", err.Error()
	}
	s.audit.Record(ctx, orgID, "terminal.credential.test", serverID, map[string]any{"address": res.Address, "username": d.cred.Username, "ok": res.OK, "stage": res.Stage})
	return res, nil
}

// DeleteCredential removes the SSH login of a server.
func (s *Service) DeleteCredential(ctx context.Context, serverID string) error {
	_, orgID, _, err := s.guard(ctx, serverID, organization.PermOperate)
	if err != nil {
		return err
	}
	if err := s.store.Terminal.DeleteCredential(ctx, serverID); err != nil {
		return err
	}
	s.audit.Record(ctx, orgID, "terminal.credential.delete", serverID, nil)
	return nil
}

func (s *Service) openSecrets(c terminal.Credential) (terminal.Secrets, error) {
	plain, err := s.box.Open(c.Secret, []byte(c.ServerID))
	if err != nil {
		return terminal.Secrets{}, fmt.Errorf("%w: stored SSH credential cannot be decrypted (was terminal.encryption_key changed?) — save the credential again", domain.ErrUnavailable)
	}
	var sec terminal.Secrets
	if err := json.Unmarshal(plain, &sec); err != nil {
		return terminal.Secrets{}, err
	}
	return sec, nil
}

// Open creates a pending session and returns its single-use ticket.
func (s *Service) Open(ctx context.Context, serverID string, in contract.OpenTerminalRequest) (contract.TerminalTicket, error) {
	p, orgID, projectID, err := s.guard(ctx, serverID, organization.PermOperate)
	if err != nil {
		return contract.TerminalTicket{}, err
	}
	cred, err := s.store.Terminal.GetCredential(ctx, serverID)
	if errors.Is(err, domain.ErrNotFound) {
		return contract.TerminalTicket{}, fmt.Errorf("%w: no SSH credential is configured for this server", domain.ErrConflict)
	}
	if err != nil {
		return contract.TerminalTicket{}, err
	}
	sv, err := s.store.Servers.Get(ctx, serverID)
	if err != nil {
		return contract.TerminalTicket{}, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return contract.TerminalTicket{}, err
	}
	ticket := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	cols, rows := terminal.ClampSize(in.Cols, in.Rows)
	sess := terminal.Session{
		ID: application.NewID("term"), OrganizationID: orgID, ProjectID: projectID, ServerID: serverID,
		ServerName: firstNonEmpty(sv.Name, sv.Hostname), UserID: p.User.ID, UserEmail: firstNonEmpty(p.User.Email, p.User.ID),
		Username: cred.Username, Address: cred.Address(), TicketHash: hashTicket(ticket), Status: terminal.StatusPending,
		Cols: cols, Rows: rows, CreatedAt: now, ExpiresAt: now.Add(s.opts.TicketTTL),
	}
	if err := s.store.Terminal.CreateSession(ctx, sess); err != nil {
		return contract.TerminalTicket{}, err
	}
	wsURL, err := s.websocketURL(sess.ID)
	if err != nil {
		return contract.TerminalTicket{}, err
	}
	return contract.TerminalTicket{SessionID: sess.ID, Ticket: ticket, WebSocketURL: wsURL, ExpiresAt: sess.ExpiresAt, Recorded: s.opts.Record}, nil
}

func (s *Service) websocketURL(sessionID string) (string, error) {
	u, err := url.Parse(strings.TrimRight(s.opts.WebSocketBase, "/"))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: terminal.websocket_url / http.public_url is not a valid URL", domain.ErrUnavailable)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	u.Path += "/api/v1/terminal/sessions/" + sessionID + "/ws"
	return u.String(), nil
}

func hashTicket(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// Attach redeems a ticket, logs in over SSH and returns the live session.
// The caller must call Live.Finish.
func (s *Service) Attach(ctx context.Context, sessionID, ticket, clientIP string) (*Live, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	sess, err := s.store.Terminal.GetSession(ctx, sessionID)
	if err != nil || ticket == "" || subtle.ConstantTimeCompare([]byte(sess.TicketHash), []byte(hashTicket(ticket))) != 1 {
		return nil, fmt.Errorf("%w: invalid terminal ticket", domain.ErrUnauthorized)
	}
	now := s.now()
	if sess.Status != terminal.StatusPending {
		return nil, fmt.Errorf("%w: terminal ticket already used", domain.ErrConflict)
	}
	if now.After(sess.ExpiresAt) {
		return nil, fmt.Errorf("%w: terminal ticket expired, open the session again", domain.ErrExpired)
	}
	if err := s.store.Terminal.ActivateSession(ctx, sess.ID, now, clientIP); err != nil {
		return nil, fmt.Errorf("%w: terminal ticket already used", domain.ErrConflict)
	}
	sess.Status, sess.StartedAt, sess.ClientIP = terminal.StatusActive, &now, clientIP
	ctx = audit.WithActor(ctx, audit.Actor{ID: sess.UserEmail, Type: "user"})

	fail := func(err error) (*Live, error) {
		end := s.now()
		sess.Status, sess.EndedAt, sess.Error = terminal.StatusFailed, &end, err.Error()
		_ = s.store.Terminal.UpdateSession(context.WithoutCancel(ctx), sess)
		s.audit.Record(ctx, sess.OrganizationID, "terminal.session.failed", sess.ServerID, map[string]any{"session_id": sess.ID, "address": sess.Address, "username": sess.Username, "error": err.Error()})
		return nil, err
	}
	// The role may have changed since the ticket was issued.
	m, err := s.store.Orgs.Membership(ctx, sess.OrganizationID, sess.UserID)
	if err != nil || !m.Role.Allows(organization.PermOperate) {
		return fail(fmt.Errorf("%w: requires %s in organization", domain.ErrForbidden, organization.PermOperate))
	}
	cred, err := s.store.Terminal.GetCredential(ctx, sess.ServerID)
	if err != nil {
		return fail(fmt.Errorf("%w: no SSH credential is configured for this server", domain.ErrConflict))
	}
	sec, err := s.openSecrets(cred)
	if err != nil {
		return fail(err)
	}
	shell, fp, err := s.dialer.Open(ctx, port.SSHTarget{
		Address: cred.Address(), Username: cred.Username, Password: sec.Password,
		PrivateKey: []byte(sec.PrivateKey), Passphrase: []byte(sec.Passphrase),
		HostKey: cred.HostKey, Cols: sess.Cols, Rows: sess.Rows, Term: "xterm-256color", Timeout: s.opts.DialTimeout,
	})
	if err != nil {
		return fail(err)
	}
	if cred.HostKey == "" && fp != "" {
		if err := s.store.Terminal.PinHostKey(ctx, cred.ServerID, fp); err != nil {
			s.log.Warn("pin host key", zap.String("server_id", cred.ServerID), zap.Error(err))
		}
	}

	l := &Live{svc: s, sess: sess, shell: shell, start: now}
	if s.opts.Record {
		key := fmt.Sprintf("%s/%s/%s.cast", sess.OrganizationID, now.Format("2006/01/02"), sess.ID)
		if w, err := s.rec.Create(ctx, key); err != nil {
			s.log.Warn("terminal recording unavailable", zap.String("session_id", sess.ID), zap.Error(err))
		} else {
			l.rec = newRecorder(w, s.opts.MaxRecordingBytes, sess, now)
			l.sess.Recording = key
		}
	}
	_ = s.store.Terminal.UpdateSession(context.WithoutCancel(ctx), l.sess)
	s.audit.Record(ctx, sess.OrganizationID, "terminal.session.start", sess.ServerID, map[string]any{
		"session_id": sess.ID, "address": sess.Address, "username": sess.Username, "client_ip": clientIP, "recorded": l.rec != nil,
	})
	return l, nil
}

// Live is an attached terminal session.
type Live struct {
	svc   *Service
	sess  terminal.Session
	shell port.Shell
	rec   *recorder
	start time.Time
	once  sync.Once
}

// Session returns the session metadata.
func (l *Live) Session() terminal.Session { return l.sess }

// Recorded reports whether output is recorded.
func (l *Live) Recorded() bool { return l.rec != nil }

// Read reads PTY output (and records it).
func (l *Live) Read(p []byte) (int, error) {
	n, err := l.shell.Read(p)
	if n > 0 && l.rec != nil {
		l.rec.output(p[:n])
	}
	return n, err
}

// Write sends keyboard input.
func (l *Live) Write(p []byte) (int, error) { return l.shell.Write(p) }

// Resize changes the PTY size.
func (l *Live) Resize(cols, rows int) error {
	cols, rows = terminal.ClampSize(cols, rows)
	if l.rec != nil {
		l.rec.resize(cols, rows)
	}
	return l.shell.Resize(cols, rows)
}

// Wait blocks until the remote shell exits.
func (l *Live) Wait() (int, error) { return l.shell.Wait() }

// Finish closes the shell and the recording and stores the outcome.
func (l *Live) Finish(exitCode *int, reason string) {
	l.once.Do(func() {
		_ = l.shell.Close()
		s := l.svc
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		end := s.now()
		l.sess.Status, l.sess.EndedAt, l.sess.ExitCode, l.sess.Error = terminal.StatusClosed, &end, exitCode, reason
		if l.rec != nil {
			n, err := l.rec.close()
			l.sess.RecordingBytes = n
			if err != nil {
				s.log.Warn("terminal recording close", zap.String("session_id", l.sess.ID), zap.Error(err))
			}
		}
		if err := s.store.Terminal.UpdateSession(ctx, l.sess); err != nil {
			s.log.Warn("terminal session update", zap.String("session_id", l.sess.ID), zap.Error(err))
		}
		meta := map[string]any{"session_id": l.sess.ID, "duration_seconds": int(end.Sub(l.start).Seconds()), "recording_bytes": l.sess.RecordingBytes}
		if exitCode != nil {
			meta["exit_code"] = *exitCode
		}
		if reason != "" {
			meta["reason"] = reason
		}
		s.audit.Record(audit.WithActor(ctx, audit.Actor{ID: l.sess.UserEmail, Type: "user"}), l.sess.OrganizationID, "terminal.session.end", l.sess.ServerID, meta)
	})
}

// ListSessions lists terminal sessions (audit:read).
func (s *Service) ListSessions(ctx context.Context, orgID, serverID string, limit int) ([]contract.TerminalSession, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermAudit); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	ss, err := s.store.Terminal.ListSessions(ctx, terminal.Filter{OrganizationID: orgID, ServerID: serverID, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]contract.TerminalSession, 0, len(ss))
	for _, x := range ss {
		out = append(out, contract.TerminalSession{
			ID: x.ID, ServerID: x.ServerID, ServerName: x.ServerName, User: x.UserEmail, Username: x.Username, Address: x.Address,
			Status: x.Status, ClientIP: x.ClientIP, Recorded: x.Recording != "", RecordingBytes: x.RecordingBytes, ExitCode: x.ExitCode,
			Error: x.Error, CreatedAt: x.CreatedAt, StartedAt: x.StartedAt, EndedAt: x.EndedAt,
		})
	}
	return out, nil
}

// Recording opens the recording of a session (audit:read). Replays are audited.
func (s *Service) Recording(ctx context.Context, sessionID string) (io.ReadCloser, int64, error) {
	sess, err := s.store.Terminal.GetSession(ctx, sessionID)
	if err != nil {
		return nil, 0, err
	}
	if _, err := auth.Require(ctx, sess.OrganizationID, organization.PermAudit); err != nil {
		return nil, 0, err
	}
	if sess.Recording == "" || s.rec == nil {
		return nil, 0, fmt.Errorf("%w: this session has no recording", domain.ErrNotFound)
	}
	r, n, err := s.rec.Open(ctx, sess.Recording)
	if err != nil {
		return nil, 0, err
	}
	s.audit.Record(ctx, sess.OrganizationID, "terminal.recording.view", sess.ServerID, map[string]any{"session_id": sess.ID})
	return r, n, nil
}

// Purge deletes sessions (and recordings) that ended before the cutoff.
func (s *Service) Purge(ctx context.Context, before time.Time) (int, error) {
	if s == nil || s.store.Terminal == nil {
		return 0, nil
	}
	keys, err := s.store.Terminal.PurgeSessionsBefore(ctx, before)
	if err != nil {
		return 0, err
	}
	for _, k := range keys {
		if k != "" && s.rec != nil {
			if err := s.rec.Delete(ctx, k); err != nil {
				s.log.Debug("delete recording", zap.String("key", k), zap.Error(err))
			}
		}
	}
	return len(keys), nil
}

func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}
