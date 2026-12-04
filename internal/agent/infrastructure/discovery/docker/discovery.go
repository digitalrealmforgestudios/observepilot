package docker

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Discovery discovers Docker resources.
type Discovery struct {
	hostID string
	cli    *client.Client

	mu        sync.Mutex
	inspected map[string]inspectCache // container ID -> cached inspect
	lastErr   error
	version   string
	apiVer    string
}

type inspectCache struct {
	status string // Summary.Status used as change marker
	info   resource.ContainerInfo
}

// NewDiscovery creates the Docker discovery module.
func NewDiscovery(hostID string, cli *client.Client) *Discovery {
	return &Discovery{hostID: hostID, cli: cli, inspected: map[string]inspectCache{}}
}

// Name implements Discovery.
func (d *Discovery) Name() string { return "docker" }

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	ver, err := d.cli.ServerVersion(ctx)
	if err != nil {
		err = Classify(err)
		d.setErr(err)
		return nil, err
	}
	d.mu.Lock()
	d.version, d.apiVer = ver.Version, ver.APIVersion
	d.mu.Unlock()

	engine := resource.New(d.hostID, resource.TypeDockerEngine, "docker", "docker")
	engine.ID = resource.EngineScope(d.hostID, "docker")
	engine.ParentID = resource.NewID(d.hostID, resource.TypeHost, d.hostID)
	engine.State = resource.StateRunning
	engine = engine.WithAttr("docker.version", ver.Version).
		WithAttr("docker.api_version", ver.APIVersion).
		WithAttr("docker.os", ver.Os).
		WithAttr("docker.arch", ver.Arch).
		WithAttr("docker.kernel", ver.KernelVersion)
	if info, err := d.cli.Info(ctx); err == nil {
		engine = engine.WithAttr("docker.storage_driver", info.Driver).
			WithAttr("docker.logging_driver", info.LoggingDriver).
			WithAttr("docker.cgroup_driver", info.CgroupDriver).
			WithAttr("docker.cgroup_version", info.CgroupVersion).
			WithAttr("docker.root_dir", info.DockerRootDir).
			WithAttr("docker.containers", strconv.Itoa(info.Containers)).
			WithAttr("docker.images", strconv.Itoa(info.Images)).
			WithAttr("docker.swarm", string(info.Swarm.LocalNodeState))
	}
	out := []resource.Resource{engine}

	containers, err := d.Containers(ctx)
	if err != nil {
		d.setErr(err)
		return nil, err
	}
	projects := map[string]*resource.ComposeProjectInfo{}
	for _, c := range containers {
		out = append(out, c.ToResource(d.hostID))
		if c.ComposeProj == "" {
			continue
		}
		p, ok := projects[c.ComposeProj]
		if !ok {
			p = &resource.ComposeProjectInfo{Name: c.ComposeProj, WorkingDir: c.ComposeDir, ConfigFiles: c.ComposeFiles}
			projects[c.ComposeProj] = p
		}
		p.Containers++
		if c.State == "running" {
			p.Running++
		}
		if c.ComposeSvc != "" && !contains(p.Services, c.ComposeSvc) {
			p.Services = append(p.Services, c.ComposeSvc)
		}
	}
	for _, p := range projects {
		sort.Strings(p.Services)
		out = append(out, p.ToResource(d.hostID))
	}

	if imgs, err := d.cli.ImageList(ctx, image.ListOptions{}); err == nil {
		for _, im := range imgs {
			name := im.ID
			if len(im.RepoTags) > 0 && im.RepoTags[0] != "<none>:<none>" {
				name = im.RepoTags[0]
			}
			r := resource.New(d.hostID, resource.TypeImage, im.ID, name)
			r.ParentID = engine.ID
			r.State = resource.StateActive
			r = r.WithAttr("image.id", im.ID).
				WithAttr("image.tags", strings.Join(im.RepoTags, ",")).
				WithAttr("image.size_bytes", strconv.FormatInt(im.Size, 10)).
				WithAttr("image.created", time.Unix(im.Created, 0).UTC().Format(time.RFC3339)).
				WithAttr("image.containers", strconv.FormatInt(im.Containers, 10))
			out = append(out, r)
		}
	}
	if nets, err := d.cli.NetworkList(ctx, network.ListOptions{}); err == nil {
		for _, n := range nets {
			r := resource.New(d.hostID, resource.TypeDockerNetwork, n.ID, n.Name)
			r.ParentID = engine.ID
			r.State = resource.StateActive
			r = r.WithAttr("network.id", n.ID).WithAttr("network.driver", n.Driver).
				WithAttr("network.scope", n.Scope).WithAttr("network.internal", strconv.FormatBool(n.Internal)).
				WithAttr("compose.project", n.Labels[resource.LabelComposeProject])
			out = append(out, r)
		}
	}
	if vols, err := d.cli.VolumeList(ctx, volume.ListOptions{}); err == nil {
		for _, v := range vols.Volumes {
			if v == nil {
				continue
			}
			r := resource.New(d.hostID, resource.TypeDockerVolume, v.Name, v.Name)
			r.ParentID = engine.ID
			r.State = resource.StateActive
			r = r.WithAttr("volume.driver", v.Driver).WithAttr("volume.mountpoint", v.Mountpoint).
				WithAttr("volume.scope", v.Scope).WithAttr("compose.project", v.Labels[resource.LabelComposeProject])
			out = append(out, r)
		}
	}
	d.setErr(nil)
	return out, nil
}

// Containers lists all containers with inspect details (cached until the
// container status changes).
func (d *Discovery) Containers(ctx context.Context) ([]resource.ContainerInfo, error) {
	list, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil, Classify(err)
	}
	d.mu.Lock()
	cache := d.inspected
	d.mu.Unlock()
	next := make(map[string]inspectCache, len(list))
	out := make([]resource.ContainerInfo, 0, len(list))
	for _, s := range list {
		if c, ok := cache[s.ID]; ok && c.status == s.Status {
			next[s.ID] = c
			out = append(out, c.info)
			continue
		}
		info := fromSummary(s)
		if insp, err := d.cli.ContainerInspect(ctx, s.ID); err == nil {
			enrich(&info, insp)
		}
		next[s.ID] = inspectCache{status: s.Status, info: info}
		out = append(out, info)
	}
	d.mu.Lock()
	d.inspected = next
	d.mu.Unlock()
	return out, nil
}

// Watch implements WatchableDiscovery using the Docker events API.
func (d *Discovery) Watch(ctx context.Context, trigger func(reason string)) error {
	f := filters.NewArgs()
	for _, t := range []string{"container", "image", "network", "volume"} {
		f.Add("type", t)
	}
	msgs, errs := d.cli.Events(ctx, events.ListOptions{Filters: f})
	for {
		select {
		case <-ctx.Done():
			return nil
		case m, ok := <-msgs:
			if !ok {
				return errors.New("docker event stream closed")
			}
			switch m.Action {
			case events.ActionCreate, events.ActionStart, events.ActionStop, events.ActionDie, events.ActionRestart,
				events.ActionDestroy, events.ActionPause, events.ActionUnPause, events.ActionPull, events.ActionDelete,
				events.ActionRename, events.ActionHealthStatusHealthy, events.ActionHealthStatusUnhealthy,
				events.ActionRemove, events.ActionConnect, events.ActionDisconnect, events.ActionUnTag, events.ActionTag:
				trigger(fmt.Sprintf("docker:%s:%s", m.Type, m.Action))
			default:
				if strings.HasPrefix(string(m.Action), "health_status") {
					trigger("docker:health")
				}
			}
		case err, ok := <-errs:
			if !ok || err == nil {
				return errors.New("docker event stream ended")
			}
			return Classify(err)
		}
	}
}

// Capabilities implements CapabilityReporter.
func (d *Discovery) Capabilities(context.Context) []collector.Capability {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := collector.Capability{Name: "docker", Status: contract.CapabilitySupported, Detail: "Docker " + d.version}
	switch {
	case d.lastErr == nil:
	case errors.Is(d.lastErr, collector.ErrPermissionDenied):
		c.Status, c.Detail = contract.CapabilityPermissionDenied, "add the agent user to the docker group or use the docker capability profile"
	case errors.Is(d.lastErr, collector.ErrUnavailable):
		c.Status, c.Detail = contract.CapabilityUnavailable, "Docker Engine not detected"
	default:
		c.Status, c.Detail = contract.CapabilityError, d.lastErr.Error()
	}
	return []collector.Capability{c}
}

func (d *Discovery) setErr(err error) {
	d.mu.Lock()
	d.lastErr = err
	d.mu.Unlock()
}

func fromSummary(s container.Summary) resource.ContainerInfo {
	name := s.ID
	if len(s.Names) > 0 {
		name = strings.TrimPrefix(s.Names[0], "/")
	}
	info := resource.ContainerInfo{
		ID: s.ID, Name: name, Image: s.Image, ImageID: s.ImageID, Runtime: "docker", State: string(s.State),
		Labels: s.Labels, Created: time.Unix(s.Created, 0),
		ComposeProj: s.Labels[resource.LabelComposeProject], ComposeSvc: s.Labels[resource.LabelComposeService],
		ComposeDir: s.Labels[resource.LabelComposeWorkingDir], ComposeFiles: s.Labels[resource.LabelComposeConfigFile],
	}
	if s.NetworkSettings != nil {
		for n := range s.NetworkSettings.Networks {
			info.Networks = append(info.Networks, n)
		}
		sort.Strings(info.Networks)
	}
	for _, p := range s.Ports {
		spec := strconv.Itoa(int(p.PrivatePort)) + "/" + p.Type
		if p.PublicPort > 0 {
			spec = p.IP + ":" + strconv.Itoa(int(p.PublicPort)) + "->" + spec
		}
		if !contains(info.Ports, spec) {
			info.Ports = append(info.Ports, spec)
		}
	}
	sort.Strings(info.Ports)
	return info
}

func enrich(info *resource.ContainerInfo, insp container.InspectResponse) {
	if insp.ContainerJSONBase == nil {
		return
	}
	info.RestartCount = insp.RestartCount
	if insp.State != nil {
		if insp.State.Health != nil {
			info.Health = insp.State.Health.Status
		}
		if t, err := time.Parse(time.RFC3339Nano, insp.State.StartedAt); err == nil {
			info.StartedAt = t
		}
	}
	if insp.Config != nil {
		info.TTY = insp.Config.Tty
	}
	if insp.HostConfig != nil {
		info.RestartPolicy = string(insp.HostConfig.RestartPolicy.Name)
		info.LogDriver = insp.HostConfig.LogConfig.Type
		if insp.HostConfig.LogConfig.Config["cache-disabled"] == "true" {
			if info.Labels == nil {
				info.Labels = map[string]string{}
			}
			// surfaced to the log collector so it can report unsupported drivers
			info.Labels["observepilot.log.cache_disabled"] = "true"
		}
	}
}

func contains(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}
