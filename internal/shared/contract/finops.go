package contract

// FinOpsSettings are the pricing and analysis settings of a scope.
type FinOpsSettings struct {
	Currency string `json:"currency"` // display only, e.g. USD, IDR
	// CPUHour is the price of one vCPU per hour; MemoryGBHour of one GiB of
	// memory per hour (defaults approximate public-cloud on-demand prices).
	CPUHour      float64 `json:"cpu_hour"`
	MemoryGBHour float64 `json:"memory_gb_hour"`
	// Headroom multiplies observed usage for recommendations (1.2 = +20 %).
	Headroom float64 `json:"headroom"`
	// Window of the usage analysis (e.g. 7d).
	Window string `json:"window"`
	// OverprovisionRatio: P95 usage below this share of the request is over-provisioned.
	OverprovisionRatio float64 `json:"overprovision_ratio"`
	// IdleCPUCores: average usage below this is idle.
	IdleCPUCores float64 `json:"idle_cpu_cores"`
}

// Rightsizing statuses.
const (
	RightsizeOver    = "overprovisioned"
	RightsizeUnder   = "underprovisioned"
	RightsizeMissing = "missing_requests"
	RightsizeOK      = "ok"
)

// RightsizingRecommendation is a CPU / memory recommendation for one
// container of a workload.
type RightsizingRecommendation struct {
	Cluster   string `json:"cluster,omitempty"`
	Namespace string `json:"namespace"`
	Workload  string `json:"workload"`
	Container string `json:"container"`
	Pods      int    `json:"pods"`

	CPURequest     float64 `json:"cpu_request"` // cores
	CPULimit       float64 `json:"cpu_limit"`
	CPUP95         float64 `json:"cpu_p95"`
	CPUMax         float64 `json:"cpu_max"`
	CPURecommended float64 `json:"cpu_recommended"`

	MemRequest     float64 `json:"mem_request"` // bytes
	MemLimit       float64 `json:"mem_limit"`
	MemP95         float64 `json:"mem_p95"`
	MemMax         float64 `json:"mem_max"`
	MemRecommended float64 `json:"mem_recommended"`

	Status         string   `json:"status"`
	Reasons        []string `json:"reasons,omitempty"`
	MonthlyCost    float64  `json:"monthly_cost"`    // current requests
	MonthlySavings float64  `json:"monthly_savings"` // > 0 save, < 0 extra cost to be safe
}

// IdleResource is a container / workload that barely uses its resources.
type IdleResource struct {
	Kind        string  `json:"kind"` // docker_container, k8s_workload
	Name        string  `json:"name"`
	Host        string  `json:"host,omitempty"`
	Cluster     string  `json:"cluster,omitempty"`
	Namespace   string  `json:"namespace,omitempty"`
	CPUAvg      float64 `json:"cpu_avg"` // cores (k8s) or share of host CPU (docker)
	MemAvg      float64 `json:"mem_avg"` // bytes
	NetBytesSec float64 `json:"net_bytes_sec"`
	MonthlyCost float64 `json:"monthly_cost,omitempty"`
	Reason      string  `json:"reason"`
}

// NodeEfficiency compares allocatable, requested and used resources of a node.
type NodeEfficiency struct {
	Cluster          string  `json:"cluster,omitempty"`
	Node             string  `json:"node"`
	CPUAllocatable   float64 `json:"cpu_allocatable"`
	CPURequested     float64 `json:"cpu_requested"`
	CPUUsed          float64 `json:"cpu_used"`
	MemAllocatable   float64 `json:"mem_allocatable"`
	MemRequested     float64 `json:"mem_requested"`
	MemUsed          float64 `json:"mem_used"`
	MonthlyCost      float64 `json:"monthly_cost"`
	MonthlyIdleCost  float64 `json:"monthly_idle_cost"` // allocatable not used
	RequestedPercent float64 `json:"requested_percent"`
	UsedPercent      float64 `json:"used_percent"`
}

// CostAllocation is the cost of one group (namespace, workload, cluster).
type CostAllocation struct {
	Group       string  `json:"group"`
	Cluster     string  `json:"cluster,omitempty"`
	CPUCores    float64 `json:"cpu_cores"` // max(request, usage)
	MemoryBytes float64 `json:"mem_bytes"` // max(request, usage)
	CPUUsed     float64 `json:"cpu_used"`  // average usage
	MemUsed     float64 `json:"mem_used"`  // average usage
	MonthlyCost float64 `json:"monthly_cost"`
	Efficiency  float64 `json:"efficiency"` // used cost / allocated cost
}

// FinOpsSummary is the overview of a scope.
type FinOpsSummary struct {
	Currency          string  `json:"currency"`
	MonthlyCost       float64 `json:"monthly_cost"`
	PotentialSavings  float64 `json:"potential_savings"`
	CPUEfficiency     float64 `json:"cpu_efficiency"` // used / requested
	MemoryEfficiency  float64 `json:"memory_efficiency"`
	Overprovisioned   int     `json:"overprovisioned"`
	Underprovisioned  int     `json:"underprovisioned"`
	MissingRequests   int     `json:"missing_requests"`
	IdleResources     int     `json:"idle_resources"`
	ClusterNodes      int     `json:"cluster_nodes"`
	NodesIdleCost     float64 `json:"nodes_idle_cost"`
	Window            string  `json:"window"`
	HasKubernetesData bool    `json:"has_kubernetes_data"`
}
