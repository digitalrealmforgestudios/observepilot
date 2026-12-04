package contract

import "time"

// Resource types of the unified inventory model (AGENTS.md §19.1).
const (
	ResourceHost             = "host"
	ResourceProcess          = "process"
	ResourceSystemService    = "system_service"
	ResourceListeningPort    = "listening_port"
	ResourceFilesystem       = "filesystem"
	ResourceDisk             = "disk"
	ResourceNetworkInterface = "network_interface"
	ResourceContainerRuntime = "container_runtime"
	ResourceAppService       = "application_service"
	ResourceDockerEngine     = "docker_engine"
	ResourceContainer        = "container"
	ResourceImage            = "container_image"
	ResourceDockerNetwork    = "docker_network"
	ResourceDockerVolume     = "docker_volume"
	ResourceComposeProject   = "compose_project"
	ResourceK8sCluster       = "k8s_cluster"
	ResourceK8sNode          = "k8s_node"
	ResourceK8sNamespace     = "k8s_namespace"
	ResourceK8sDeployment    = "k8s_deployment"
	ResourceK8sStatefulSet   = "k8s_statefulset"
	ResourceK8sDaemonSet     = "k8s_daemonset"
	ResourceK8sJob           = "k8s_job"
	ResourceK8sPod           = "k8s_pod"
	ResourceK8sContainer     = "k8s_container"
	ResourceIntegration      = "integration"
)

// Resource is the wire representation of an inventory item.
type Resource struct {
	ID         string            `json:"id"`
	Type       string            `json:"type"`
	NativeID   string            `json:"native_id"`
	Name       string            `json:"name"`
	HostID     string            `json:"host_id,omitempty"`
	ParentID   string            `json:"parent_id,omitempty"`
	State      string            `json:"state"`
	Attributes map[string]string `json:"attributes,omitempty"`
	FirstSeen  time.Time         `json:"first_seen"`
	LastSeen   time.Time         `json:"last_seen"`
}

// InventoryReport is published by agents. When Full is true the platform
// marks every resource owned by the agent that is not in the report as removed.
type InventoryReport struct {
	Full       bool       `json:"full"`
	Resources  []Resource `json:"resources"`
	Removed    []string   `json:"removed,omitempty"`
	ReportedAt time.Time  `json:"reported_at"`
}

// InventoryAck is returned to the agent after an inventory report.
type InventoryAck struct {
	Accepted int `json:"accepted"`
	Removed  int `json:"removed"`
}
