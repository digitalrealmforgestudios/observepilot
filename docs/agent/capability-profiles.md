# Agent capability profiles

The agent runs as the unprivileged `observepilot` user by default (AGENTS.md
§18.2). Collectors that need more access are enabled through explicit
systemd drop-ins in `/etc/systemd/system/observepilot-agent.service.d/`
(`deployments/systemd/profiles/`). The installer enables `docker`
automatically when a `docker` group exists; set `OBSERVEPILOT_PROFILES` to
choose explicitly.

| Profile | Grants | Enables | Security implication |
|---|---|---|---|
| *(none)* | — | host CPU / memory / disk / network, processes (own + world-readable), launchd / systemd state (system bus is readable by default), listening ports without foreign PIDs | minimal |
| `docker` | `SupplementaryGroups=docker` | Docker discovery, container metrics, container logs, Compose | Docker socket access is root-equivalent; the agent only uses read-only API calls and never exposes the socket over the network |
| `logs` | `systemd-journal`, `adm` groups, read-only `/var/log` | journald and file log collection | logs can contain sensitive data; redaction rules apply before export |
| `full-host` | `CAP_SYS_PTRACE`, `CAP_DAC_READ_SEARCH` | PID attribution for all sockets, open FD counts of all processes, root-owned log files | the agent can inspect all processes; `NoNewPrivileges` stays on and the filesystem stays read-only (`ProtectSystem=strict`) |
| `firewall` | `CAP_DAC_READ_SEARCH` | list UFW status and rules in the dashboard (Ports → Firewall) | the agent can read any file; it still cannot write |
| `firewall-admin` | runs as **root** with `CAP_NET_ADMIN`, write access to `/etc/ufw` | add / delete UFW rules, enable / disable UFW from the dashboard — only together with `actions.allow: [firewall]` in agent.yaml | **high**: platform admins can change the server firewall (audited); see [remote actions](remote-actions.md) |

Kubernetes: the node agent DaemonSet runs as UID 0 with all capabilities
dropped except `DAC_READ_SEARCH` and `SYS_PTRACE`, a read-only root filesystem
and only the host paths required for collection (`/proc`, `/sys`, `/etc`,
`/run`, `/var/log/pods`). The cluster collector runs as non-root with no
capabilities and read-only RBAC.

Missing permissions are never ignored silently: affected capabilities are
reported as `permission_denied` in `observe agent status <agent-id>` and in
`observe diagnose server <server>`.
