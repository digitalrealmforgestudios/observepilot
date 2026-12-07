package handler_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
	"golang.org/x/crypto/ssh"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	terminalapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/terminal"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/handler"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/user"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/memory"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/terminal/recording"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/terminal/secretbox"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/terminal/sshclient"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// fakeSSHD is a minimal SSH server: password "secret", PTY + shell that
// echoes input and exits with status 3 on "exit\r".
type fakeSSHD struct {
	userKey ssh.PublicKey // accepted for user "deploy"
	addr    string
	mu      sync.Mutex
	sizes   []string
	hostKey ssh.Signer
}

func startSSHD(t *testing.T) *fakeSSHD {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	d := &fakeSSHD{hostKey: signer}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if c.User() == "deploy" && d.userKey != nil && bytes.Equal(k.Marshal(), d.userKey.Marshal()) {
			return nil, nil
		}
		return nil, errors.New("denied")
	}, PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if c.User() == "root" && string(pw) == "secret" {
			return nil, nil
		}
		return nil, errors.New("denied")
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	d.addr = ln.Addr().String()
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go d.serve(nc, cfg)
		}
	}()
	return d
}

func (d *fakeSSHD) serve(nc net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		ch, creqs, err := nch.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range creqs {
				switch r.Type {
				case "pty-req", "window-change":
					p := r.Payload
					if r.Type == "pty-req" {
						n := binary.BigEndian.Uint32(p)
						p = p[4+n:]
					}
					cols, rows := binary.BigEndian.Uint32(p), binary.BigEndian.Uint32(p[4:])
					d.mu.Lock()
					d.sizes = append(d.sizes, strconv.Itoa(int(cols))+"x"+strconv.Itoa(int(rows)))
					d.mu.Unlock()
					_ = r.Reply(true, nil)
				case "shell":
					_ = r.Reply(true, nil)
					go func() {
						_, _ = ch.Write([]byte("welcome $ "))
						var all []byte
						buf := make([]byte, 1024)
						for {
							n, err := ch.Read(buf)
							if err != nil {
								return
							}
							all = append(all, buf[:n]...)
							_, _ = ch.Write(buf[:n])
							if bytes.Contains(all, []byte("exit\r")) {
								_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{3}))
								_ = ch.Close()
								return
							}
						}
					}()
				default:
					_ = r.Reply(false, nil)
				}
			}
		}()
	}
}

type termEnv struct {
	store    port.Store
	svc      *terminalapp.Service
	srv      *httptest.Server
	owner    context.Context
	viewer   context.Context
	serverID string
	recDir   string
}

func setupTerminal(t *testing.T) *termEnv {
	t.Helper()
	store := memory.New()
	now := func() time.Time { return time.Now().UTC() }
	ctx := context.Background()
	org, proj, err := auth.EnsureBootstrap(ctx, store, "acme", "prod", now())
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Orgs.AddMember(ctx, organization.Membership{OrganizationID: org.ID, UserID: "u-owner", Role: organization.RoleOwner, CreatedAt: now()})
	sv := server.Server{ID: "srv_1", OrganizationID: org.ID, ProjectID: proj.ID, Name: "web-01", Hostname: "web-01", CreatedAt: now()}
	if err := store.Servers.Create(ctx, sv); err != nil {
		t.Fatal(err)
	}
	box, _ := secretbox.New(bytes.Repeat([]byte{7}, 32))
	recDir := t.TempDir()
	a := audit.NewService(store.Audit, zap.NewNop(), now)
	svc := terminalapp.NewService(store, box, sshclient.Dialer{}, recording.FS{Dir: recDir}, a, zap.NewNop(), now, terminalapp.Options{
		WebSocketBase: "http://placeholder", Record: true, MaxRecordingBytes: 1 << 20, DialTimeout: 5 * time.Second,
	})
	h := &handler.Handler{Log: zap.NewNop(), Store: store, Terminal: svc, TerminalOpts: handler.TerminalOptions{Record: true}}
	e := echo.New()
	e.GET("/api/v1/terminal/sessions/:id/ws", h.TerminalWS)
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	owner := auth.WithPrincipal(ctx, auth.Principal{User: user.User{ID: "u-owner", Email: "owner@example.com"}, Memberships: map[string]organization.Role{org.ID: organization.RoleOwner}})
	viewer := auth.WithPrincipal(ctx, auth.Principal{User: user.User{ID: "u-viewer"}, Memberships: map[string]organization.Role{org.ID: organization.RoleViewer}})
	return &termEnv{store: store, svc: svc, srv: srv, owner: owner, viewer: viewer, serverID: sv.ID, recDir: recDir}
}

func (e *termEnv) configure(t *testing.T, addr, password string) {
	t.Helper()
	host, p, _ := net.SplitHostPort(addr)
	pn, _ := strconv.Atoi(p)
	if _, err := e.svc.PutCredential(e.owner, e.serverID, contract.PutTerminalCredentialRequest{Host: host, Port: pn, Username: "root", AuthType: "password", Password: password}); err != nil {
		t.Fatal(err)
	}
}

func (e *termEnv) dial(t *testing.T, ctx context.Context) (*websocket.Conn, contract.TerminalTicket) {
	t.Helper()
	tk, err := e.svc.Open(e.owner, e.serverID, contract.OpenTerminalRequest{Cols: 120, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	u := strings.Replace(e.srv.URL, "http://", "ws://", 1) + "/api/v1/terminal/sessions/" + tk.SessionID + "/ws?ticket=" + tk.Ticket
	ws, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ws, tk
}

func readCtl(t *testing.T, ctx context.Context, ws *websocket.Conn) contract.TerminalControl {
	t.Helper()
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("read control: %v", err)
		}
		if typ == websocket.MessageText {
			var m contract.TerminalControl
			_ = json.Unmarshal(b, &m)
			return m
		}
	}
}

func TestTerminalEndToEnd(t *testing.T) {
	d := startSSHD(t)
	e := setupTerminal(t)
	e.configure(t, d.addr, "secret")

	// Secrets never come back.
	got, err := e.svc.GetCredential(e.owner, e.serverID)
	if err != nil || !got.Configured || got.Username != "root" {
		t.Fatalf("credential = %+v, %v", got, err)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "secret") {
		t.Fatal("secret leaked in credential DTO")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, tk := e.dial(t, ctx)
	defer func() { _ = ws.CloseNow() }()
	if m := readCtl(t, ctx, ws); m.Type != contract.TerminalMsgReady || m.Username != "root" || !m.Recorded {
		t.Fatalf("first control = %+v", m)
	}
	// Host key pinned on first use.
	if c, _ := e.svc.GetCredential(e.owner, e.serverID); c.HostKeyFingerprint != ssh.FingerprintSHA256(d.hostKey.PublicKey()) {
		t.Fatalf("host key not pinned: %q", c.HostKeyFingerprint)
	}

	_ = ws.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":100,"rows":30}`))
	_ = ws.Write(ctx, websocket.MessageBinary, []byte("echo héllo\r"))
	var out bytes.Buffer
	for !bytes.Contains(out.Bytes(), []byte("echo héllo")) {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("read output: %v (got %q)", err, out.String())
		}
		if typ == websocket.MessageBinary {
			out.Write(b)
		}
	}
	_ = ws.Write(ctx, websocket.MessageBinary, []byte("exit\r"))
	var exit contract.TerminalControl
	for exit.Type != contract.TerminalMsgExit {
		exit = readCtl(t, ctx, ws)
	}
	if exit.Code == nil || *exit.Code != 3 {
		t.Fatalf("exit = %+v", exit)
	}
	d.mu.Lock()
	sizes := strings.Join(d.sizes, ",")
	d.mu.Unlock()
	if sizes != "120x40,100x30" {
		t.Fatalf("pty sizes = %s", sizes)
	}

	// Session closed, recorded and listed.
	var sess contract.TerminalSession
	for i := 0; i < 50; i++ {
		list, err := e.svc.ListSessions(e.owner, mustOrg(t, e), "", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 1 && list[0].Status == "closed" {
			sess = list[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sess.ID != tk.SessionID || sess.ExitCode == nil || *sess.ExitCode != 3 || !sess.Recorded {
		t.Fatalf("session = %+v", sess)
	}
	rc, _, err := e.svc.Recording(e.owner, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	cast, _ := io.ReadAll(rc)
	_ = rc.Close()
	lines := strings.Split(strings.TrimSpace(string(cast)), "\n")
	if !strings.Contains(lines[0], `"version":2`) || !strings.Contains(string(cast), `"r","100x30"`) || !strings.Contains(string(cast), "héllo") {
		t.Fatalf("recording:\n%s", cast)
	}
	files, _ := filepath.Glob(filepath.Join(e.recDir, "*", "*", "*", "*", "*.cast"))
	if len(files) != 1 {
		t.Fatalf("recording files = %v", files)
	}
	if st, _ := os.Stat(files[0]); st.Mode().Perm()&0o007 != 0 {
		t.Fatalf("recording is world-accessible: %v", st.Mode())
	}

	// The ticket is single-use.
	u := strings.Replace(e.srv.URL, "http://", "ws://", 1) + "/api/v1/terminal/sessions/" + tk.SessionID + "/ws?ticket=" + tk.Ticket
	ws2, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws2.CloseNow() }()
	if m := readCtl(t, ctx, ws2); m.Type != contract.TerminalMsgError || !strings.Contains(m.Message, "already used") {
		t.Fatalf("reused ticket: %+v", m)
	}
}

func mustOrg(t *testing.T, e *termEnv) string {
	t.Helper()
	p, _ := auth.FromContext(e.owner)
	for id := range p.Memberships {
		return id
	}
	t.Fatal("no org")
	return ""
}

func TestTerminalErrors(t *testing.T) {
	d := startSSHD(t)
	e := setupTerminal(t)

	// No credential yet.
	if _, err := e.svc.Open(e.owner, e.serverID, contract.OpenTerminalRequest{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("open without credential: %v", err)
	}
	// Viewers cannot configure or open.
	if _, err := e.svc.PutCredential(e.viewer, e.serverID, contract.PutTerminalCredentialRequest{Host: "h", Username: "root", AuthType: "password", Password: "x"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("viewer put: %v", err)
	}
	e.configure(t, d.addr, "wrong")
	if _, err := e.svc.Open(e.viewer, e.serverID, contract.OpenTerminalRequest{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("viewer open: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _ := e.dial(t, ctx)
	if m := readCtl(t, ctx, ws); m.Type != contract.TerminalMsgError || !strings.Contains(m.Message, "authentication failed") {
		t.Fatalf("wrong password: %+v", m)
	}
	_ = ws.CloseNow()
}

func TestTerminalHostKeyMismatch(t *testing.T) {
	a := startSSHD(t)
	b := startSSHD(t)
	e := setupTerminal(t)
	e.configure(t, a.addr, "secret")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _ := e.dial(t, ctx)
	if m := readCtl(t, ctx, ws); m.Type != contract.TerminalMsgReady {
		t.Fatalf("connect: %+v", m)
	}
	_ = ws.CloseNow()
	pinned, _ := e.svc.GetCredential(e.owner, e.serverID)

	// Point the credential at b (another host key) while a's key stays pinned.
	host, p, _ := net.SplitHostPort(b.addr)
	pn, _ := strconv.Atoi(p)
	if _, err := e.svc.PutCredential(e.owner, e.serverID, contract.PutTerminalCredentialRequest{Host: host, Port: pn, Username: "root", AuthType: "password"}); err != nil {
		t.Fatal(err)
	}
	// A new address drops the pin; re-pin a's key to simulate a changed host key.
	c, _ := e.svc.GetCredential(e.owner, e.serverID)
	if c.HostKeyFingerprint != "" {
		t.Fatalf("pin should be dropped when the address changes, got %q", c.HostKeyFingerprint)
	}
	if err := e.store.Terminal.PinHostKey(context.Background(), e.serverID, pinned.HostKeyFingerprint); err != nil {
		t.Fatal(err)
	}
	ws, _ = e.dial(t, ctx)
	defer func() { _ = ws.CloseNow() }()
	if m := readCtl(t, ctx, ws); m.Type != contract.TerminalMsgError || !strings.Contains(m.Message, "host key") {
		t.Fatalf("mismatch: %+v", m)
	}
}

func TestTerminalConnectionTest(t *testing.T) {
	d := startSSHD(t)
	e := setupTerminal(t)
	host, p, _ := net.SplitHostPort(d.addr)
	pn, _ := strconv.Atoi(p) // a random, non-22 port
	req := contract.PutTerminalCredentialRequest{Host: host, Port: pn, Username: "root", AuthType: "password", Password: "secret"}

	res, err := e.svc.TestCredential(e.owner, e.serverID, req)
	if err != nil || !res.OK || res.Stage != "ok" || res.HostKeyFingerprint == "" || res.Address != d.addr {
		t.Fatalf("test ok: %+v %v", res, err)
	}
	// Nothing is saved by a test.
	if c, _ := e.svc.GetCredential(e.owner, e.serverID); c.Configured {
		t.Fatal("test must not save the credential")
	}
	bad := req
	bad.Password = "wrong"
	if res, _ := e.svc.TestCredential(e.owner, e.serverID, bad); res.OK || res.Stage != "auth" {
		t.Fatalf("wrong password: %+v", res)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closedPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	off := req
	off.Port = closedPort
	if res, _ := e.svc.TestCredential(e.owner, e.serverID, off); res.OK || res.Stage != "connect" || !strings.Contains(res.Message, "cannot reach") {
		t.Fatalf("unreachable: %+v", res)
	}
	typo := req
	typo.Host = host + ":" + p
	if res, _ := e.svc.TestCredential(e.owner, e.serverID, typo); res.OK || res.Stage != "validate" || !strings.Contains(res.Message, "Port field") {
		t.Fatalf("host with port: %+v", res)
	}
	// After saving, an empty password in the test uses the stored one.
	if _, err := e.svc.PutCredential(e.owner, e.serverID, req); err != nil {
		t.Fatal(err)
	}
	stored := req
	stored.Password = ""
	if res, _ := e.svc.TestCredential(e.owner, e.serverID, stored); !res.OK {
		t.Fatalf("stored secret: %+v", res)
	}
	if _, err := e.svc.TestCredential(e.viewer, e.serverID, req); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
}

func TestTerminalPrivateKeyLogin(t *testing.T) {
	d := startSSHD(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	pemBlock, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("pp"))
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := ssh.NewSignerFromKey(priv)
	d.userKey = signer.PublicKey()
	e := setupTerminal(t)
	host, p, _ := net.SplitHostPort(d.addr)
	pn, _ := strconv.Atoi(p)
	key := string(pem.EncodeToMemory(pemBlock))
	req := contract.PutTerminalCredentialRequest{Host: host, Port: pn, Username: "deploy", AuthType: "key", PrivateKey: key}
	if _, err := e.svc.PutCredential(e.owner, e.serverID, req); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("encrypted key without passphrase: %v", err)
	}
	req.Passphrase = "pp"
	if res, _ := e.svc.TestCredential(e.owner, e.serverID, req); !res.OK {
		t.Fatalf("key test: %+v", res)
	}
	if _, err := e.svc.PutCredential(e.owner, e.serverID, req); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _ := e.dial(t, ctx)
	defer func() { _ = ws.CloseNow() }()
	if m := readCtl(t, ctx, ws); m.Type != contract.TerminalMsgReady || m.Username != "deploy" || m.Address != d.addr {
		t.Fatalf("key login: %+v", m)
	}
	// Switching to password requires the new secret.
	sw := contract.PutTerminalCredentialRequest{Host: host, Port: pn, Username: "deploy", AuthType: "password"}
	if _, err := e.svc.PutCredential(e.owner, e.serverID, sw); err == nil || !strings.Contains(err.Error(), "authentication method changed") {
		t.Fatalf("switch auth type without secret: %v", err)
	}
}
