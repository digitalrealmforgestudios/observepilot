// Package resource defines the unified, technology-agnostic inventory model
// (AGENTS.md §19). It must not import any SDK or infrastructure package.
package resource

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

// Type identifies the kind of a resource.
type Type string

// Resource types. A server may contain many of them simultaneously.
const (
	TypeHost             Type = "host"
	TypeProcess          Type = "process"
	TypeSystemService    Type = "system_service"
	TypeListeningPort    Type = "listening_port"
	TypeFilesystem       Type = "filesystem"
	TypeDisk             Type = "disk"
	TypeNetworkInterface Type = "network_interface"
	TypeContainerRuntime Type = "container_runtime"
	TypeAppService       Type = "application_service"

	TypeDockerEngine   Type = "docker_engine"
	TypeContainer      Type = "container"
	TypeImage          Type = "container_image"
	TypeDockerNetwork  Type = "docker_network"
	TypeDockerVolume   Type = "docker_volume"
	TypeComposeProject Type = "compose_project"

	TypeK8sCluster     Type = "k8s_cluster"
	TypeK8sNode        Type = "k8s_node"
	TypeK8sNamespace   Type = "k8s_namespace"
	TypeK8sDeployment  Type = "k8s_deployment"
	TypeK8sStatefulSet Type = "k8s_statefulset"
	TypeK8sDaemonSet   Type = "k8s_daemonset"
	TypeK8sJob         Type = "k8s_job"
	TypeK8sPod         Type = "k8s_pod"
	TypeK8sContainer   Type = "k8s_container"

	TypeIntegration Type = "integration"
)

// State is the lifecycle state of a resource.
type State string

// Lifecycle states.
const (
	StateRunning  State = "running"
	StateStopped  State = "stopped"
	StateActive   State = "active"
	StateInactive State = "inactive"
	StateFailed   State = "failed"
	StateReady    State = "ready"
	StateNotReady State = "not_ready"
	StatePending  State = "pending"
	StateRemoved  State = "removed"
	StateUnknown  State = "unknown"
)

// Resource is one discovered infrastructure item.
type Resource struct {
	ID         string
	Type       Type
	NativeID   string // identifier in the source system (container ID, PID+start, pod UID, unit name …)
	Name       string
	HostID     string // physical / virtual host or, for cluster-scoped objects, the cluster UID
	ParentID   string
	State      State
	Attributes map[string]string
	FirstSeen  time.Time
	LastSeen   time.Time
}

// NewID derives a stable resource ID from the scope (host ID or cluster UID),
// resource type and native identifier. IDs therefore survive agent restarts and
// do not depend only on names (AGENTS.md §19.2).
func NewID(scope string, t Type, nativeID string) string {
	h := sha256.Sum256([]byte(scope + "\x00" + string(t) + "\x00" + nativeID))
	return "res_" + hex.EncodeToString(h[:12])
}

// New constructs a resource with a stable ID.
func New(scope string, t Type, nativeID, name string) Resource {
	return Resource{
		ID:         NewID(scope, t, nativeID),
		Type:       t,
		NativeID:   nativeID,
		Name:       name,
		HostID:     scope,
		State:      StateUnknown,
		Attributes: map[string]string{},
	}
}

// WithAttr sets an attribute when the value is not empty and returns the resource.
func (r Resource) WithAttr(key, value string) Resource {
	if r.Attributes == nil {
		r.Attributes = map[string]string{}
	}
	if strings.TrimSpace(value) != "" {
		r.Attributes[key] = value
	}
	return r
}

// Fingerprint returns a hash of the mutable content of a resource and is used
// to detect updates between discovery cycles.
func (r Resource) Fingerprint() string {
	h := sha256.New()
	h.Write([]byte(r.Name))
	h.Write([]byte{0})
	h.Write([]byte(r.State))
	h.Write([]byte{0})
	h.Write([]byte(r.ParentID))
	keys := make([]string, 0, len(r.Attributes))
	for k := range r.Attributes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h.Write([]byte{0})
		h.Write([]byte(k))
		h.Write([]byte{'='})
		h.Write([]byte(r.Attributes[k]))
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// Clone returns a deep copy.
func (r Resource) Clone() Resource {
	c := r
	c.Attributes = make(map[string]string, len(r.Attributes))
	for k, v := range r.Attributes {
		c.Attributes[k] = v
	}
	return c
}
