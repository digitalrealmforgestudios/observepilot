# Agent capability profiles

The agent runs as the unprivileged `observepilot` user by default (AGENTS.md
§18.2). Collectors that need more access are enabled through explicit
systemd drop-ins in `/etc/systemd/system/observepilot-agent.service.d/`
(`deployments/systemd/profiles/`). The installer enables `docker`
automatically when a `docker` group exists and `kubernetes` when the host is a
Kubernetes node with an admin kubeconfig (k3s, RKE2, MicroK8s, kubeadm); set
`OBSERVEPILOT_PROFILES` to choose explicitly.

| Profile | Grants | Enables | Security implication |
|---|---|---|---|
| *(none)* | — | host CPU / memory / disk / network, processes (own + world-readable), launchd / systemd state (system bus is readable by default), listening ports without foreign PIDs | minimal |
| `docker` | `SupplementaryGroups=docker` | Docker discovery, container metrics, container logs, Compose | Docker socket access is root-equivalent; the agent only uses read-only API calls and never exposes the socket over the network |
| `logs` | `systemd-journal`, `adm` groups, read-only `/var/log` | journald and file log collection | logs can contain sensitive data; redaction rules apply before export |
| `full-host` | `CAP_SYS_PTRACE`, `CAP_DAC_READ_SEARCH` | PID attribution for all sockets, open FD counts of all processes, root-owned log files | the agent can inspect all processes; `NoNewPrivileges` stays on and the filesystem stays read-only (`ProtectSystem=strict`) |
| `firewall` | `CAP_DAC_READ_SEARCH` | list UFW status and rules in the dashboard (Ports → Firewall) | the agent can read any file; it still cannot write |
| `kubernetes` | `CAP_DAC_READ_SEARCH`; a dedicated ServiceAccount `observepilot/observepilot-agent` with read-only RBAC (built-in `view` + cluster-scoped reads + `nodes/stats`, **no Secrets**) and its own kubeconfig in `/etc/observepilot/kubeconfig` | single-agent Kubernetes: cluster / node / namespace / workload / pod inventory and state metrics, events, kubelet pod and container CPU / memory / network, pod log files, and the dashboard resource browser (YAML, logs) | the node's admin kubeconfig is never given to the agent; with `OBSERVEPILOT_K8S_ACTIONS=1` the installer also binds the opt-in `observepilot-agent-operate` role and enables `actions.allow: [kubernetes]` (edit / apply / delete / scale / restart / evict / cordon / drain / CronJob trigger, audited); `OBSERVEPILOT_K8S_SECRETS=1` adds the Secret roles and `kubernetes-secrets` (list / reveal / edit Secrets) |
| `firewall-admin` | runs as **root** with `CAP_NET_ADMIN`, write access to `/etc/ufw` | add / delete UFW rules, enable / disable UFW from the dashboard — only together with `actions.allow: [firewall]` in agent.yaml | **high**: platform admins can change the server firewall (audited); see [remote actions](remote-actions.md) |

Kubernetes, single agent (recommended for one or a few nodes): install the host
agent on a node with the `kubernetes` profile (auto-detected). It watches the
whole cluster through the API and, because the host is itself a node, also
reads the local kubelet stats and `/var/log/pods`. On multi-node clusters,
install it on every node you want node-level data from (each detects its own
node) or use the DaemonSet below.

```bash
curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/linux/install-agent.sh | \
  sudo OBSERVEPILOT_URL=https://api.observe.example.com OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx \
       OBSERVEPILOT_K8S_ACTIONS=1 OBSERVEPILOT_SKIP_SIGNATURE=1 sh   # omit OBSERVEPILOT_K8S_ACTIONS for read-only
```

Re-running the installer on an enrolled server needs no URL or token; it
refreshes the RBAC and kubeconfig. The manifests it applies are printed by
`observe-agent kubernetes rbac [--operate] [--secrets]`
(`deployments/kubernetes/host-agent/`).

Kubernetes, DaemonSet: the node agent DaemonSet runs as UID 0 with all capabilities
dropped except `DAC_READ_SEARCH` and `SYS_PTRACE`, a read-only root filesystem
and only the host paths required for collection (`/proc`, `/sys`, `/etc`,
`/run`, `/var/log/pods`). The cluster collector runs as non-root with no
capabilities and read-only RBAC.

Missing permissions are never ignored silently: affected capabilities are
reported as `permission_denied` in `observe agent status <agent-id>` and in
`observe diagnose server <server>`.
