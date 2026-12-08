# FinOps: Kubernetes rightsizing and cost

**Operate → FinOps** uses the metrics ObservePilot already collects — no
cloud billing access is needed:

| Data | Metric | Collected by |
|---|---|---|
| CPU / memory requests and limits per container | `k8s_container_cpu_request`, `…_limit`, `k8s_container_memory_request`, `…_limit` | cluster collector |
| CPU / memory usage per container | `k8s_container_cpu_usage`, `k8s_container_memory_working_set` | node agents (kubelet) |
| Node allocatable and usage | `k8s_node_cpu_allocatable`, `k8s_node_memory_allocatable`, `k8s_node_cpu_usage`, `k8s_node_memory_working_set` | cluster collector / node agents |
| Docker container usage | `container_cpu_utilization`, `container_memory_usage`, `container_network_io`, `container_up` | host agents |

## Rightsizing

For every workload container (pods are grouped by workload; replaced pods
are mapped by owner or by name) over the analysis window (default 7 days):

- **CPU recommendation** = P95 usage × headroom (default 1.2), rounded up to
  10 m.
- **Memory recommendation** = maximum working set × headroom, rounded up to
  16 MiB (memory is not compressible: the maximum is used).
- Status:
  - **under-provisioned** — CPU P95 above 90 % of the request, or memory
    above 90 % of the limit (OOM-kill risk). Fix these first.
  - **no requests** — missing CPU or memory request (unreliable scheduling,
    first eviction candidate).
  - **over-provisioned** — usage below 30 % of the request (configurable)
    with a meaningful difference (≥ 50 m CPU or ≥ 64 MiB memory).
  - **right-sized** — none of the above.
- CPU usage reaching the CPU limit is reported as probable throttling.
- **Savings / month** = (cost of current requests − cost of recommended
  requests) × pods. Negative values are the extra cost of becoming safe.

Click a row for a ready-to-use `resources:` block and a `kubectl set
resources` command (apply through your normal GitOps / Helm workflow;
ObservePilot never changes workloads by itself).

## Cost allocation

Cost per namespace, workload or cluster = `max(request, average usage)` ×
pods, priced with the vCPU-hour and GiB-hour rates. Efficiency = cost of what
is used / cost of what is allocated.

## Idle resources

- Docker containers running for the whole window with < 0.2 % of the host CPU
  and < 1 KiB/s of network traffic.
- Kubernetes workloads below the idle threshold (default 5 millicores on
  average; `kube-system` excluded), with the monthly cost of their requests.

## Node efficiency

Per node: CPU requested and used as a share of allocatable, and the monthly
cost of capacity that is allocatable but unused — candidates for smaller
nodes or bin-packing.

## Settings

**Pricing** (admin role), stored per organization (and optionally per project):

| Setting | Default | Meaning |
|---|---|---|
| `currency` | `USD` | display currency |
| `cpu_hour` | `0.0316` | price of one vCPU per hour |
| `memory_gb_hour` | `0.0042` | price of one GiB of memory per hour |
| `headroom` | `1.2` | safety margin on top of observed usage |
| `window` | `7d` | default analysis window (1h – 31d) |
| `overprovision_ratio` | `0.3` | usage / request below which a container is over-provisioned |
| `idle_cpu_cores` | `0.005` | average cores below which a workload is idle |

Defaults approximate public-cloud on-demand rates; enter your negotiated or
on-premises cost (e.g. node price ÷ (vCPU × 730 h)).

## API

`GET /api/v1/finops/summary`, `/finops/rightsizing?window=7d`,
`/finops/costs?group_by=namespace|workload|cluster&window=7d`,
`/finops/idle?window=7d`, `/finops/nodes`, `GET/PUT /finops/settings`.
