// Package containerd discovers containerd namespaces and containers via the
// containerd gRPC API (AGENTS.md §3.2 "Containerd Discovery"). Containers in
// the "k8s.io" namespace are Kubernetes-managed and annotated accordingly.
package containerd

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	containersapi "github.com/containerd/containerd/api/services/containers/v1"
	namespacesapi "github.com/containerd/containerd/api/services/namespaces/v1"
	tasksapi "github.com/containerd/containerd/api/services/tasks/v1"
	tasktypes "github.com/containerd/containerd/api/types/task"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

const nsHeader = "containerd-namespace"

// Discovery lists containerd containers across namespaces.
type Discovery struct {
	hostID string
	socket string

	lastErr error
	count   int
}

// NewDiscovery creates the module for the given socket path.
func NewDiscovery(hostID, socket string) *Discovery {
	return &Discovery{hostID: hostID, socket: strings.TrimPrefix(socket, "unix://")}
}

// Name implements Discovery.
func (d *Discovery) Name() string { return "containerd" }

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	if _, err := os.Stat(d.socket); err != nil {
		d.lastErr = collector.ErrUnavailable
		return nil, collector.ErrUnavailable
	}
	conn, err := grpc.NewClient("unix://"+d.socket, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		d.lastErr = err
		return nil, err
	}
	defer conn.Close()
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	nsResp, err := namespacesapi.NewNamespacesClient(conn).List(cctx, &namespacesapi.ListNamespacesRequest{})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "permission denied") {
			d.lastErr = collector.ErrPermissionDenied
			return nil, errors.Join(collector.ErrPermissionDenied, err)
		}
		d.lastErr = err
		return nil, err
	}
	engineID := resource.EngineScope(d.hostID, "containerd")
	engine := resource.New(d.hostID, resource.TypeContainerRuntime, "containerd-engine", "containerd")
	engine.ID = engineID
	engine.State = resource.StateRunning
	engine.ParentID = resource.NewID(d.hostID, resource.TypeHost, d.hostID)
	out := []resource.Resource{engine.WithAttr("runtime.name", "containerd").WithAttr("runtime.endpoint", "unix://"+d.socket)}

	cc := containersapi.NewContainersClient(conn)
	tc := tasksapi.NewTasksClient(conn)
	total := 0
	for _, ns := range nsResp.Namespaces {
		nctx := metadata.AppendToOutgoingContext(cctx, nsHeader, ns.Name)
		cs, err := cc.List(nctx, &containersapi.ListContainersRequest{})
		if err != nil {
			continue
		}
		status := map[string]*tasktypes.Process{}
		if ts, err := tc.List(nctx, &tasksapi.ListTasksRequest{}); err == nil {
			for _, t := range ts.Tasks {
				status[t.ContainerID] = t
			}
		}
		for _, c := range cs.Containers {
			info := resource.ContainerInfo{ID: c.ID, Name: c.ID, Image: c.Image, Runtime: "containerd", Namespace: ns.Name, State: "created", Labels: map[string]string{}}
			if c.CreatedAt != nil {
				info.Created = c.CreatedAt.AsTime()
			}
			if t, ok := status[c.ID]; ok {
				info.State = strings.ToLower(strings.TrimPrefix(t.Status.String(), "STATUS_"))
			}
			// Kubernetes CRI labels identify pod containers.
			if n := c.Labels["io.kubernetes.container.name"]; n != "" {
				info.Name = c.Labels["io.kubernetes.pod.namespace"] + "/" + c.Labels["io.kubernetes.pod.name"] + "/" + n
			}
			for _, k := range []string{"io.kubernetes.pod.namespace", "io.kubernetes.pod.name", "io.kubernetes.container.name", "io.cri-containerd.kind"} {
				if v := c.Labels[k]; v != "" {
					info.Labels[k] = v
				}
			}
			r := info.ToResource(d.hostID)
			r.ParentID = engineID
			out = append(out, r)
			total++
		}
	}
	d.lastErr, d.count = nil, total
	return out, nil
}

// Capabilities implements CapabilityReporter.
func (d *Discovery) Capabilities(context.Context) []collector.Capability {
	c := collector.Capability{Name: "containerd", Status: contract.CapabilitySupported}
	switch {
	case d.lastErr == nil:
		c.Detail = "containers discovered"
	case errors.Is(d.lastErr, collector.ErrPermissionDenied):
		c.Status, c.Detail = contract.CapabilityPermissionDenied, "containerd socket requires root or socket group access"
	case errors.Is(d.lastErr, collector.ErrUnavailable):
		c.Status = contract.CapabilityUnavailable
	default:
		c.Status, c.Detail = contract.CapabilityError, d.lastErr.Error()
	}
	return []collector.Capability{c}
}
