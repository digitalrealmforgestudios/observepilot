package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

var metav1GetOptions = metav1.GetOptions{}

// Cluster watches cluster objects through shared informers. In node mode
// only pods scheduled on the local node are watched.
type Cluster struct {
	cs          kubernetes.Interface
	clusterName string
	nodeName    string // non-empty in node mode
	resync      time.Duration

	mu       sync.RWMutex
	uid      string
	version  string
	factory  informers.SharedInformerFactory
	started  bool
	synced   bool
	cancel   context.CancelFunc
	triggers []func(string)
	lastErr  error
	onEvent  func(*corev1.Event)
}

// NewCluster creates the watcher. nodeName restricts pod watching to one node (node mode).
func NewCluster(cs kubernetes.Interface, clusterName, nodeName string, resync time.Duration) *Cluster {
	if resync <= 0 {
		resync = time.Minute
	}
	return &Cluster{cs: cs, clusterName: clusterName, nodeName: nodeName, resync: resync}
}

// OnEvent registers a callback for Kubernetes Event objects (cluster mode).
func (c *Cluster) OnEvent(fn func(*corev1.Event)) {
	c.mu.Lock()
	c.onEvent = fn
	c.mu.Unlock()
}

// Start starts informers. It returns quickly; caches sync in the background.
func (c *Cluster) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()

	vctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sv, err := c.cs.Discovery().ServerVersion()
	if err != nil {
		return errors.Join(collector.ErrUnavailable, err)
	}
	uid, err := ClusterUID(vctx, c.cs)
	if err != nil {
		if apierrors.IsForbidden(err) {
			uid = "unknown"
		} else {
			return err
		}
	}
	name := c.clusterName
	if name == "" {
		name = "kubernetes"
	}

	ictx, icancel := context.WithCancel(context.WithoutCancel(ctx))

	handler := cache.ResourceEventHandlerFuncs{
		AddFunc:    func(any) { c.fire("k8s:add") },
		UpdateFunc: func(o, n any) { c.fireUpdate(o, n) },
		DeleteFunc: func(any) { c.fire("k8s:delete") },
	}
	if c.nodeName != "" {
		podInf := informers.NewSharedInformerFactoryWithOptions(c.cs, c.resync,
			informers.WithTweakListOptions(func(o *metav1.ListOptions) { o.FieldSelector = "spec.nodeName=" + c.nodeName }))
		_, _ = podInf.Core().V1().Pods().Informer().AddEventHandler(handler)
		podInf.Start(ictx.Done())
		c.mu.Lock()
		c.factory = podInf
		c.mu.Unlock()
	} else {
		f := informers.NewSharedInformerFactory(c.cs, c.resync)
		for _, inf := range []cache.SharedIndexInformer{
			f.Core().V1().Namespaces().Informer(), f.Core().V1().Nodes().Informer(), f.Core().V1().Pods().Informer(),
			f.Apps().V1().Deployments().Informer(), f.Apps().V1().StatefulSets().Informer(),
			f.Apps().V1().DaemonSets().Informer(), f.Batch().V1().Jobs().Informer(),
		} {
			_, _ = inf.AddEventHandler(handler)
		}
		evInf := f.Core().V1().Events().Informer()
		_, _ = evInf.AddEventHandler(cache.ResourceEventHandlerFuncs{
			AddFunc: func(o any) {
				if ev, ok := o.(*corev1.Event); ok {
					c.mu.RLock()
					fn := c.onEvent
					c.mu.RUnlock()
					if fn != nil {
						fn(ev)
					}
				}
			},
		})
		f.Start(ictx.Done())
		c.mu.Lock()
		c.factory = f
		c.mu.Unlock()
	}

	c.mu.Lock()
	c.uid, c.version, c.started, c.cancel, c.lastErr = uid, sv.GitVersion, true, icancel, nil
	c.clusterName = name
	c.mu.Unlock()

	go func() {
		sctx, cancel := context.WithTimeout(ictx, 2*time.Minute)
		defer cancel()
		c.mu.RLock()
		fac := c.factory
		c.mu.RUnlock()
		res := fac.WaitForCacheSync(sctx.Done())
		ok := true
		for t, synced := range res {
			if !synced {
				ok = false
				c.mu.Lock()
				c.lastErr = fmt.Errorf("informer for %v did not sync (check RBAC)", t)
				c.mu.Unlock()
			}
		}
		c.mu.Lock()
		c.synced = ok
		c.mu.Unlock()
		c.fire("k8s:synced")
	}()
	return nil
}

// Stop stops informers.
func (c *Cluster) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	c.started, c.synced = false, false
}

// Info returns cluster identity.
func (c *Cluster) Info() (uid, name, version string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.uid, c.clusterName, c.version
}

// Factory returns the informer factory (nil before Start).
func (c *Cluster) Factory() informers.SharedInformerFactory {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.factory
}

// NodeMode reports whether the watcher is restricted to a node.
func (c *Cluster) NodeMode() bool { return c.nodeName != "" }

// Err returns the last sync error.
func (c *Cluster) Err() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastErr
}

func (c *Cluster) addTrigger(fn func(string)) {
	c.mu.Lock()
	c.triggers = append(c.triggers, fn)
	c.mu.Unlock()
}

func (c *Cluster) fire(reason string) {
	c.mu.RLock()
	ts := append([]func(string){}, c.triggers...)
	c.mu.RUnlock()
	for _, t := range ts {
		t(reason)
	}
}

func (c *Cluster) fireUpdate(o, n any) {
	// Ignore resync updates where nothing changed.
	om, ok1 := o.(metav1.Object)
	nm, ok2 := n.(metav1.Object)
	if ok1 && ok2 && om.GetResourceVersion() == nm.GetResourceVersion() {
		return
	}
	c.fire("k8s:update")
}

// Discovery adapts Cluster to the Discovery interface.
type Discovery struct {
	cluster *Cluster
}

// NewDiscovery creates the Kubernetes discovery module.
func NewDiscovery(c *Cluster) *Discovery { return &Discovery{cluster: c} }

// Name implements Discovery.
func (d *Discovery) Name() string { return "kubernetes" }

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	c := d.cluster
	if err := c.Start(ctx); err != nil {
		return nil, err
	}
	c.mu.RLock()
	synced, f := c.synced, c.factory
	c.mu.RUnlock()
	if !synced || f == nil {
		return nil, errors.New("kubernetes caches not yet synced")
	}
	uid, name, version := c.Info()
	base := resource.K8sObject{ClusterUID: uid, ClusterName: name}
	var out []resource.Resource

	if !c.NodeMode() {
		cl := base
		cl.Kind, cl.UID, cl.Name, cl.State = resource.TypeK8sCluster, uid, name, resource.StateRunning
		cl.Attrs = map[string]string{"k8s.version": version}
		out = append(out, cl.ToResource())

		nss, _ := f.Core().V1().Namespaces().Lister().List(labels.Everything())
		for _, ns := range nss {
			o := base
			o.Kind, o.UID, o.Name, o.Labels = resource.TypeK8sNamespace, string(ns.UID), ns.Name, nil
			o.State = resource.StateActive
			if ns.Status.Phase == corev1.NamespaceTerminating {
				o.State = resource.StatePending
			}
			out = append(out, o.ToResource())
		}
		nodes, _ := f.Core().V1().Nodes().Lister().List(labels.Everything())
		for _, n := range nodes {
			out = append(out, NodeObject(base, n).ToResource())
		}
		deps, _ := f.Apps().V1().Deployments().Lister().List(labels.Everything())
		for _, dpl := range deps {
			out = append(out, workload(base, resource.TypeK8sDeployment, dpl.ObjectMeta, deploymentState(dpl), map[string]string{
				"k8s.replicas.desired": i32(dpl.Spec.Replicas), "k8s.replicas.available": strconv.Itoa(int(dpl.Status.AvailableReplicas)),
				"k8s.replicas.ready": strconv.Itoa(int(dpl.Status.ReadyReplicas)), "k8s.replicas.updated": strconv.Itoa(int(dpl.Status.UpdatedReplicas)),
			}).ToResource())
		}
		sts, _ := f.Apps().V1().StatefulSets().Lister().List(labels.Everything())
		for _, s := range sts {
			st := resource.StateReady
			if s.Status.ReadyReplicas < derefOne(s.Spec.Replicas) {
				st = resource.StateNotReady
			}
			out = append(out, workload(base, resource.TypeK8sStatefulSet, s.ObjectMeta, st, map[string]string{
				"k8s.replicas.desired": i32(s.Spec.Replicas), "k8s.replicas.ready": strconv.Itoa(int(s.Status.ReadyReplicas)),
			}).ToResource())
		}
		dss, _ := f.Apps().V1().DaemonSets().Lister().List(labels.Everything())
		for _, ds := range dss {
			st := resource.StateReady
			if ds.Status.NumberReady < ds.Status.DesiredNumberScheduled {
				st = resource.StateNotReady
			}
			out = append(out, workload(base, resource.TypeK8sDaemonSet, ds.ObjectMeta, st, map[string]string{
				"k8s.daemonset.desired": strconv.Itoa(int(ds.Status.DesiredNumberScheduled)), "k8s.daemonset.ready": strconv.Itoa(int(ds.Status.NumberReady)),
			}).ToResource())
		}
		jobs, _ := f.Batch().V1().Jobs().Lister().List(labels.Everything())
		for _, j := range jobs {
			out = append(out, workload(base, resource.TypeK8sJob, j.ObjectMeta, jobState(j), map[string]string{
				"k8s.job.succeeded": strconv.Itoa(int(j.Status.Succeeded)), "k8s.job.failed": strconv.Itoa(int(j.Status.Failed)),
				"k8s.job.active": strconv.Itoa(int(j.Status.Active)),
			}).ToResource())
		}
	}

	pods, _ := f.Core().V1().Pods().Lister().List(labels.Everything())
	for _, p := range pods {
		po := PodObject(base, p)
		out = append(out, po.ToResource())
		podID := resource.NewID(resource.ClusterScope(uid), resource.TypeK8sPod, string(p.UID))
		for _, cs := range append(append([]corev1.ContainerStatus{}, p.Status.InitContainerStatuses...), p.Status.ContainerStatuses...) {
			co := base
			co.Kind, co.UID, co.Namespace, co.Name, co.Node = resource.TypeK8sContainer, string(p.UID)+"/"+cs.Name, p.Namespace, p.Name+"/"+cs.Name, p.Spec.NodeName
			co.State = containerState(cs)
			co.Attrs = map[string]string{
				"k8s.container.name": cs.Name, "k8s.pod.name": p.Name, "container.id": cs.ContainerID,
				"container.image.name": cs.Image, "k8s.container.restart_count": strconv.Itoa(int(cs.RestartCount)),
				"k8s.container.ready": strconv.FormatBool(cs.Ready),
			}
			r := co.ToResource()
			r.ParentID = podID
			out = append(out, r)
		}
	}
	return out, nil
}

// Watch implements WatchableDiscovery by forwarding informer notifications.
func (d *Discovery) Watch(ctx context.Context, trigger func(reason string)) error {
	if err := d.cluster.Start(ctx); err != nil {
		return err
	}
	d.cluster.addTrigger(trigger)
	<-ctx.Done()
	return nil
}

// Capabilities implements CapabilityReporter.
func (d *Discovery) Capabilities(context.Context) []collector.Capability {
	uid, name, version := d.cluster.Info()
	c := collector.Capability{Name: "kubernetes", Status: contract.CapabilitySupported, Detail: fmt.Sprintf("cluster %s (%s) uid=%s", name, version, uid)}
	if err := d.cluster.Err(); err != nil {
		c.Status, c.Detail = contract.CapabilityPermissionDenied, err.Error()
	}
	if uid == "" {
		c.Status, c.Detail = contract.CapabilityUnavailable, "Kubernetes API not reachable"
	}
	return []collector.Capability{c}
}

// NodeObject converts a node.
func NodeObject(base resource.K8sObject, n *corev1.Node) resource.K8sObject {
	o := base
	o.Kind, o.UID, o.Name = resource.TypeK8sNode, string(n.UID), n.Name
	o.State = resource.StateNotReady
	attrs := map[string]string{
		"k8s.node.kubelet_version": n.Status.NodeInfo.KubeletVersion, "k8s.node.os_image": n.Status.NodeInfo.OSImage,
		"k8s.node.container_runtime": n.Status.NodeInfo.ContainerRuntimeVersion, "k8s.node.kernel": n.Status.NodeInfo.KernelVersion,
		"k8s.node.cpu.capacity": n.Status.Capacity.Cpu().String(), "k8s.node.cpu.allocatable": n.Status.Allocatable.Cpu().String(),
		"k8s.node.memory.capacity": n.Status.Capacity.Memory().String(), "k8s.node.memory.allocatable": n.Status.Allocatable.Memory().String(),
		"k8s.node.unschedulable": strconv.FormatBool(n.Spec.Unschedulable),
	}
	var pressures []string
	for _, cond := range n.Status.Conditions {
		if cond.Type == corev1.NodeReady && cond.Status == corev1.ConditionTrue {
			o.State = resource.StateReady
		}
		if cond.Type != corev1.NodeReady && cond.Status == corev1.ConditionTrue {
			pressures = append(pressures, string(cond.Type))
		}
	}
	attrs["k8s.node.pressure"] = strings.Join(pressures, ",")
	for _, a := range n.Status.Addresses {
		if a.Type == corev1.NodeInternalIP {
			attrs["k8s.node.internal_ip"] = a.Address
		}
	}
	if _, ok := n.Labels["node-role.kubernetes.io/control-plane"]; ok {
		attrs["k8s.node.role"] = "control-plane"
	} else {
		attrs["k8s.node.role"] = "worker"
	}
	o.Attrs = attrs
	return o
}

// PodObject converts a pod.
func PodObject(base resource.K8sObject, p *corev1.Pod) resource.K8sObject {
	o := base
	o.Kind, o.UID, o.Namespace, o.Name, o.Node = resource.TypeK8sPod, string(p.UID), p.Namespace, p.Name, p.Spec.NodeName
	o.Owner = Owner(p)
	o.Labels = p.Labels
	switch p.Status.Phase {
	case corev1.PodRunning:
		o.State = resource.StateRunning
		if !podReady(p) {
			o.State = resource.StateNotReady
		}
	case corev1.PodPending:
		o.State = resource.StatePending
	case corev1.PodSucceeded:
		o.State = resource.StateStopped
	case corev1.PodFailed:
		o.State = resource.StateFailed
	default:
		o.State = resource.StateUnknown
	}
	restarts := 0
	for _, cs := range p.Status.ContainerStatuses {
		restarts += int(cs.RestartCount)
	}
	o.Attrs = map[string]string{
		"k8s.pod.phase": string(p.Status.Phase), "k8s.pod.ip": p.Status.PodIP, "k8s.pod.qos": string(p.Status.QOSClass),
		"k8s.pod.restarts": strconv.Itoa(restarts), "k8s.pod.ready": strconv.FormatBool(podReady(p)),
		"k8s.pod.scheduled": strconv.FormatBool(podScheduled(p)), "k8s.pod.reason": p.Status.Reason,
	}
	return o
}

// Owner returns the top-level workload owner ("Deployment/name" when owned
// through a ReplicaSet with the standard hash suffix).
func Owner(p *corev1.Pod) string {
	for _, ref := range p.OwnerReferences {
		if ref.Controller == nil || !*ref.Controller {
			continue
		}
		if ref.Kind == "ReplicaSet" {
			if i := strings.LastIndex(ref.Name, "-"); i > 0 {
				return "Deployment/" + ref.Name[:i]
			}
		}
		return ref.Kind + "/" + ref.Name
	}
	return ""
}

func workload(base resource.K8sObject, kind resource.Type, m metav1.ObjectMeta, st resource.State, attrs map[string]string) resource.K8sObject {
	o := base
	o.Kind, o.UID, o.Namespace, o.Name, o.State, o.Attrs = kind, string(m.UID), m.Namespace, m.Name, st, attrs
	return o
}

func deploymentState(d *appsv1.Deployment) resource.State {
	if d.Status.AvailableReplicas >= derefOne(d.Spec.Replicas) && d.Status.UpdatedReplicas >= derefOne(d.Spec.Replicas) {
		return resource.StateReady
	}
	for _, c := range d.Status.Conditions {
		if c.Type == appsv1.DeploymentProgressing && c.Status == corev1.ConditionFalse {
			return resource.StateFailed
		}
	}
	return resource.StateNotReady
}

func jobState(j *batchv1.Job) resource.State {
	for _, c := range j.Status.Conditions {
		if c.Status != corev1.ConditionTrue {
			continue
		}
		switch c.Type {
		case batchv1.JobComplete:
			return resource.StateStopped
		case batchv1.JobFailed:
			return resource.StateFailed
		}
	}
	if j.Status.Active > 0 {
		return resource.StateRunning
	}
	return resource.StatePending
}

func containerState(cs corev1.ContainerStatus) resource.State {
	switch {
	case cs.State.Running != nil:
		if cs.Ready {
			return resource.StateRunning
		}
		return resource.StateNotReady
	case cs.State.Waiting != nil:
		if cs.State.Waiting.Reason == "CrashLoopBackOff" || cs.State.Waiting.Reason == "ImagePullBackOff" || cs.State.Waiting.Reason == "ErrImagePull" {
			return resource.StateFailed
		}
		return resource.StatePending
	case cs.State.Terminated != nil:
		if cs.State.Terminated.ExitCode != 0 {
			return resource.StateFailed
		}
		return resource.StateStopped
	}
	return resource.StateUnknown
}

func podReady(p *corev1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

func podScheduled(p *corev1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodScheduled {
			return c.Status == corev1.ConditionTrue
		}
	}
	return p.Spec.NodeName != ""
}

func derefOne(p *int32) int32 {
	if p == nil {
		return 1
	}
	return *p
}

func i32(p *int32) string { return strconv.Itoa(int(derefOne(p))) }
