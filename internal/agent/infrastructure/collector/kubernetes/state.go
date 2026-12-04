// Package kubernetes implements Kubernetes collectors: object state metrics
// (cluster mode), Kubernetes events as logs, kubelet stats (node mode) and
// pod log sources (AGENTS.md §6.3, §6.4).
package kubernetes

import (
	"context"
	"errors"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	k8sdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/kubernetes"
)

// StateCollector derives kube-state style metrics from informer caches.
type StateCollector struct {
	sink         telemetry.Sink
	cluster      *k8sdisc.Cluster
	metricLabels []string
	start        time.Time
}

// NewStateCollector creates the collector.
func NewStateCollector(sink telemetry.Sink, cluster *k8sdisc.Cluster, metricLabels []string) *StateCollector {
	return &StateCollector{sink: sink, cluster: cluster, metricLabels: metricLabels, start: time.Now()}
}

// Name implements MetricCollector.
func (s *StateCollector) Name() string { return "kubernetes_state" }

// Collect implements MetricCollector.
func (s *StateCollector) Collect(ctx context.Context) error {
	if err := s.cluster.Start(ctx); err != nil {
		return err
	}
	f := s.cluster.Factory()
	if f == nil {
		return errors.Join(collector.ErrUnavailable, errors.New("kubernetes informers not started"))
	}
	uid, name, _ := s.cluster.Info()
	clusterRes := map[string]string{"k8s.cluster.name": name, "k8s.cluster.uid": uid, "observepilot.resource.type": "k8s_cluster",
		"observepilot.resource.id": resource.NewID(resource.ClusterScope(uid), resource.TypeK8sCluster, uid)}
	b := telemetry.NewBuilder(clusterRes, s.start)

	nodes, _ := f.Core().V1().Nodes().Lister().List(labels.Everything())
	ready := 0
	for _, n := range nodes {
		na := telemetry.Attrs("k8s.node.name", n.Name)
		isReady := 0.0
		for _, c := range n.Status.Conditions {
			v := 0.0
			if c.Status == corev1.ConditionTrue {
				v = 1
			}
			b.Gauge("k8s.node.condition", "1", v, telemetry.Attrs("k8s.node.name", n.Name, "condition", string(c.Type)))
			if c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue {
				isReady = 1
			}
		}
		if isReady == 1 {
			ready++
		}
		b.Gauge("k8s.node.ready", "1", isReady, na)
		b.Gauge("k8s.node.cpu.capacity", "{cpu}", n.Status.Capacity.Cpu().AsApproximateFloat64(), na)
		b.Gauge("k8s.node.cpu.allocatable", "{cpu}", n.Status.Allocatable.Cpu().AsApproximateFloat64(), na)
		b.Gauge("k8s.node.memory.capacity", "By", n.Status.Capacity.Memory().AsApproximateFloat64(), na)
		b.Gauge("k8s.node.memory.allocatable", "By", n.Status.Allocatable.Memory().AsApproximateFloat64(), na)
		b.Gauge("k8s.node.pods.capacity", "{pod}", n.Status.Capacity.Pods().AsApproximateFloat64(), na)
	}
	b.Gauge("k8s.cluster.nodes", "{node}", float64(len(nodes)), nil)
	b.Gauge("k8s.cluster.nodes.ready", "{node}", float64(ready), nil)

	nss, _ := f.Core().V1().Namespaces().Lister().List(labels.Everything())
	b.Gauge("k8s.cluster.namespaces", "{namespace}", float64(len(nss)), nil)

	pods, _ := f.Core().V1().Pods().Lister().List(labels.Everything())
	phases := map[string]int{}
	for _, p := range pods {
		phases[string(p.Status.Phase)]++
		pa := telemetry.Attrs("k8s.namespace.name", p.Namespace, "k8s.pod.name", p.Name, "k8s.node.name", p.Spec.NodeName, "k8s.workload", k8sdisc.Owner(p))
		for _, l := range s.metricLabels {
			if v, ok := p.Labels[l]; ok {
				pa["k8s.pod.label."+sanitize(l)] = v
			}
		}
		readyV, scheduled := 0.0, 0.0
		for _, c := range p.Status.Conditions {
			if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
				readyV = 1
			}
			if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionTrue {
				scheduled = 1
			}
		}
		b.Gauge("k8s.pod.phase", "1", phaseValue(p.Status.Phase), pa)
		b.Gauge("k8s.pod.ready", "1", readyV, pa)
		b.Gauge("k8s.pod.scheduled", "1", scheduled, pa)
		var restarts int32
		for _, cs := range p.Status.ContainerStatuses {
			restarts += cs.RestartCount
			ca := copyAttrs(pa)
			ca["k8s.container.name"] = cs.Name
			b.Counter("k8s.container.restarts", "{restart}", float64(cs.RestartCount), ca)
			waiting := ""
			if cs.State.Waiting != nil {
				waiting = cs.State.Waiting.Reason
			}
			state := "unknown"
			switch {
			case cs.State.Running != nil:
				state = "running"
			case cs.State.Waiting != nil:
				state = "waiting"
			case cs.State.Terminated != nil:
				state = "terminated"
			}
			sa := copyAttrs(ca)
			sa["state"], sa["reason"] = state, waiting
			b.Gauge("k8s.container.state", "1", 1, sa)
		}
		b.Counter("k8s.pod.restarts", "{restart}", float64(restarts), pa)
		for _, c := range p.Spec.Containers {
			ca := copyAttrs(pa)
			ca["k8s.container.name"] = c.Name
			if q, ok := c.Resources.Requests[corev1.ResourceCPU]; ok {
				b.Gauge("k8s.container.cpu.request", "{cpu}", q.AsApproximateFloat64(), ca)
			}
			if q, ok := c.Resources.Limits[corev1.ResourceCPU]; ok {
				b.Gauge("k8s.container.cpu.limit", "{cpu}", q.AsApproximateFloat64(), ca)
			}
			if q, ok := c.Resources.Requests[corev1.ResourceMemory]; ok {
				b.Gauge("k8s.container.memory.request", "By", q.AsApproximateFloat64(), ca)
			}
			if q, ok := c.Resources.Limits[corev1.ResourceMemory]; ok {
				b.Gauge("k8s.container.memory.limit", "By", q.AsApproximateFloat64(), ca)
			}
		}
	}
	for ph, n := range phases {
		b.Gauge("k8s.cluster.pods", "{pod}", float64(n), telemetry.Attrs("phase", ph))
	}

	deps, _ := f.Apps().V1().Deployments().Lister().List(labels.Everything())
	b.Gauge("k8s.cluster.deployments", "{deployment}", float64(len(deps)), nil)
	for _, d := range deps {
		a := telemetry.Attrs("k8s.namespace.name", d.Namespace, "k8s.deployment.name", d.Name)
		desired := int32(1)
		if d.Spec.Replicas != nil {
			desired = *d.Spec.Replicas
		}
		b.Gauge("k8s.deployment.desired", "{pod}", float64(desired), a)
		b.Gauge("k8s.deployment.available", "{pod}", float64(d.Status.AvailableReplicas), a)
		b.Gauge("k8s.deployment.ready", "{pod}", float64(d.Status.ReadyReplicas), a)
		b.Gauge("k8s.deployment.updated", "{pod}", float64(d.Status.UpdatedReplicas), a)
		rolledOut := 0.0
		if d.Status.UpdatedReplicas >= desired && d.Status.AvailableReplicas >= desired && d.Status.ObservedGeneration >= d.Generation {
			rolledOut = 1
		}
		b.Gauge("k8s.deployment.rollout_complete", "1", rolledOut, a)
	}
	sts, _ := f.Apps().V1().StatefulSets().Lister().List(labels.Everything())
	for _, st := range sts {
		a := telemetry.Attrs("k8s.namespace.name", st.Namespace, "k8s.statefulset.name", st.Name)
		desired := int32(1)
		if st.Spec.Replicas != nil {
			desired = *st.Spec.Replicas
		}
		b.Gauge("k8s.statefulset.desired", "{pod}", float64(desired), a)
		b.Gauge("k8s.statefulset.ready", "{pod}", float64(st.Status.ReadyReplicas), a)
		b.Gauge("k8s.statefulset.updated", "{pod}", float64(st.Status.UpdatedReplicas), a)
	}
	dss, _ := f.Apps().V1().DaemonSets().Lister().List(labels.Everything())
	for _, ds := range dss {
		a := telemetry.Attrs("k8s.namespace.name", ds.Namespace, "k8s.daemonset.name", ds.Name)
		b.Gauge("k8s.daemonset.desired", "{pod}", float64(ds.Status.DesiredNumberScheduled), a)
		b.Gauge("k8s.daemonset.ready", "{pod}", float64(ds.Status.NumberReady), a)
		b.Gauge("k8s.daemonset.available", "{pod}", float64(ds.Status.NumberAvailable), a)
	}
	jobs, _ := f.Batch().V1().Jobs().Lister().List(labels.Everything())
	failedJobs := 0
	for _, j := range jobs {
		a := telemetry.Attrs("k8s.namespace.name", j.Namespace, "k8s.job.name", j.Name)
		b.Gauge("k8s.job.active", "{pod}", float64(j.Status.Active), a)
		b.Gauge("k8s.job.succeeded", "{pod}", float64(j.Status.Succeeded), a)
		b.Gauge("k8s.job.failed", "{pod}", float64(j.Status.Failed), a)
		if j.Status.Failed > 0 {
			failedJobs++
		}
	}
	b.Gauge("k8s.cluster.jobs.failed", "{job}", float64(failedJobs), nil)
	s.sink.EmitMetrics(ctx, b.Metrics()...)
	return nil
}

func phaseValue(p corev1.PodPhase) float64 {
	switch p {
	case corev1.PodPending:
		return 1
	case corev1.PodRunning:
		return 2
	case corev1.PodSucceeded:
		return 3
	case corev1.PodFailed:
		return 4
	}
	return 5
}

func copyAttrs(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+2)
	for k, v := range m {
		out[k] = v
	}
	return out
}

func sanitize(s string) string { return strings.NewReplacer("/", "_", ".", "_", "-", "_").Replace(s) }

// EventsToLogs converts Kubernetes Event objects into log records.
func EventsToLogs(sink telemetry.Sink, cluster *k8sdisc.Cluster) func(*corev1.Event) {
	started := time.Now()
	return func(ev *corev1.Event) {
		ts := ev.LastTimestamp.Time
		if ts.IsZero() {
			ts = ev.EventTime.Time
		}
		if ts.IsZero() {
			ts = ev.CreationTimestamp.Time
		}
		if ts.Before(started.Add(-time.Hour)) {
			return // skip stale events replayed by the initial list
		}
		uid, name, _ := cluster.Info()
		sev := telemetry.SeverityInfo
		if ev.Type == corev1.EventTypeWarning {
			sev = telemetry.SeverityWarn
		}
		sink.EmitLogs(context.Background(), telemetry.LogRecord{
			Time: ts, ObservedTime: time.Now(), Severity: sev, Body: ev.Message,
			Attributes: map[string]string{
				"k8s.event.reason": ev.Reason, "k8s.event.type": ev.Type, "k8s.event.count": itoa(int(ev.Count)),
				"k8s.object.kind": ev.InvolvedObject.Kind, "k8s.object.name": ev.InvolvedObject.Name,
				"k8s.event.source": ev.Source.Component,
			},
			Resource: map[string]string{
				"k8s.cluster.name": name, "k8s.cluster.uid": uid, "k8s.namespace.name": ev.InvolvedObject.Namespace,
				"log.source": "kubernetes_events", "service.name": "kubernetes-events", "observepilot.resource.type": "k8s_event",
			},
		})
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	p := len(b)
	for i > 0 {
		p--
		b[p] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		p--
		b[p] = '-'
	}
	return string(b[p:])
}
