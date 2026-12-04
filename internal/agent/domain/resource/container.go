package resource

import (
	"strconv"
	"time"
)

// Well-known Compose labels (Docker Compose v2).
const (
	LabelComposeProject    = "com.docker.compose.project"
	LabelComposeService    = "com.docker.compose.service"
	LabelComposeWorkingDir = "com.docker.compose.project.working_dir"
	LabelComposeConfigFile = "com.docker.compose.project.config_files"
	LabelComposeNumber     = "com.docker.compose.container-number"
)

// ContainerInfo is a runtime-neutral container description (Docker, containerd, CRI-O).
type ContainerInfo struct {
	ID            string
	Name          string
	Image         string
	ImageID       string
	Runtime       string // docker, containerd, cri-o
	Namespace     string // containerd namespace
	State         string // created, running, paused, restarting, exited, dead
	Health        string // healthy, unhealthy, starting, none
	Labels        map[string]string
	Created       time.Time
	StartedAt     time.Time
	RestartCount  int
	RestartPolicy string
	LogDriver     string
	TTY           bool
	ComposeProj   string
	ComposeSvc    string
	ComposeDir    string
	ComposeFiles  string
	Networks      []string
	Ports         []string
}

// EngineScope returns the docker engine resource ID for the host.
func EngineScope(hostID, runtime string) string {
	return NewID(hostID, TypeDockerEngine, runtime)
}

// ToResource converts a container into a resource. Labels are kept as
// inventory attributes (not metric labels) to avoid high cardinality.
func (c ContainerInfo) ToResource(hostID string) Resource {
	r := New(hostID, TypeContainer, c.Runtime+"://"+c.ID, c.Name)
	r.ParentID = EngineScope(hostID, c.Runtime)
	switch c.State {
	case "running":
		r.State = StateRunning
	case "created", "restarting":
		r.State = StatePending
	case "dead":
		r.State = StateFailed
	default:
		r.State = StateStopped
	}
	r = r.WithAttr("container.id", c.ID).
		WithAttr("container.name", c.Name).
		WithAttr("container.runtime", c.Runtime).
		WithAttr("container.image.name", c.Image).
		WithAttr("container.image.id", c.ImageID).
		WithAttr("container.state", c.State).
		WithAttr("container.health", c.Health).
		WithAttr("container.namespace", c.Namespace).
		WithAttr("container.restart_policy", c.RestartPolicy).
		WithAttr("container.restart_count", strconv.Itoa(c.RestartCount)).
		WithAttr("container.log_driver", c.LogDriver).
		WithAttr("container.tty", boolStr(c.TTY)).
		WithAttr("container.created", fmtTime(c.Created)).
		WithAttr("container.started_at", fmtTime(c.StartedAt)).
		WithAttr("container.networks", joinComma(c.Networks)).
		WithAttr("container.ports", joinComma(c.Ports)).
		WithAttr("compose.project", c.ComposeProj).
		WithAttr("compose.service", c.ComposeSvc).
		WithAttr("compose.working_dir", c.ComposeDir).
		WithAttr("compose.config_files", c.ComposeFiles)
	for k, v := range c.Labels {
		r = r.WithAttr("label."+k, v)
	}
	return r
}

// ComposeProjectInfo groups containers belonging to one Compose project.
type ComposeProjectInfo struct {
	Name        string
	WorkingDir  string
	ConfigFiles string
	Services    []string
	Containers  int
	Running     int
}

// ToResource converts a compose project into a resource.
func (p ComposeProjectInfo) ToResource(hostID string) Resource {
	r := New(hostID, TypeComposeProject, p.Name, p.Name)
	r.ParentID = EngineScope(hostID, "docker")
	r.State = StateStopped
	if p.Running > 0 {
		r.State = StateRunning
	}
	return r.WithAttr("compose.project", p.Name).
		WithAttr("compose.working_dir", p.WorkingDir).
		WithAttr("compose.config_files", p.ConfigFiles).
		WithAttr("compose.services", joinComma(p.Services)).
		WithAttr("compose.containers", strconv.Itoa(p.Containers)).
		WithAttr("compose.running", strconv.Itoa(p.Running))
}

func fmtTime(t time.Time) string {
	if t.IsZero() || t.Year() < 1971 {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return ""
}
