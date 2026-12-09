# On-demand tasks and remote actions

The dashboard and API can ask an agent to run **tasks** over the existing
outbound control stream (gRPC). No inbound port is opened on the server.

| Task | Kind | Agent mode | Requirements |
|---|---|---|---|
| Container inspect (env / labels / args redacted) | read | host, node | `docker` capability profile |
| Network connections (inbound / outbound, destinations, owning process) | read | host, node | none (`full-host` profile shows processes of other users) |
| Firewall status and rules (UFW) | read | host, node | `firewall` profile (`CAP_DAC_READ_SEARCH`) |
| Kubernetes resource types, object list (kind-specific columns), YAML (ConfigMaps / env redacted, **Secrets never**), container logs (incl. previous instance) | read | host (`kubernetes` profile), cluster | default read-only RBAC |
| Add / delete UFW rule, enable / disable / reload UFW | **write** | host, node | `actions.allow: [firewall]` + `firewall-admin` profile |
| Create / apply YAML (server-side apply), edit (replace with conflict check), delete (propagation, dry-run), scale, rollout restart, evict pod, cordon / uncordon / drain node, trigger / suspend / resume CronJob | **write** | host (`kubernetes` profile), cluster | `actions.allow: [kubernetes]` + operate RBAC (`OBSERVEPILOT_K8S_ACTIONS=1`, or `rbac-actions.yaml` for the cluster collector) |

## Security model

Remote writes conflict with the original monitoring-only design, so they are
**off by default** and need three independent decisions:

1. **Server owner opt-in** — `actions.enabled: true` and the action group in
   `actions.allow` in the agent's *local* `agent.yaml`. Remote configuration
   from the platform cannot change this, so a compromised platform cannot
   grant itself new powers.
2. **Privileges** — the OS / Kubernetes permissions are granted separately
   (`firewall-admin` systemd profile, `rbac-actions.yaml`). Without them the
   agent reports a clear "permission" error instead of failing silently.
3. **Platform RBAC** — write tasks require the `infra:operate` permission
   (organization **admin** or **owner**). Viewers and members can only read.

Every write task is recorded in the audit log (`agent.task.<kind>`, actor,
parameters — large manifests truncated — and outcome). Read tasks are not
audited. Results never contain Kubernetes Secrets; environment variables,
labels, arguments and ConfigMap values whose key looks sensitive (`password`,
`token`, `secret`, `api_key`, `credential`, `auth`, `dsn`, …) and passwords in
URLs (`scheme://user:•••@host`) are replaced by `••••••••` on the agent, before
anything leaves the server.

Guards on the agent:

* UFW rule parameters are validated (action, direction, protocol, port /
  range / list, IP / CIDR, comment charset) and `ufw` runs without a shell.
* Denying / deleting access to port 22, or enabling UFW without an SSH allow
  rule, is refused unless the request sets `force` (the dashboard asks for an
  explicit confirmation).
* Kubernetes apply is server-side apply with field manager `observepilot`;
  the dashboard runs a **dry-run** first and shows the result before applying.
  Secrets in manifests are refused. Evictions go through the Eviction API,
  so PodDisruptionBudgets are respected.

## Enable firewall actions on a Linux server

```bash
# 1. privileges (runs the agent as root — read the profile first)
sudo cp /usr/share/observepilot/profiles/firewall-admin.conf /etc/systemd/system/observepilot-agent.service.d/
#    or re-run the installer with OBSERVEPILOT_PROFILES=docker,firewall-admin
# 2. opt-in
sudo tee -a /etc/observepilot/agent.yaml >/dev/null <<'YAML'
actions:
  enabled: true
  allow: [firewall]
YAML
sudo systemctl daemon-reload && sudo systemctl restart observepilot-agent
```

Read-only rule listing only needs the `firewall` profile.

**Revoke:** remove `firewall-admin.conf` and the `actions` section, then
`systemctl daemon-reload && systemctl restart observepilot-agent`.

## Enable Kubernetes actions

Host agent (single-agent mode) — re-run the installer on the node:

```bash
curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/linux/install-agent.sh | \
  sudo OBSERVEPILOT_K8S_ACTIONS=1 OBSERVEPILOT_SKIP_SIGNATURE=1 sh
```

It binds `observepilot-agent-operate` (`deployments/kubernetes/host-agent/rbac-operate.yaml`)
and sets `OBSERVEPILOT_ACTIONS_ENABLED=true` / `OBSERVEPILOT_ACTIONS_ALLOW=kubernetes`
in `/etc/systemd/system/observepilot-agent.service.d/kubernetes.conf` (local
configuration only: the platform cannot enable actions remotely). Re-run
without `OBSERVEPILOT_K8S_ACTIONS` to go back to read-only.

Editing an object whose YAML was shown with redacted values (`••••••••`)
keeps the live value for every placeholder left untouched; protected
namespaces (`default`, `kube-*`, `observepilot`) cannot be deleted.

Cluster collector Deployment:

```bash
kubectl apply -f deployments/kubernetes/agent/rbac-actions.yaml
# cluster.yaml in the observepilot-agent ConfigMap:
#   actions: { enabled: true, allow: [kubernetes] }
kubectl -n observepilot rollout restart deployment/observepilot-cluster-collector
```

**Revoke:** `kubectl delete -f deployments/kubernetes/agent/rbac-actions.yaml`.

## API

```
POST /api/v1/servers/{id}/tasks          {"kind": "firewall.status"}
POST /api/v1/kubernetes/tasks?agent_id=&cluster=   {"kind": "k8s.get", "params": {"kind": "deployment", "namespace": "prod", "name": "web"}}
GET  /api/v1/kubernetes/collectors       # every agent connected to the Kubernetes API (host or cluster mode)
```

Kubernetes task kinds: `k8s.resources`, `k8s.list`, `k8s.get`, `k8s.logs`
(read); `k8s.apply` (`strategy: apply | replace`), `k8s.delete`, `k8s.scale`,
`k8s.restart`, `k8s.evict`, `k8s.node` (`cordon | uncordon | drain`),
`k8s.cronjob` (`trigger | suspend | resume`) (write). Payloads:
`internal/shared/contract/tasks.go`.

```
```

Errors: `403` (missing `infra:operate`, or actions disabled on the agent),
`400` (invalid parameters, guard refused), `503` (agent offline / not
connected / capability missing), `409` (the command itself failed).
