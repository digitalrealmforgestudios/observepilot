package security

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

var failedRes = []*regexp.Regexp{
	regexp.MustCompile(`Failed (?:password|publickey|keyboard-interactive/pam) for (?:invalid user )?(\S+) from (\S+)`),
	regexp.MustCompile(`Invalid user (\S*) from (\S+)`),
	regexp.MustCompile(`maximum authentication attempts exceeded for (?:invalid user )?(\S+) from (\S+)`),
	regexp.MustCompile(`Connection closed by (?:authenticating|invalid) user (\S+) (\S+) port`),
}

// failedLoginTracker counts failed SSH logins per source address.
type failedLoginTracker struct {
	total int
	by    map[string]*contract.FailedLoginSource
}

func newTracker() *failedLoginTracker {
	return &failedLoginTracker{by: map[string]*contract.FailedLoginSource{}}
}

// add parses one log line; "Invalid user" and "Failed password" for the same
// attempt are both counted, matching how brute-force tools are usually measured.
func (t *failedLoginTracker) add(line string) {
	for i, re := range failedRes {
		m := re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		user, ip := m[1], m[2]
		if i == 1 && strings.Contains(line, "Failed ") {
			return // counted by the first pattern
		}
		t.total++
		s := t.by[ip]
		if s == nil {
			s = &contract.FailedLoginSource{IP: ip}
			t.by[ip] = s
		}
		s.Count++
		if user != "" && len(s.Users) < 10 && !contains(s.Users, user) {
			s.Users = append(s.Users, user)
		}
		return
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func (t *failedLoginTracker) top(n int) []contract.FailedLoginSource {
	out := make([]contract.FailedLoginSource, 0, len(t.by))
	for _, s := range t.by {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

var syslogTsRe = regexp.MustCompile(`^([A-Z][a-z]{2}\s+\d{1,2}\s\d{2}:\d{2}:\d{2})`)

// lineTime parses RFC3339 or classic syslog timestamps (year assumed).
func lineTime(line string, now time.Time) (time.Time, bool) {
	if len(line) >= 19 && line[4] == '-' && line[10] == 'T' {
		if i := strings.IndexByte(line, ' '); i > 0 {
			if t, err := time.Parse(time.RFC3339Nano, line[:i]); err == nil {
				return t, true
			}
		}
	}
	if m := syslogTsRe.FindString(line); m != "" {
		t, err := time.ParseInLocation("Jan _2 15:04:05 2006", strings.Join(strings.Fields(m), " ")+" "+fmt.Sprint(now.Year()), time.Local)
		if err != nil {
			t, err = time.ParseInLocation("Jan 2 15:04:05 2006", strings.Join(strings.Fields(m), " ")+" "+fmt.Sprint(now.Year()), time.Local)
		}
		if err == nil {
			if t.After(now.Add(24 * time.Hour)) {
				t = t.AddDate(-1, 0, 0) // December lines read in January
			}
			return t, true
		}
	}
	return time.Time{}, false
}

// failedLogins counts failed SSH logins in the window from journald, or
// from /var/log/auth.log / /var/log/secure.
func failedLogins(ctx context.Context, window time.Duration) (*failedLoginTracker, string, error) {
	t := newTracker()
	since := fmt.Sprintf("-%ds", int(window.Seconds()))
	out, code, err := run(ctx, 60*time.Second, "journalctl", "--no-pager", "-q", "-o", "cat", "--since", since, "-t", "sshd", "-t", "sshd-session")
	if err == nil && code == 0 && len(out) > 0 {
		for _, l := range strings.Split(string(out), "\n") {
			t.add(l)
		}
		return t, "journald", nil
	}
	now := time.Now()
	for _, p := range []string{"/var/log/auth.log", "/var/log/secure"} {
		f, err := os.Open(hostPath(p))
		if err != nil {
			continue
		}
		func() {
			defer f.Close()
			if st, err := f.Stat(); err == nil && st.Size() > 32<<20 {
				_, _ = f.Seek(-32<<20, io.SeekEnd) // bounded read of the newest part
			}
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				line := sc.Text()
				if !strings.Contains(line, "sshd") {
					continue
				}
				if ts, ok := lineTime(line, now); ok && now.Sub(ts) > window {
					continue
				}
				t.add(line)
			}
		}()
		return t, p, nil
	}
	return t, "", fmt.Errorf("no readable SSH log (journald or /var/log/auth.log): add the agent user to the systemd-journal or adm group")
}

// --- exposed ports --------------------------------------------------------------------

var sensitivePorts = map[uint32]string{
	21: "ftp", 23: "telnet", 111: "rpcbind", 445: "smb", 1433: "mssql", 1521: "oracle", 2375: "docker-api", 2376: "docker-api-tls", 2379: "etcd",
	3306: "mysql", 3389: "rdp", 5432: "postgresql", 5601: "kibana", 5672: "amqp", 5900: "vnc", 5984: "couchdb", 6379: "redis", 8086: "influxdb",
	9042: "cassandra", 9200: "elasticsearch", 9300: "elasticsearch", 11211: "memcached", 15672: "rabbitmq-mgmt", 27017: "mongodb",
}

func exposedPorts(ctx context.Context) ([]contract.ExposedPort, error) {
	conns, err := gnet.ConnectionsWithContext(ctx, "inet")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []contract.ExposedPort
	for _, c := range conns {
		proto := "tcp"
		if c.Type == 2 { // SOCK_DGRAM
			proto = "udp"
		}
		if proto == "tcp" && c.Status != "LISTEN" {
			continue
		}
		if proto == "udp" && c.Raddr.Port != 0 {
			continue
		}
		ip := c.Laddr.IP
		if ip != "0.0.0.0" && ip != "::" && ip != "*" && ip != "" {
			continue
		}
		key := fmt.Sprintf("%s/%d", proto, c.Laddr.Port)
		if seen[key] {
			continue
		}
		seen[key] = true
		ep := contract.ExposedPort{Port: c.Laddr.Port, Protocol: proto, Address: ip}
		if svc, ok := sensitivePorts[c.Laddr.Port]; ok && proto == "tcp" {
			ep.Sensitive, ep.Service = true, svc
		}
		if c.Pid > 0 {
			if p, err := process.NewProcessWithContext(ctx, c.Pid); err == nil {
				ep.Process, _ = p.NameWithContext(ctx)
			}
		}
		out = append(out, ep)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out, nil
}
