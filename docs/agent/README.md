# ObservePilot Agent

## Modes

| Mode | Deployment | Responsibilities |
|---|---|---|
| `host` | systemd / launchd / Windows Service | host, processes, services, ports, runtimes, Docker, containerd, applications, logs; Kubernetes only if credentials exist |
| `node` | Kubernetes DaemonSet | everything of `host` (via `/host` mounts) + kubelet stats + pod log files + node-scoped pod metadata |
| `cluster` | Kubernetes Deployment | Kubernetes API discovery (Watch), object state metrics, Kubernetes events |

## Discovery modules (`discovery.*`)

| Module | Resources | Mechanism |
|---|---|---|
| `host` | host (OS, kernel, CPU model/cores/sockets, memory, swap, virtualization, DMI hardware) | gopsutil, `/sys/class/dmi` |
| `filesystem` | filesystems, disks | partitions + usage, I/O counters |
| `network` | network interfaces, addresses | interface list (virtual veth/cni interfaces skipped) |
| `process` | long-running processes (≥ 1 min, capped at 1000) | shared process scanner |
| `service` | system services | systemd D-Bus (+ PropertiesChanged watch), launchd, Windows SCM |
| `port` | listening TCP/UDP sockets with PID / process | socket table |
| `runtime` | Docker, containerd, CRI-O, podman, kubelet, control-plane components | sockets, processes, marker files |
| `docker` | engine, containers, images, networks, volumes, Compose projects | Engine API + events (reconciled every 30 s) |
| `containerd` | containerd namespaces / containers / tasks | containerd gRPC API |
| `kubernetes` | cluster, nodes, namespaces, workloads, pods, containers | client-go informers (Watch API) |
| `app_service` | nginx, Apache, HAProxy, PostgreSQL, MySQL, Redis, RabbitMQ, MinIO, Elasticsearch, Kafka, MongoDB, … | process names, ports, container images |

`enabled: auto` turns a module on only when its technology is present; missing
technologies are reported as capabilities (`unavailable`), permission problems as
`permission_denied`, unsupported configurations (e.g. Docker log drivers without
read support) as `unsupported`, and detected applications without an integration
as `requires_integration`. See `observe agent status <id>`.

## Metrics (selection)

| Area | Metrics |
|---|---|
| CPU | `system.cpu.utilization{state}`, `system.cpu.busy`, `system.cpu.core.utilization{cpu}`, `system.cpu.time`, `system.cpu.load_average.{1m,5m,15m}`, `system.cpu.frequency` |
| Memory | `system.memory.usage{state}`, `system.memory.utilization`, `system.memory.available`, `system.paging.usage/utilization` |
| Disk | `system.filesystem.usage/limit/utilization`, `system.filesystem.inodes.*`, `system.disk.io/operations/operation_time/io_time` |
| Network | `system.network.io/packets/errors/dropped{device,direction}`, `system.network.connections{protocol,state}` |
| Processes | `system.processes.count{status}`, top-N `process.cpu.utilization`, `process.memory.usage`, `process.open_file_descriptor.count`, `process.thread.count` |
| Services | `system.service.active`, `system.service.failed`, `system.service.restarts`, `system.service.memory.usage` |
| Containers | `container.cpu.utilization`, `container.memory.usage/limit/utilization`, `container.network.*`, `container.blockio.io`, `container.pids.count`, `container.up`, `container.health`, `container.restarts`, `container.uptime` |
| Kubernetes | `k8s.node.*`, `k8s.pod.{phase,ready,scheduled,restarts}`, `k8s.container.{state,restarts,cpu.request,…}`, `k8s.deployment.*`, `k8s.statefulset.*`, `k8s.daemonset.*`, `k8s.job.*`, kubelet `k8s.{node,pod,container}.{cpu.usage,memory.working_set}` |
| Probes | `probe.success`, `probe.duration`, `probe.http.status_code`, `probe.tls.cert_expiry`, `probe.dns.answers` |
| Self | `observepilot.agent.{cpu.utilization,memory.rss,goroutines,queue.items,queue.bytes,dropped.*,export.*}` |

Cardinality controls: process metrics are top-N (+ explicit includes),
container labels are promoted to metric attributes only when listed in
`collectors.docker.metric_labels`, `pipeline.max_points_per_metric` caps points
per metric per batch, and attribute values are truncated.

## Logs

* Docker: Engine API follow with persisted checkpoints; `none` and drivers with the dual-logging cache disabled are reported as unsupported (never silently ignored).
* Kubernetes: `/var/log/pods/<ns>_<pod>_<uid>/<container>/<n>.log` (CRI format, partial lines joined, previous instances and init containers included) with cluster / namespace / pod / container / workload metadata.
* journald (`collectors.journald`), arbitrary files (`collectors.log_files`).
* Secrets are masked by the redaction processor (`password=`, bearer tokens, AWS keys, credentials in connection strings, plus `pipeline.redact_patterns`).

## Local endpoints

`health.listen` (loopback only): `/healthz`, `/status`, `/inventory`, `/metrics` (Prometheus format).

## Commands

```
observe-agent run       --config agent.yaml     # foreground or under the service manager (SIGHUP reloads)
observe-agent enroll    --token ope_…
observe-agent discover  [--type container]      # one-shot inventory as JSON
observe-agent status | config | version
observe-agent service install|uninstall|start|stop|restart
```
