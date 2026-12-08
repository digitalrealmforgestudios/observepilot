package contract

import "time"

// Security check status values.
const (
	CheckPass    = "pass"
	CheckFail    = "fail"
	CheckWarn    = "warn"
	CheckUnknown = "unknown" // could not be evaluated (permissions, missing tool)
)

// Severities of security findings (ordered); SeverityCritical and
// SeverityInfo are shared with alerts (api.go).
const (
	SeverityHigh   = "high"
	SeverityMedium = "medium"
	SeverityLow    = "low"
)

// SecurityReport is the security posture of one server, collected by the
// agent (POST /api/v1/agent/security). The platform computes the score.
type SecurityReport struct {
	CollectedAt     time.Time           `json:"collected_at"`
	Hostname        string              `json:"hostname"`
	OS              string              `json:"os"`
	Platform        string              `json:"platform,omitempty"`
	Kernel          string              `json:"kernel,omitempty"`
	Checks          []SecurityCheck     `json:"checks"`
	Packages        SecurityPackages    `json:"packages"`
	RebootRequired  bool                `json:"reboot_required"`
	SSH             SSHSecurity         `json:"ssh"`
	Firewall        HostFirewall        `json:"firewall"`
	ExposedPorts    []ExposedPort       `json:"exposed_ports,omitempty"`
	Vulnerabilities VulnerabilityReport `json:"vulnerabilities"`
	Errors          []string            `json:"errors,omitempty"`
	Summary         *SecurityScore      `json:"summary,omitempty"` // set by the platform
	Capabilities    map[string]bool     `json:"capabilities,omitempty"`
	Extra           map[string]string   `json:"extra,omitempty"`
	Users           []PrivilegedUser    `json:"privileged_users,omitempty"`
	FailedSources   []FailedLoginSource `json:"failed_login_sources,omitempty"`
	Updates         []PackageUpdate     `json:"updates,omitempty"`
	ScannerVersions map[string]string   `json:"scanner_versions,omitempty"`
}

// SecurityCheck is one hardening / configuration check.
type SecurityCheck struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Category    string `json:"category"` // ssh, firewall, packages, system, network, docker, accounts
	Severity    string `json:"severity"`
	Status      string `json:"status"`
	Detail      string `json:"detail,omitempty"`
	Remediation string `json:"remediation,omitempty"`
}

// SecurityPackages summarizes pending package updates.
type SecurityPackages struct {
	Manager    string `json:"manager,omitempty"` // apt, dnf, yum, zypper, apk
	Upgradable int    `json:"upgradable"`
	Security   int    `json:"security"` // security updates (when the manager tells)
	Checked    bool   `json:"checked"`
}

// PackageUpdate is one upgradable package.
type PackageUpdate struct {
	Name      string `json:"name"`
	Current   string `json:"current,omitempty"`
	Candidate string `json:"candidate,omitempty"`
	Security  bool   `json:"security,omitempty"`
}

// SSHSecurity is the SSH daemon posture.
type SSHSecurity struct {
	Installed              bool   `json:"installed"`
	Port                   string `json:"port,omitempty"`
	PermitRootLogin        string `json:"permit_root_login,omitempty"`
	PasswordAuthentication string `json:"password_authentication,omitempty"`
	FailedLogins           int    `json:"failed_logins"` // in the window
	WindowHours            int    `json:"window_hours"`
	LogSource              string `json:"log_source,omitempty"` // journald, /var/log/auth.log, …
}

// FailedLoginSource is a source address of failed SSH logins.
type FailedLoginSource struct {
	IP    string   `json:"ip"`
	Count int      `json:"count"`
	Users []string `json:"users,omitempty"`
}

// HostFirewall describes the host firewall.
type HostFirewall struct {
	Tool   string `json:"tool,omitempty"` // ufw, firewalld, nftables, iptables
	Active bool   `json:"active"`
	Rules  int    `json:"rules"`
	Known  bool   `json:"known"` // false when the state could not be read
}

// ExposedPort is a socket listening on all interfaces.
type ExposedPort struct {
	Port      uint32 `json:"port"`
	Protocol  string `json:"protocol"`
	Address   string `json:"address"`
	Process   string `json:"process,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"` // database / admin service
	Service   string `json:"service,omitempty"`
}

// PrivilegedUser is an account with UID 0 or sudo rights.
type PrivilegedUser struct {
	Name   string `json:"name"`
	UID    int    `json:"uid"`
	Reason string `json:"reason"` // uid0, sudo, wheel
}

// VulnerabilityReport summarizes image / package vulnerability scans.
type VulnerabilityReport struct {
	Scanner   string          `json:"scanner,omitempty"` // trivy
	ScannedAt time.Time       `json:"scanned_at,omitempty"`
	Enabled   bool            `json:"enabled"`
	Images    []ImageVulnScan `json:"images,omitempty"`
}

// ImageVulnScan is the scan result of one container image.
type ImageVulnScan struct {
	Image     string          `json:"image"`
	ImageID   string          `json:"image_id,omitempty"`
	Critical  int             `json:"critical"`
	High      int             `json:"high"`
	Medium    int             `json:"medium"`
	Low       int             `json:"low"`
	Unknown   int             `json:"unknown"`
	Top       []Vulnerability `json:"top,omitempty"` // most severe first (capped)
	Error     string          `json:"error,omitempty"`
	ScannedAt time.Time       `json:"scanned_at"`
}

// Vulnerability is one CVE / advisory.
type Vulnerability struct {
	ID        string  `json:"id"`
	Package   string  `json:"package"`
	Installed string  `json:"installed,omitempty"`
	Fixed     string  `json:"fixed,omitempty"`
	Severity  string  `json:"severity"`
	Title     string  `json:"title,omitempty"`
	CVSS      float64 `json:"cvss,omitempty"`
	URL       string  `json:"url,omitempty"`
}

// SecurityScore is computed by the platform from a report.
type SecurityScore struct {
	Score    int `json:"score"` // 0-100, higher is better
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
}

// SecurityServer is one row of the security overview.
type SecurityServer struct {
	ServerID       string    `json:"server_id"`
	Hostname       string    `json:"hostname"`
	OS             string    `json:"os,omitempty"`
	Score          int       `json:"score"`
	Critical       int       `json:"critical"`
	High           int       `json:"high"`
	Medium         int       `json:"medium"`
	Low            int       `json:"low"`
	Updates        int       `json:"updates"`
	SecurityUpdate int       `json:"security_updates"`
	RebootRequired bool      `json:"reboot_required"`
	FailedLogins   int       `json:"failed_logins"`
	FirewallActive bool      `json:"firewall_active"`
	VulnCritical   int       `json:"vuln_critical"`
	VulnHigh       int       `json:"vuln_high"`
	CollectedAt    time.Time `json:"collected_at"`
}

// SecuritySummary aggregates the posture of a scope.
type SecuritySummary struct {
	Servers          int                 `json:"servers"`
	Reporting        int                 `json:"reporting"`
	AverageScore     float64             `json:"average_score"`
	Critical         int                 `json:"critical"`
	High             int                 `json:"high"`
	Medium           int                 `json:"medium"`
	Low              int                 `json:"low"`
	SecurityUpdates  int                 `json:"security_updates"`
	Updates          int                 `json:"updates"`
	RebootRequired   int                 `json:"reboot_required"`
	FailedLogins     int                 `json:"failed_logins"`
	NoFirewall       int                 `json:"no_firewall"`
	SensitivePorts   int                 `json:"sensitive_ports"`
	VulnCritical     int                 `json:"vuln_critical"`
	VulnHigh         int                 `json:"vuln_high"`
	VulnerableImages int                 `json:"vulnerable_images"`
	TopAttackers     []FailedLoginSource `json:"top_attackers,omitempty"`
}

// SecurityFinding is a failed check on a server (flattened view).
type SecurityFinding struct {
	ServerID string `json:"server_id"`
	Hostname string `json:"hostname"`
	SecurityCheck
}

// ServerVulnerability is a vulnerability found on a server's image.
type ServerVulnerability struct {
	ServerID string `json:"server_id"`
	Hostname string `json:"hostname"`
	Image    string `json:"image"`
	Vulnerability
}

// Score computes the posture score (0-100, higher is better) and counts the
// findings of a report by severity. Failed checks, image vulnerabilities,
// pending security updates and a pending reboot lower the score.
func Score(r SecurityReport) SecurityScore {
	s := SecurityScore{Score: 100}
	penalty := map[string]int{SeverityCritical: 25, SeverityHigh: 10, SeverityMedium: 4, SeverityLow: 1}
	deduct := 0
	for _, c := range r.Checks {
		if c.Status != CheckFail && c.Status != CheckWarn {
			continue
		}
		p := penalty[c.Severity]
		if c.Status == CheckWarn {
			p /= 2
		}
		deduct += p
		switch c.Severity {
		case SeverityCritical:
			s.Critical++
		case SeverityHigh:
			s.High++
		case SeverityMedium:
			s.Medium++
		case SeverityLow:
			s.Low++
		}
	}
	vc, vh := 0, 0
	for _, img := range r.Vulnerabilities.Images {
		vc += img.Critical
		vh += img.High
	}
	deduct += min(30, vc*5) + min(15, vh)
	if r.Packages.Security > 0 {
		deduct += min(15, r.Packages.Security)
	}
	s.Score = max(0, 100-deduct)
	return s
}
