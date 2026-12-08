package security

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func TestParseAptUpgradable(t *testing.T) {
	out := `Listing...
openssl/jammy-updates,jammy-security 3.0.2-0ubuntu1.15 amd64 [upgradable from: 3.0.2-0ubuntu1.14]
curl/jammy-updates 7.81.0-1ubuntu1.16 amd64 [upgradable from: 7.81.0-1ubuntu1.15]
`
	ups := parseAptUpgradable(out)
	if len(ups) != 2 || !ups[0].Security || ups[1].Security || ups[0].Current != "3.0.2-0ubuntu1.14" {
		t.Fatalf("unexpected: %+v", ups)
	}
}

func TestParseRPMCheckUpdate(t *testing.T) {
	out := "\nkernel.x86_64    5.14.0-427.el9    baseos\nopenssl.x86_64   1:3.0.7-27.el9    appstream\nObsoleting Packages\n"
	ups := parseRPMCheckUpdate(out)
	if len(ups) != 2 || ups[0].Name != "kernel" || ups[1].Candidate != "1:3.0.7-27.el9" {
		t.Fatalf("unexpected: %+v", ups)
	}
}

func TestFailedLoginTracker(t *testing.T) {
	tr := newTracker()
	for _, l := range []string{
		"Failed password for invalid user admin from 203.0.113.9 port 4242 ssh2",
		"Invalid user admin from 203.0.113.9 port 4242",
		"Failed password for root from 198.51.100.7 port 22 ssh2",
		"Accepted publickey for deploy from 10.0.0.2 port 51234 ssh2",
		"Connection closed by authenticating user root 198.51.100.7 port 22 [preauth]",
	} {
		tr.add(l)
	}
	if tr.total != 4 {
		t.Fatalf("total = %d", tr.total)
	}
	top := tr.top(5)
	if top[0].Count != 2 || len(top) != 2 {
		t.Fatalf("top: %+v", top)
	}
}

func TestLineTime(t *testing.T) {
	now := time.Date(2026, 1, 3, 10, 0, 0, 0, time.Local)
	ts, ok := lineTime("Dec 31 23:59:01 host sshd[1]: Failed password", now)
	if !ok || ts.Year() != 2025 {
		t.Fatalf("syslog year rollover: %v %v", ts, ok)
	}
	ts, ok = lineTime("2026-01-03T09:00:00.123456+00:00 host sshd[1]: x", now)
	if !ok || ts.Hour() != 9 {
		t.Fatalf("rfc3339: %v %v", ts, ok)
	}
}

func TestSSHDConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "etc/ssh/sshd_config.d"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "etc/ssh/sshd_config"), []byte("Include /etc/ssh/sshd_config.d/*.conf\nPermitRootLogin yes\nPasswordAuthentication yes\nMatch User git\n  PasswordAuthentication no\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "etc/ssh/sshd_config.d/10-hardening.conf"), []byte("PasswordAuthentication no\n"), 0o644)
	t.Setenv("HOST_ROOT", dir)
	cfg := map[string]string{}
	sshdConfig("/etc/ssh/sshd_config", 0, cfg)
	if cfg["permitrootlogin"] != "yes" || cfg["passwordauthentication"] != "no" {
		t.Fatalf("first value must win (include first): %v", cfg)
	}
	var r contract.SecurityReport
	checks := sshChecks(&r)
	fails := 0
	for _, c := range checks {
		if c.Status == contract.CheckFail {
			fails++
		}
	}
	if fails != 1 || r.SSH.PermitRootLogin != "yes" {
		t.Fatalf("checks: %+v", checks)
	}
}

func TestParseTrivyAndScore(t *testing.T) {
	out := []byte(`{"Results":[{"Target":"debian","Vulnerabilities":[
{"VulnerabilityID":"CVE-1","PkgName":"openssl","InstalledVersion":"1","FixedVersion":"2","Severity":"CRITICAL","CVSS":{"nvd":{"V3Score":9.8}}},
{"VulnerabilityID":"CVE-2","PkgName":"zlib","InstalledVersion":"1","Severity":"HIGH"},
{"VulnerabilityID":"CVE-2","PkgName":"zlib","InstalledVersion":"1","Severity":"HIGH"},
{"VulnerabilityID":"CVE-3","PkgName":"bash","InstalledVersion":"1","Severity":"LOW"}]}]}`)
	scan, err := parseTrivy("nginx:1.25", out, 10)
	if err != nil {
		t.Fatal(err)
	}
	if scan.Critical != 1 || scan.High != 1 || scan.Low != 1 || scan.Top[0].ID != "CVE-1" {
		t.Fatalf("scan: %+v", scan)
	}
	r := contract.SecurityReport{
		Checks:          []contract.SecurityCheck{{Severity: contract.SeverityHigh, Status: contract.CheckFail}, {Severity: contract.SeverityMedium, Status: contract.CheckWarn}},
		Vulnerabilities: contract.VulnerabilityReport{Images: []contract.ImageVulnScan{scan}},
		Packages:        contract.SecurityPackages{Security: 3},
	}
	s := contract.Score(r)
	// 100 - 10 (high) - 2 (medium warn) - 5 (1 critical vuln) - 1 (1 high vuln) - 3 (security updates)
	if s.Score != 79 || s.High != 1 || s.Medium != 1 {
		t.Fatalf("score: %+v", s)
	}
}
