// Package security collects the security posture of a Linux host: SSH
// hardening, firewall, pending (security) package updates, pending reboot,
// failed SSH logins, sockets exposed on all interfaces, privileged accounts,
// sensitive file permissions and — when Trivy is installed — vulnerabilities
// of the images of running containers.
//
// The full report is published to the platform (inventory-like metadata);
// counters are emitted as metrics for trends and alerting. Checks that cannot
// be evaluated (missing tool, missing permission) are reported as "unknown"
// or as errors — never silently as passed (AGENTS.md §23.14).
package security

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/host"
	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Options configure the collector.
type Options struct {
	FailedLoginWindow time.Duration // window of the failed SSH login count (default 24h)
	BruteForceLimit   int           // failed logins in the window considered an attack (default 100)
	Trivy             bool          // scan images with Trivy when installed
	TrivyPath         string
	DockerSocket      string
	MaxImagesPerRun   int
	ScanInterval      time.Duration // rescan an image at most this often (default 24h)
	ScanTimeout       time.Duration
}

// Publisher sends the report to the platform.
type Publisher func(ctx context.Context, r contract.SecurityReport) error

// Collector is a MetricCollector that also publishes the full report.
type Collector struct {
	log     *zap.Logger
	sink    telemetry.Sink
	publish Publisher
	opts    Options
	scanner *imageScanner
}

// New creates the collector.
func New(log *zap.Logger, sink telemetry.Sink, publish Publisher, o Options) *Collector {
	if o.FailedLoginWindow <= 0 {
		o.FailedLoginWindow = 24 * time.Hour
	}
	if o.BruteForceLimit <= 0 {
		o.BruteForceLimit = 100
	}
	if o.MaxImagesPerRun <= 0 {
		o.MaxImagesPerRun = 10
	}
	if o.ScanInterval <= 0 {
		o.ScanInterval = 24 * time.Hour
	}
	if o.ScanTimeout <= 0 {
		o.ScanTimeout = 5 * time.Minute
	}
	c := &Collector{log: log, sink: sink, publish: publish, opts: o}
	if o.Trivy {
		c.scanner = &imageScanner{trivyPath: o.TrivyPath, dockerSocket: o.DockerSocket, maxImages: o.MaxImagesPerRun, interval: o.ScanInterval,
			timeout: o.ScanTimeout, cache: map[string]contract.ImageVulnScan{}}
	}
	return c
}

// Supported reports whether the platform is supported (Linux).
func Supported() bool { return runtime.GOOS == "linux" }

// Name implements MetricCollector.
func (c *Collector) Name() string { return "security" }

// Collect implements MetricCollector.
func (c *Collector) Collect(ctx context.Context) error {
	r := c.Report(ctx)
	c.emit(r)
	if c.publish != nil {
		if err := c.publish(ctx, r); err != nil {
			return fmt.Errorf("publish security report: %w", err)
		}
	}
	return nil
}

// Report builds the security report.
func (c *Collector) Report(ctx context.Context) contract.SecurityReport {
	r := contract.SecurityReport{CollectedAt: time.Now().UTC(), OS: runtime.GOOS, Capabilities: map[string]bool{}}
	if info, err := host.InfoWithContext(ctx); err == nil {
		r.Hostname, r.Platform, r.Kernel = info.Hostname, strings.TrimSpace(info.Platform+" "+info.PlatformVersion), info.KernelVersion
	} else {
		r.Hostname, _ = os.Hostname()
	}
	if !Supported() {
		r.Errors = append(r.Errors, "security posture checks are implemented for Linux only")
		return r
	}
	addErr := func(e string) {
		if e != "" {
			r.Errors = append(r.Errors, e)
		}
	}

	// SSH configuration + failed logins.
	r.Checks = append(r.Checks, sshChecks(&r)...)
	if tr, src, err := failedLogins(ctx, c.opts.FailedLoginWindow); err == nil {
		r.Capabilities["ssh_logs"] = true
		r.SSH.FailedLogins, r.SSH.LogSource = tr.total, src
		r.SSH.WindowHours = int(c.opts.FailedLoginWindow.Hours())
		r.FailedSources = tr.top(20)
		chk := contract.SecurityCheck{ID: "ssh.bruteforce", Title: "No SSH brute-force activity", Category: "ssh", Severity: contract.SeverityHigh, Status: contract.CheckPass,
			Detail:      fmt.Sprintf("%d failed logins in %s", tr.total, c.opts.FailedLoginWindow),
			Remediation: "Disable password logins, restrict SSH by firewall / VPN and install fail2ban or sshguard."}
		if tr.total >= c.opts.BruteForceLimit {
			chk.Status = contract.CheckFail
			if len(r.FailedSources) > 0 {
				chk.Detail += fmt.Sprintf(", top source %s (%d)", r.FailedSources[0].IP, r.FailedSources[0].Count)
			}
		}
		r.Checks = append(r.Checks, chk)
	} else if r.SSH.Installed {
		addErr(err.Error())
		r.Checks = append(r.Checks, contract.SecurityCheck{ID: "ssh.bruteforce", Title: "No SSH brute-force activity", Category: "ssh", Severity: contract.SeverityHigh,
			Status: contract.CheckUnknown, Detail: err.Error()})
	}

	// Firewall.
	r.Firewall = firewall(ctx)
	fw := contract.SecurityCheck{ID: "firewall.active", Title: "Host firewall active", Category: "firewall", Severity: contract.SeverityHigh, Status: contract.CheckPass,
		Detail: strings.TrimSpace(fmt.Sprintf("%s, %d rules", r.Firewall.Tool, r.Firewall.Rules)), Remediation: "Enable a host firewall (ufw enable / firewalld) allowing only required ports."}
	switch {
	case !r.Firewall.Known:
		fw.Status, fw.Detail = contract.CheckUnknown, "firewall state not readable (run the security collector with CAP_NET_ADMIN or as root to read iptables / nftables)"
	case !r.Firewall.Active:
		fw.Status = contract.CheckFail
	}
	r.Checks = append(r.Checks, fw)

	// Packages.
	pk, ups, perr := packages(ctx)
	addErr(perr)
	r.Packages = pk
	if len(ups) > 200 {
		// keep security updates first, cap the list
		sec := make([]contract.PackageUpdate, 0, len(ups))
		other := make([]contract.PackageUpdate, 0, len(ups))
		for _, u := range ups {
			if u.Security {
				sec = append(sec, u)
			} else {
				other = append(other, u)
			}
		}
		ups = append(sec, other...)[:200]
	}
	r.Updates = ups
	if pk.Checked {
		r.Capabilities["packages"] = true
		chk := contract.SecurityCheck{ID: "packages.security_updates", Title: "No pending security updates", Category: "packages", Severity: contract.SeverityHigh, Status: contract.CheckPass,
			Detail: fmt.Sprintf("%d updates, %d security (%s)", pk.Upgradable, pk.Security, pk.Manager), Remediation: "Apply updates (apt upgrade / dnf upgrade --security)."}
		switch {
		case pk.Security > 0:
			chk.Status = contract.CheckFail
		case pk.Upgradable > 30:
			chk.Status, chk.Severity = contract.CheckWarn, contract.SeverityMedium
		}
		r.Checks = append(r.Checks, chk)
	}

	r.Checks = append(r.Checks, systemChecks(&r)...)

	// Sockets on all interfaces.
	if ports, err := exposedPorts(ctx); err == nil {
		r.ExposedPorts = ports
		var sens []string
		for _, p := range ports {
			if p.Sensitive {
				sens = append(sens, fmt.Sprintf("%s:%d", p.Service, p.Port))
			}
		}
		chk := contract.SecurityCheck{ID: "network.sensitive_ports", Title: "Databases and admin services not listening on all interfaces", Category: "network", Severity: contract.SeverityHigh,
			Status: contract.CheckPass, Remediation: "Bind the services to 127.0.0.1 / a private interface or restrict them with the firewall."}
		if len(sens) > 0 {
			chk.Status = contract.CheckFail
			chk.Detail = strings.Join(sens, ", ")
			if r.Firewall.Active {
				chk.Status = contract.CheckWarn // probably filtered by the firewall
				chk.Detail += " (firewall active: verify the rules)"
			}
		}
		r.Checks = append(r.Checks, chk)
	} else {
		addErr("listening sockets: " + err.Error())
	}

	// Image vulnerabilities.
	if c.scanner != nil {
		v, errs := c.scanner.scan(ctx)
		r.Vulnerabilities = v
		for _, e := range errs {
			addErr(e)
		}
		r.Capabilities["vulnerability_scan"] = v.Enabled
	}
	s := contract.Score(r)
	r.Summary = &s
	return r
}

func (c *Collector) emit(r contract.SecurityReport) {
	b := telemetry.NewBuilder(map[string]string{"observepilot.resource.type": "host"}, time.Now())
	if r.Summary != nil {
		b.Gauge("security.score", "1", float64(r.Summary.Score), nil)
		for sev, n := range map[string]int{contract.SeverityCritical: r.Summary.Critical, contract.SeverityHigh: r.Summary.High, contract.SeverityMedium: r.Summary.Medium, contract.SeverityLow: r.Summary.Low} {
			b.Gauge("security.checks.failed", "{check}", float64(n), telemetry.Attrs("severity", sev))
		}
	}
	if r.Capabilities["ssh_logs"] {
		b.Gauge("security.ssh.failed_logins", "{attempt}", float64(r.SSH.FailedLogins), telemetry.Attrs("window", fmt.Sprintf("%dh", r.SSH.WindowHours)))
	}
	if r.Packages.Checked {
		b.Gauge("security.packages.upgradable", "{package}", float64(r.Packages.Upgradable), telemetry.Attrs("type", "all"))
		b.Gauge("security.packages.upgradable", "{package}", float64(r.Packages.Security), telemetry.Attrs("type", "security"))
	}
	reboot := 0.0
	if r.RebootRequired {
		reboot = 1
	}
	b.Gauge("security.reboot_required", "1", reboot, nil)
	if r.Firewall.Known {
		fw := 0.0
		if r.Firewall.Active {
			fw = 1
		}
		b.Gauge("security.firewall.active", "1", fw, nil)
	}
	sens, all := 0, len(r.ExposedPorts)
	for _, p := range r.ExposedPorts {
		if p.Sensitive {
			sens++
		}
	}
	b.Gauge("security.ports.exposed", "{port}", float64(all), telemetry.Attrs("sensitive", "false"))
	b.Gauge("security.ports.exposed", "{port}", float64(sens), telemetry.Attrs("sensitive", "true"))
	if r.Vulnerabilities.Enabled {
		counts := map[string]int{}
		for _, img := range r.Vulnerabilities.Images {
			counts[contract.SeverityCritical] += img.Critical
			counts[contract.SeverityHigh] += img.High
			counts[contract.SeverityMedium] += img.Medium
			counts[contract.SeverityLow] += img.Low
		}
		for sev, n := range counts {
			b.Gauge("security.vulnerabilities", "{vulnerability}", float64(n), telemetry.Attrs("severity", sev))
		}
	}
	c.sink.EmitMetrics(context.Background(), b.Metrics()...)
}
