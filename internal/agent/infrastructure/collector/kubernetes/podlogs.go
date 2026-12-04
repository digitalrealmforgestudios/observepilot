package kubernetes

import (
	"path/filepath"
	"strings"

	"k8s.io/apimachinery/pkg/types"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	k8sdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/kubernetes"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/logging"
)

// PodLogSource returns the file source for container logs written by the
// kubelet under /var/log/pods/<ns>_<pod>_<uid>/<container>/<restart>.log.
// Previous container instances (lower restart numbers) and init containers
// are included because they live in the same directory tree.
func PodLogSource(root string, cluster *k8sdisc.Cluster, nodeName string) logging.FileSource {
	return logging.FileSource{
		Glob:   filepath.Join(root, "*", "*", "*.log"),
		Format: logging.FormatCRI,
		Attributes: func(path string) map[string]string {
			return PodLogAttributes(root, path, cluster, nodeName)
		},
	}
}

// PodLogAttributes parses Kubernetes metadata from a pod log path and
// enriches it with workload / labels from the informer cache when available.
func PodLogAttributes(root, path string, cluster *k8sdisc.Cluster, nodeName string) map[string]string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) != 3 {
		return nil
	}
	podDir := strings.SplitN(parts[0], "_", 3)
	if len(podDir) != 3 {
		return nil
	}
	ns, pod, uid := podDir[0], podDir[1], podDir[2]
	container := parts[1]
	restart := strings.TrimSuffix(parts[2], ".log")
	attrs := map[string]string{
		"k8s.namespace.name": ns, "k8s.pod.name": pod, "k8s.pod.uid": uid, "k8s.container.name": container,
		"k8s.container.restart_count": restart, "k8s.node.name": nodeName, "log.source": "kubernetes",
		"service.name": container, "observepilot.resource.type": "k8s_container",
	}
	if cluster != nil {
		cuid, cname, _ := cluster.Info()
		attrs["k8s.cluster.name"] = cname
		attrs["observepilot.resource.id"] = resource.NewID(resource.ClusterScope(cuid), resource.TypeK8sContainer, uid+"/"+container)
		if f := cluster.Factory(); f != nil {
			if p, err := f.Core().V1().Pods().Lister().Pods(ns).Get(pod); err == nil && p.UID == types.UID(uid) {
				if owner := k8sdisc.Owner(p); owner != "" {
					attrs["k8s.workload"] = owner
					if i := strings.Index(owner, "/"); i > 0 {
						attrs["service.name"] = owner[i+1:]
					}
				}
				if app := p.Labels["app.kubernetes.io/name"]; app != "" {
					attrs["k8s.pod.label.app_kubernetes_io_name"] = app
				}
				for _, cs := range append(p.Status.InitContainerStatuses, p.Status.ContainerStatuses...) {
					if cs.Name == container {
						attrs["container.id"] = cs.ContainerID
					}
				}
			}
		}
	}
	return attrs
}
