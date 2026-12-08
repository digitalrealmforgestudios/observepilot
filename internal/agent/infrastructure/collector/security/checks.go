package security

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// hostPath maps an absolute host path into the mounted host root when the
// agent runs in a container (HOST_ROOT=/host).
func hostPath(p string) string {
	if root := os.Getenv("HOST_ROOT"); root != "" && root != "/" {
		return filepath.Join(root, p)
	}
	return p
}

func readFile(p string) ([]byte, error) { return os.ReadFile(hostPath(p)) }

func exists(p string) bool {
	_, err := os.Stat(hostPath(p))
	return err == nil
}

// run executes a command with a timeout and a C locale. A missing binary
// returns exec.ErrNotFound.
func run(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, int, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, -1, exec.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), "LANG=C", "LC_ALL=C")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
		err = nil
	}
	return out.Bytes(), code, err
}

// --- SSH --------------------------------------------------------------------------

// sshdConfig parses sshd_config (and Include files); the first value of a
// keyword wins, like sshd. Parsing stops at the first Match block.
func sshdConfig(path string, depth int, into map[string]string) {
	if depth > 3 {
		return
	}
	b, err := readFile(path)
	if err != nil {
		return
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(strings.ReplaceAll(line, "=", " "))
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		val := strings.ToLower(strings.Join(fields[1:], " "))
		switch key {
		case "match":
			return
		case "include":
			for _, pat := range fields[1:] {
				if !filepath.IsAbs(pat) {
					pat = filepath.Join("/etc/ssh", pat)
				}
				matches, _ := filepath.Glob(hostPath(pat))
				for _, m := range matches {
					rel := m
					if root := os.Getenv("HOST_ROOT"); root != "" && root != "/" {
						rel = strings.TrimPrefix(m, root)
					}
					sshdConfig(rel, depth+1, into)
				}
			}
			continue
		}
		if _, set := into[key]; !set {
			into[key] = val
		}
	}
}

func sshChecks(r *contract.SecurityReport) []contract.SecurityCheck {
	if !exists("/etc/ssh/sshd_config") && !exists("/usr/sbin/sshd") {
		return nil
	}
	cfg := map[string]string{}
	sshdConfig("/etc/ssh/sshd_config", 0, cfg)
	get := func(k, def string) string {
		if v, ok := cfg[k]; ok {
			return v
		}
		return def
	}
	r.SSH.Installed = true
	r.SSH.Port = get("port", "22")
	r.SSH.PermitRootLogin = get("permitrootlogin", "prohibit-password")
	r.SSH.PasswordAuthentication = get("passwordauthentication", "yes")
	var out []contract.SecurityCheck
	root := contract.SecurityCheck{ID: "ssh.permit_root_login", Title: "SSH root login disabled", Category: "ssh", Severity: contract.SeverityHigh, Status: contract.CheckPass,
		Detail: "PermitRootLogin " + r.SSH.PermitRootLogin, Remediation: "Set PermitRootLogin no in /etc/ssh/sshd_config and reload sshd."}
	switch r.SSH.PermitRootLogin {
	case "yes":
		root.Status = contract.CheckFail
	case "prohibit-password", "without-password", "forced-commands-only":
		root.Status, root.Severity = contract.CheckWarn, contract.SeverityLow
	}
	out = append(out, root)
	pw := contract.SecurityCheck{ID: "ssh.password_authentication", Title: "SSH password authentication disabled", Category: "ssh", Severity: contract.SeverityMedium,
		Status: contract.CheckPass, Detail: "PasswordAuthentication " + r.SSH.PasswordAuthentication, Remediation: "Use SSH keys and set PasswordAuthentication no."}
	if r.SSH.PasswordAuthentication != "no" {
		pw.Status = contract.CheckFail
	}
	out = append(out, pw)
	if get("permitemptypasswords", "no") == "yes" {
		out = append(out, contract.SecurityCheck{ID: "ssh.empty_passwords", Title: "SSH empty passwords forbidden", Category: "ssh", Severity: contract.SeverityCritical,
			Status: contract.CheckFail, Detail: "PermitEmptyPasswords yes", Remediation: "Set PermitEmptyPasswords no."})
	}
	if n, err := strconv.Atoi(get("maxauthtries", "6")); err == nil && n > 6 {
		out = append(out, contract.SecurityCheck{ID: "ssh.max_auth_tries", Title: "SSH MaxAuthTries ≤ 6", Category: "ssh", Severity: contract.SeverityLow, Status: contract.CheckFail,
			Detail: fmt.Sprintf("MaxAuthTries %d", n), Remediation: "Set MaxAuthTries 4 (or lower)."})
	}
	if get("x11forwarding", "no") == "yes" {
		out = append(out, contract.SecurityCheck{ID: "ssh.x11_forwarding", Title: "SSH X11 forwarding disabled", Category: "ssh", Severity: contract.SeverityLow, Status: contract.CheckWarn,
			Detail: "X11Forwarding yes", Remediation: "Set X11Forwarding no unless required."})
	}
	return out
}

// --- firewall ---------------------------------------------------------------------

func firewall(ctx context.Context) contract.HostFirewall {
	if b, err := readFile("/etc/ufw/ufw.conf"); err == nil {
		fw := contract.HostFirewall{Tool: "ufw", Known: true}
		fw.Active = regexp.MustCompile(`(?m)^\s*ENABLED\s*=\s*yes`).Match(b)
		if out, code, err := run(ctx, 10*time.Second, "ufw", "status"); err == nil && code == 0 {
			for _, l := range strings.Split(string(out), "\n") {
				if strings.Contains(l, "ALLOW") || strings.Contains(l, "DENY") || strings.Contains(l, "REJECT") || strings.Contains(l, "LIMIT") {
					fw.Rules++
				}
			}
		}
		if fw.Active {
			return fw
		}
	}
	for _, unit := range []string{"firewalld", "nftables"} {
		if out, _, err := run(ctx, 5*time.Second, "systemctl", "is-active", unit); err == nil && strings.TrimSpace(string(out)) == "active" {
			return contract.HostFirewall{Tool: unit, Active: true, Known: true}
		}
	}
	if out, code, err := run(ctx, 10*time.Second, "iptables", "-S"); err == nil && code == 0 {
		rules := 0
		policyDrop := false
		for _, l := range strings.Split(string(out), "\n") {
			switch {
			case strings.HasPrefix(l, "-A INPUT"), strings.HasPrefix(l, "-A FORWARD"):
				rules++
			case l == "-P INPUT DROP", l == "-P INPUT REJECT":
				policyDrop = true
			}
		}
		return contract.HostFirewall{Tool: "iptables", Active: rules > 0 || policyDrop, Rules: rules, Known: true}
	}
	if exists("/etc/ufw/ufw.conf") {
		return contract.HostFirewall{Tool: "ufw", Known: true}
	}
	return contract.HostFirewall{Known: false}
}

// --- packages ---------------------------------------------------------------------

var aptLineRe = regexp.MustCompile(`^(\S+)/(\S+)\s+(\S+)\s+\S+(?:\s+\[upgradable from:\s+(\S+)\])?`)

// parseAptUpgradable parses `apt list --upgradable`.
func parseAptUpgradable(out string) []contract.PackageUpdate {
	var ups []contract.PackageUpdate
	for _, l := range strings.Split(out, "\n") {
		m := aptLineRe.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		ups = append(ups, contract.PackageUpdate{Name: m[1], Candidate: m[3], Current: m[4], Security: strings.Contains(m[2], "-security")})
	}
	return ups
}

// parseRPMCheckUpdate parses `dnf/yum check-update` (name.arch version repo).
func parseRPMCheckUpdate(out string) []contract.PackageUpdate {
	var ups []contract.PackageUpdate
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) != 3 || !strings.Contains(f[0], ".") || strings.HasPrefix(l, " ") || strings.EqualFold(f[0], "obsoleting") {
			continue
		}
		name := f[0][:strings.LastIndex(f[0], ".")]
		ups = append(ups, contract.PackageUpdate{Name: name, Candidate: f[1], Security: strings.Contains(strings.ToLower(f[2]), "security")})
	}
	return ups
}

func packages(ctx context.Context) (contract.SecurityPackages, []contract.PackageUpdate, string) {
	var ups []contract.PackageUpdate
	p := contract.SecurityPackages{}
	switch {
	case exists("/usr/bin/apt") || exists("/usr/bin/apt-get"):
		p.Manager = "apt"
		out, _, err := run(ctx, 90*time.Second, "apt", "list", "--upgradable")
		if err != nil {
			return p, nil, "apt list: " + err.Error()
		}
		ups, p.Checked = parseAptUpgradable(string(out)), true
	case exists("/usr/bin/dnf") || exists("/usr/bin/yum"):
		tool := "dnf"
		if !exists("/usr/bin/dnf") {
			tool = "yum"
		}
		p.Manager = tool
		out, code, err := run(ctx, 2*time.Minute, tool, "-q", "-C", "check-update")
		if err != nil || (code != 0 && code != 100) {
			return p, nil, fmt.Sprintf("%s check-update failed (exit %d)", tool, code)
		}
		ups, p.Checked = parseRPMCheckUpdate(string(out)), true
		if sec, code, err := run(ctx, 2*time.Minute, tool, "-q", "-C", "updateinfo", "list", "--security"); err == nil && code == 0 {
			names := map[string]bool{}
			for _, l := range strings.Split(string(sec), "\n") {
				if f := strings.Fields(l); len(f) >= 3 {
					names[f[len(f)-1]] = true
				}
			}
			for i := range ups {
				for n := range names {
					if strings.HasPrefix(n, ups[i].Name+"-") {
						ups[i].Security = true
						break
					}
				}
			}
		}
	case exists("/sbin/apk"):
		p.Manager = "apk"
		out, _, err := run(ctx, time.Minute, "apk", "version", "-l", "<")
		if err != nil {
			return p, nil, "apk version: " + err.Error()
		}
		for _, l := range strings.Split(string(out), "\n") {
			if f := strings.Fields(l); len(f) >= 3 && f[1] == "<" {
				ups = append(ups, contract.PackageUpdate{Name: f[0], Candidate: f[2]})
			}
		}
		p.Checked = true
	case exists("/usr/bin/zypper"):
		p.Manager = "zypper"
		out, _, err := run(ctx, 2*time.Minute, "zypper", "-q", "--non-interactive", "--no-refresh", "list-updates")
		if err != nil {
			return p, nil, "zypper: " + err.Error()
		}
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Split(l, "|")
			if len(f) >= 6 && strings.TrimSpace(f[0]) == "v" {
				ups = append(ups, contract.PackageUpdate{Name: strings.TrimSpace(f[2]), Current: strings.TrimSpace(f[3]), Candidate: strings.TrimSpace(f[4])})
			}
		}
		p.Checked = true
	default:
		return p, nil, ""
	}
	p.Upgradable = len(ups)
	for _, u := range ups {
		if u.Security {
			p.Security++
		}
	}
	return p, ups, ""
}

// --- system / accounts --------------------------------------------------------------

func systemChecks(r *contract.SecurityReport) []contract.SecurityCheck {
	var out []contract.SecurityCheck
	r.RebootRequired = exists("/var/run/reboot-required") || exists("/run/reboot-required")
	reboot := contract.SecurityCheck{ID: "system.reboot_required", Title: "No pending reboot", Category: "system", Severity: contract.SeverityMedium, Status: contract.CheckPass,
		Remediation: "Reboot to activate the updated kernel / libraries."}
	if r.RebootRequired {
		reboot.Status, reboot.Detail = contract.CheckFail, "updated packages require a reboot"
		if b, err := readFile("/var/run/reboot-required.pkgs"); err == nil {
			reboot.Detail += ": " + strings.Join(strings.Fields(string(b)), ", ")
		}
	}
	out = append(out, reboot)

	if b, err := readFile("/proc/sys/kernel/randomize_va_space"); err == nil {
		v := strings.TrimSpace(string(b))
		c := contract.SecurityCheck{ID: "kernel.aslr", Title: "Full address space layout randomization", Category: "system", Severity: contract.SeverityMedium, Status: contract.CheckPass, Detail: "randomize_va_space=" + v,
			Remediation: "sysctl -w kernel.randomize_va_space=2 (and persist in /etc/sysctl.d)."}
		if v != "2" {
			c.Status = contract.CheckFail
		}
		out = append(out, c)
	}

	if st, err := os.Stat(hostPath("/etc/shadow")); err == nil {
		c := contract.SecurityCheck{ID: "fs.shadow_permissions", Title: "/etc/shadow not readable by others", Category: "accounts", Severity: contract.SeverityCritical, Status: contract.CheckPass,
			Detail: st.Mode().Perm().String(), Remediation: "chmod 640 /etc/shadow (owner root, group shadow)."}
		if st.Mode().Perm()&0o004 != 0 {
			c.Status = contract.CheckFail
		}
		out = append(out, c)
	}
	if st, err := os.Stat(hostPath("/etc/passwd")); err == nil && st.Mode().Perm()&0o002 != 0 {
		out = append(out, contract.SecurityCheck{ID: "fs.passwd_permissions", Title: "/etc/passwd not writable by others", Category: "accounts", Severity: contract.SeverityCritical,
			Status: contract.CheckFail, Detail: st.Mode().Perm().String(), Remediation: "chmod 644 /etc/passwd."})
	}
	for _, sock := range []string{"/var/run/docker.sock", "/run/docker.sock"} {
		if st, err := os.Stat(hostPath(sock)); err == nil {
			c := contract.SecurityCheck{ID: "docker.socket_permissions", Title: "Docker socket not world-writable", Category: "docker", Severity: contract.SeverityCritical, Status: contract.CheckPass,
				Detail: sock + " " + st.Mode().Perm().String(), Remediation: "chmod 660 " + sock + " (group docker); access to the socket is root access."}
			if st.Mode().Perm()&0o002 != 0 {
				c.Status = contract.CheckFail
			}
			out = append(out, c)
			break
		}
	}

	// Accounts with UID 0 other than root, sudo / wheel members.
	if b, err := readFile("/etc/passwd"); err == nil {
		var extra []string
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Split(l, ":")
			if len(f) >= 4 && f[2] == "0" {
				r.Users = append(r.Users, contract.PrivilegedUser{Name: f[0], UID: 0, Reason: "uid0"})
				if f[0] != "root" {
					extra = append(extra, f[0])
				}
			}
		}
		c := contract.SecurityCheck{ID: "accounts.uid0", Title: "Only root has UID 0", Category: "accounts", Severity: contract.SeverityCritical, Status: contract.CheckPass,
			Remediation: "Remove or re-number additional UID 0 accounts."}
		if len(extra) > 0 {
			c.Status, c.Detail = contract.CheckFail, "UID 0 accounts: "+strings.Join(extra, ", ")
		}
		out = append(out, c)
	}
	if b, err := readFile("/etc/group"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Split(l, ":")
			if len(f) == 4 && (f[0] == "sudo" || f[0] == "wheel" || f[0] == "admin") && f[3] != "" {
				for _, u := range strings.Split(f[3], ",") {
					r.Users = append(r.Users, contract.PrivilegedUser{Name: u, UID: -1, Reason: f[0]})
				}
			}
		}
	}

	// Automatic security updates.
	switch {
	case exists("/etc/apt/apt.conf.d"):
		auto := false
		if b, err := readFile("/etc/apt/apt.conf.d/20auto-upgrades"); err == nil {
			auto = regexp.MustCompile(`Unattended-Upgrade\s+"1"`).Match(b)
		}
		c := contract.SecurityCheck{ID: "packages.auto_updates", Title: "Automatic security updates enabled", Category: "packages", Severity: contract.SeverityLow, Status: contract.CheckPass,
			Remediation: "apt install unattended-upgrades && dpkg-reconfigure -plow unattended-upgrades"}
		if !auto {
			c.Status = contract.CheckWarn
		}
		out = append(out, c)
	case exists("/etc/dnf"):
		matches, _ := filepath.Glob(hostPath("/etc/systemd/system/timers.target.wants/dnf-automatic*.timer"))
		c := contract.SecurityCheck{ID: "packages.auto_updates", Title: "Automatic security updates enabled", Category: "packages", Severity: contract.SeverityLow, Status: contract.CheckPass,
			Remediation: "dnf install dnf-automatic && systemctl enable --now dnf-automatic-install.timer"}
		if len(matches) == 0 {
			c.Status = contract.CheckWarn
		}
		out = append(out, c)
	}
	return out
}
