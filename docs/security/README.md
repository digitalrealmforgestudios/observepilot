# Security posture

**Operate → Security** shows the security posture of every Linux server and
a **Security** tab on each server page. The agent's `security` collector runs
every hour, sends a full report to the platform (`POST /api/v1/agent/security`)
and emits `security_*` metrics for trends and alerts.

| Area | What is checked | Source |
|---|---|---|
| SSH hardening | `PermitRootLogin`, `PasswordAuthentication`, `PermitEmptyPasswords`, `MaxAuthTries`, `X11Forwarding` (first value wins, `Include` files, stops at `Match`) | `/etc/ssh/sshd_config` |
| SSH brute force | failed logins in the last 24 h, top source IPs and tried users | journald (`sshd`, `sshd-session`) or `/var/log/auth.log` / `/var/log/secure` |
| Firewall | ufw, firewalld, nftables or iptables active, rule count | `/etc/ufw/ufw.conf`, `systemctl`, `iptables -S` |
| Package updates | upgradable packages, **security updates** (apt `-security` pockets, `dnf updateinfo --security`), automatic updates enabled | apt, dnf / yum, apk, zypper (local cache, no network) |
| Reboot | pending reboot after kernel / library updates | `/var/run/reboot-required` |
| Exposed services | sockets listening on `0.0.0.0` / `::`; databases and admin services flagged (MySQL, PostgreSQL, Redis, MongoDB, Elasticsearch, Docker API, RDP, VNC, …) | socket table |
| Accounts & files | extra UID 0 accounts, sudo / wheel members, `/etc/shadow` readable by others, `/etc/passwd` writable, world-writable Docker socket, ASLR | `/etc/passwd`, `/etc/group`, file modes, `/proc/sys` |
| Container image CVEs | vulnerabilities of the images of **running** containers (critical / high / medium / low, fixed version, CVSS, link) | [Trivy](https://trivy.dev) if installed |
| TLS certificates | days until expiry | agent TLS probes (`integrations.probes.tls`) |

Each check has a severity and a remediation. Checks that cannot be evaluated
(missing tool or permission) are reported as *unknown* with the reason —
never silently as passed.

## Score

`100 − penalties`, where failed checks cost 25 (critical), 10 (high), 4
(medium), 1 (low) — half for warnings —, image vulnerabilities 5 per critical
(max 30) and 1 per high (max 15), and pending security updates 1 each (max
15). The platform recomputes the score; values sent by agents are ignored.

## Configuration (agent)

```yaml
collectors:
  security:
    enabled: auto              # Linux only
    interval: 1h
    failed_login_window: 24h
    brute_force_limit: 100     # failed logins in the window that fail the check
    trivy: auto                # scan running images when trivy is in PATH
    trivy_path: ""
    max_images_per_run: 10     # the rest is scanned in the next runs
    scan_interval: 24h         # rescan an image at most once a day (cached by image ID)
```

### Permissions

The agent runs as the unprivileged `observepilot` user. For complete results:

- **SSH logs**: add the user to `systemd-journal` (journald) or `adm`
  (`/var/log/auth.log`): `usermod -aG systemd-journal,adm observepilot`.
- **Firewall rules** (iptables / nftables) need `CAP_NET_ADMIN`; without it
  the firewall state is read from ufw / firewalld / systemd when possible.
- **Trivy** needs access to the Docker socket (group `docker`, which is
  root-equivalent — see `docs/agent/capability-profiles.md`) and downloads
  its vulnerability database on first use (network access to
  `ghcr.io/aquasecurity`), or use an offline DB (`TRIVY_OFFLINE_SCAN`).

Install Trivy: `apt install trivy` (Aqua repository), `brew install trivy`, or
the [release binaries](https://github.com/aquasecurity/trivy/releases).

## Metrics

| Metric | Labels |
|---|---|
| `security_score` | host labels |
| `security_checks_failed` | `severity` |
| `security_ssh_failed_logins` | `window` |
| `security_packages_upgradable` | `type` = `all` / `security` |
| `security_reboot_required` | |
| `security_firewall_active` | |
| `security_ports_exposed` | `sensitive` |
| `security_vulnerabilities` | `severity` |

Default alert rules created for new projects: `SSHBruteForce` (> 500 failed
logins / 24 h), `CriticalVulnerabilities` (> 0 critical image CVEs),
`SecurityUpdatesPending` (security updates pending for 24 h).

## API

`GET /api/v1/security/summary`, `/security/servers`, `/security/servers/{serverId}`,
`/security/findings?severity=high`, `/security/vulnerabilities?severity=critical`.
