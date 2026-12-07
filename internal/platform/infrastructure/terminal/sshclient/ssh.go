// Package sshclient implements port.SSHDialer with golang.org/x/crypto/ssh.
package sshclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Dialer opens interactive SSH shells.
type Dialer struct {
	// KeepAlive is the interval of SSH-level keepalives (0 = 30s). They keep
	// NAT / firewall state alive and detect dead peers.
	KeepAlive time.Duration
}

var _ port.SSHDialer = Dialer{}

// CheckPrivateKey implements port.SSHDialer.
func (Dialer) CheckPrivateKey(key, passphrase []byte) error {
	_, err := parseKey(key, passphrase)
	return err
}

func parseKey(key, passphrase []byte) (ssh.Signer, error) {
	s, err := ssh.ParsePrivateKey(key)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if len(passphrase) == 0 {
			return nil, errors.New("the private key is encrypted: a passphrase is required")
		}
		s, err = ssh.ParsePrivateKeyWithPassphrase(key, passphrase)
		if err != nil {
			return nil, errors.New("wrong passphrase for the private key")
		}
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unsupported or malformed private key (OpenSSH / PEM expected): %v", err)
	}
	return s, nil
}

// connect dials, verifies the host key and logs in.
func (d Dialer) connect(ctx context.Context, t port.SSHTarget) (*ssh.Client, string, error) {
	var methods []ssh.AuthMethod
	if len(t.PrivateKey) > 0 {
		signer, err := parseKey(t.PrivateKey, t.Passphrase)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %v", domain.ErrInvalid, err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if t.Password != "" {
		pw := t.Password
		methods = append(methods, ssh.Password(pw), ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = pw
			}
			return answers, nil
		}))
	}
	if t.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t.Timeout)
		defer cancel()
	}
	var presented string
	var mismatch error
	cfg := &ssh.ClientConfig{
		User: t.Username,
		Auth: methods,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			presented = ssh.FingerprintSHA256(key)
			if t.HostKey != "" && presented != t.HostKey {
				mismatch = fmt.Errorf("%w: SSH host key of %s changed (pinned %s, presented %s). If the server was reinstalled, reset the pinned host key in the SSH settings; otherwise this may be an attack", domain.ErrConflict, t.Address, t.HostKey, presented)
				return mismatch
			}
			return nil
		},
		ClientVersion: "SSH-2.0-ObservePilot",
	}
	if dl, ok := ctx.Deadline(); ok {
		cfg.Timeout = time.Until(dl)
	}

	// Plain TCP from the API host: public, private (LAN) and VPN addresses
	// all work as long as this host can route to them.
	nd := net.Dialer{KeepAlive: 30 * time.Second}
	conn, err := nd.DialContext(ctx, "tcp", t.Address)
	if err != nil {
		return nil, "", fmt.Errorf("%w: cannot reach %s from the Platform API host: %v", domain.ErrUnavailable, t.Address, err)
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true) // interactive traffic: never wait to coalesce keystrokes
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	cc, chans, reqs, err := ssh.NewClientConn(conn, t.Address, cfg)
	stop()
	if err != nil {
		_ = conn.Close()
		if mismatch != nil {
			return nil, presented, mismatch
		}
		// 51 = SSH_MSG_USERAUTH_FAILURE: some servers end the exchange with it
		// after the last rejected method instead of x/crypto's usual error.
		if msg := err.Error(); strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "unexpected message type 51") || strings.Contains(msg, "no supported methods remain") {
			return nil, presented, fmt.Errorf("%w: SSH authentication failed for %s@%s — check the username and password / private key", domain.ErrUnauthorized, t.Username, t.Address)
		}
		return nil, presented, fmt.Errorf("%w: SSH handshake with %s failed (is it an SSH port?): %v", domain.ErrUnavailable, t.Address, err)
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(cc, chans, reqs), presented, nil
}

// Check implements port.SSHDialer.
func (d Dialer) Check(ctx context.Context, t port.SSHTarget) (string, error) {
	client, fp, err := d.connect(ctx, t)
	if err != nil {
		return fp, err
	}
	_ = client.Close()
	return fp, nil
}

// Open implements port.SSHDialer.
func (d Dialer) Open(ctx context.Context, t port.SSHTarget) (port.Shell, string, error) {
	client, presented, err := d.connect(ctx, t)
	if err != nil {
		return nil, presented, err
	}

	sess, err := client.NewSession()
	if err != nil {
		_ = client.Close()
		return nil, presented, fmt.Errorf("%w: open SSH session: %v", domain.ErrUnavailable, err)
	}
	term := t.Term
	if term == "" {
		term = "xterm-256color"
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 115200, ssh.TTY_OP_OSPEED: 115200}
	if err := sess.RequestPty(term, t.Rows, t.Cols, modes); err != nil {
		_ = client.Close()
		return nil, presented, fmt.Errorf("%w: the server refused a PTY: %v", domain.ErrUnavailable, err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = client.Close()
		return nil, presented, err
	}
	// With a PTY the server merges stderr into the terminal; both streams
	// still go to one pipe so nothing is lost or blocks.
	pr, pw := io.Pipe()
	sess.Stdout, sess.Stderr = pw, pw
	if err := sess.Shell(); err != nil {
		_ = client.Close()
		return nil, presented, fmt.Errorf("%w: start login shell: %v", domain.ErrUnavailable, err)
	}
	sh := &shell{client: client, sess: sess, stdin: stdin, pr: pr, pw: pw, done: make(chan struct{})}
	go sh.keepAlive(d.KeepAlive)
	return sh, presented, nil
}

type shell struct {
	client *ssh.Client
	sess   *ssh.Session
	stdin  io.WriteCloser
	pr     *io.PipeReader
	pw     *io.PipeWriter
	once   sync.Once
	done   chan struct{}
}

func (s *shell) Read(p []byte) (int, error)  { return s.pr.Read(p) }
func (s *shell) Write(p []byte) (int, error) { return s.stdin.Write(p) }

func (s *shell) Resize(cols, rows int) error { return s.sess.WindowChange(rows, cols) }

func (s *shell) Wait() (int, error) {
	err := s.sess.Wait()
	_ = s.pw.Close() // output fully drained: readers get EOF
	var exit *ssh.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exit):
		return exit.ExitStatus(), nil
	default:
		var missing *ssh.ExitMissingError
		if errors.As(err, &missing) {
			return -1, nil
		}
		return -1, err
	}
}

func (s *shell) Close() error {
	s.once.Do(func() {
		close(s.done)
		_ = s.sess.Close()
		_ = s.client.Close()
		_ = s.pw.CloseWithError(io.EOF)
	})
	return nil
}

func (s *shell) keepAlive(every time.Duration) {
	if every <= 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
			res := make(chan error, 1)
			go func() {
				_, _, err := s.client.SendRequest("keepalive@openssh.com", true, nil)
				res <- err
			}()
			select {
			case <-s.done:
				return
			case err := <-res:
				if err != nil {
					_ = s.Close()
					return
				}
			case <-time.After(3 * every):
				_ = s.Close() // peer unresponsive
				return
			}
		}
	}
}
