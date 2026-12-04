package resource

import (
	"strconv"
	"time"
)

// ProcessInfo describes a running OS process.
type ProcessInfo struct {
	PID        int32
	PPID       int32
	Name       string
	Executable string
	Cmdline    string
	Username   string
	State      string
	StartTime  time.Time
	CPUPercent float64
	MemoryRSS  uint64
	MemPercent float32
	OpenFDs    int32
	Threads    int32
}

// ProcessNativeID makes the PID unique over time by combining it with the start time.
func ProcessNativeID(pid int32, start time.Time) string {
	return strconv.Itoa(int(pid)) + "@" + strconv.FormatInt(start.Unix(), 10)
}

// ToResource converts a process into a resource.
func (p ProcessInfo) ToResource(hostID string) Resource {
	r := New(hostID, TypeProcess, ProcessNativeID(p.PID, p.StartTime), p.Name)
	r.ParentID = NewID(hostID, TypeHost, hostID)
	r.State = StateRunning
	return r.WithAttr("process.pid", strconv.Itoa(int(p.PID))).
		WithAttr("process.parent_pid", strconv.Itoa(int(p.PPID))).
		WithAttr("process.executable.name", p.Name).
		WithAttr("process.executable.path", p.Executable).
		WithAttr("process.owner", p.Username).
		WithAttr("process.status", p.State).
		WithAttr("process.start_time", p.StartTime.UTC().Format(time.RFC3339))
}

// SystemServiceInfo describes a service managed by the OS service manager
// (systemd, launchd, Windows SCM, OpenRC …).
type SystemServiceInfo struct {
	Name         string
	Description  string
	Manager      string // systemd, launchd, windows, sysv
	LoadState    string
	ActiveState  string // active, inactive, failed, activating …
	SubState     string // running, exited, dead …
	Enabled      string // enabled, disabled, static …
	MainPID      int32
	RestartCount int64
	StartedAt    time.Time
	MemoryBytes  uint64
	CPUNanos     uint64
}

// ToResource converts a system service into a resource.
func (s SystemServiceInfo) ToResource(hostID string) Resource {
	r := New(hostID, TypeSystemService, s.Manager+":"+s.Name, s.Name)
	r.ParentID = NewID(hostID, TypeHost, hostID)
	switch s.ActiveState {
	case "active", "running":
		r.State = StateActive
	case "failed":
		r.State = StateFailed
	case "inactive", "stopped":
		r.State = StateInactive
	default:
		r.State = State(s.ActiveState)
	}
	r = r.WithAttr("service.manager", s.Manager).
		WithAttr("service.description", s.Description).
		WithAttr("service.load_state", s.LoadState).
		WithAttr("service.active_state", s.ActiveState).
		WithAttr("service.sub_state", s.SubState).
		WithAttr("service.enabled", s.Enabled)
	if s.MainPID > 0 {
		r = r.WithAttr("process.pid", strconv.Itoa(int(s.MainPID)))
	}
	if s.RestartCount > 0 {
		r = r.WithAttr("service.restart_count", strconv.FormatInt(s.RestartCount, 10))
	}
	if !s.StartedAt.IsZero() {
		r = r.WithAttr("service.started_at", s.StartedAt.UTC().Format(time.RFC3339))
	}
	return r
}

// ListeningPortInfo describes a listening TCP/UDP socket.
type ListeningPortInfo struct {
	Protocol    string // tcp, tcp6, udp, udp6
	Address     string
	Port        uint32
	PID         int32
	ProcessName string
}

// ToResource converts a listening port into a resource.
func (p ListeningPortInfo) ToResource(hostID string) Resource {
	native := p.Protocol + "/" + p.Address + ":" + strconv.Itoa(int(p.Port))
	r := New(hostID, TypeListeningPort, native, p.Protocol+"/"+strconv.Itoa(int(p.Port)))
	r.ParentID = NewID(hostID, TypeHost, hostID)
	r.State = StateActive
	r = r.WithAttr("network.transport", p.Protocol).
		WithAttr("network.local.address", p.Address).
		WithAttr("network.local.port", strconv.Itoa(int(p.Port))).
		WithAttr("process.executable.name", p.ProcessName)
	if p.PID > 0 {
		r = r.WithAttr("process.pid", strconv.Itoa(int(p.PID)))
	}
	return r
}

// AppServiceInfo describes a well-known application detected on the host
// (nginx, postgres, redis …) regardless of how it is deployed.
type AppServiceInfo struct {
	Kind        string // nginx, postgresql, redis, …
	Name        string
	Deployment  string // host, docker, kubernetes
	PIDs        []int32
	Ports       []uint32
	ContainerID string
	Version     string
	// Integration is the integration that can collect deep metrics, if any.
	Integration       string
	IntegrationStatus string // supported, requires_integration, unsupported
}

// ToResource converts a detected application into a resource.
func (a AppServiceInfo) ToResource(hostID string) Resource {
	native := a.Kind + ":" + a.Deployment + ":" + a.Name
	r := New(hostID, TypeAppService, native, a.Name)
	r.ParentID = NewID(hostID, TypeHost, hostID)
	r.State = StateRunning
	ports := make([]string, 0, len(a.Ports))
	for _, p := range a.Ports {
		ports = append(ports, strconv.Itoa(int(p)))
	}
	pids := make([]string, 0, len(a.PIDs))
	for _, p := range a.PIDs {
		pids = append(pids, strconv.Itoa(int(p)))
	}
	return r.WithAttr("app.kind", a.Kind).
		WithAttr("app.deployment", a.Deployment).
		WithAttr("app.version", a.Version).
		WithAttr("app.ports", joinComma(ports)).
		WithAttr("app.pids", joinComma(pids)).
		WithAttr("container.id", a.ContainerID).
		WithAttr("integration.name", a.Integration).
		WithAttr("integration.status", a.IntegrationStatus)
}

// RuntimeInfo describes an available container runtime / orchestrator component.
type RuntimeInfo struct {
	Name     string // docker, containerd, cri-o, podman, kubelet, kube-apiserver …
	Version  string
	Endpoint string
	Status   string // available, permission_denied, unavailable
	Detail   string
}

// ToResource converts a runtime into a resource.
func (rt RuntimeInfo) ToResource(hostID string) Resource {
	r := New(hostID, TypeContainerRuntime, rt.Name, rt.Name)
	r.ParentID = NewID(hostID, TypeHost, hostID)
	r.State = StateActive
	if rt.Status != "available" {
		r.State = StateInactive
	}
	return r.WithAttr("runtime.name", rt.Name).
		WithAttr("runtime.version", rt.Version).
		WithAttr("runtime.endpoint", rt.Endpoint).
		WithAttr("runtime.status", rt.Status).
		WithAttr("runtime.detail", rt.Detail)
}
