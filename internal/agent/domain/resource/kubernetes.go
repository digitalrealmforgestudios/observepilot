package resource

// A Kubernetes cluster is a logical resource separate from the hosts that
// run it (AGENTS.md §6.1). Cluster-scoped objects use the cluster UID as scope.

// K8sObject is a generic description of a Kubernetes API object.
type K8sObject struct {
	ClusterUID  string
	ClusterName string
	Kind        Type
	UID         string
	Namespace   string
	Name        string
	Owner       string // workload owning a pod (kind/name)
	Node        string
	State       State
	Labels      map[string]string
	Attrs       map[string]string
}

// ClusterScope returns the stable scope identifier for a cluster.
func ClusterScope(clusterUID string) string { return "k8s:" + clusterUID }

// ToResource converts a Kubernetes object into a resource.
func (o K8sObject) ToResource() Resource {
	scope := ClusterScope(o.ClusterUID)
	name := o.Name
	if o.Namespace != "" {
		name = o.Namespace + "/" + o.Name
	}
	native := o.UID
	if native == "" {
		native = string(o.Kind) + "/" + name
	}
	r := New(scope, o.Kind, native, name)
	r.State = o.State
	if r.State == "" {
		r.State = StateUnknown
	}
	if o.Kind != TypeK8sCluster {
		r.ParentID = NewID(scope, TypeK8sCluster, o.ClusterUID)
	}
	r = r.WithAttr("k8s.cluster.name", o.ClusterName).
		WithAttr("k8s.cluster.uid", o.ClusterUID).
		WithAttr("k8s.namespace.name", o.Namespace).
		WithAttr("k8s.node.name", o.Node).
		WithAttr("k8s.owner", o.Owner)
	switch o.Kind {
	case TypeK8sPod:
		r = r.WithAttr("k8s.pod.name", o.Name).WithAttr("k8s.pod.uid", o.UID)
	case TypeK8sDeployment:
		r = r.WithAttr("k8s.deployment.name", o.Name)
	case TypeK8sStatefulSet:
		r = r.WithAttr("k8s.statefulset.name", o.Name)
	case TypeK8sDaemonSet:
		r = r.WithAttr("k8s.daemonset.name", o.Name)
	case TypeK8sJob:
		r = r.WithAttr("k8s.job.name", o.Name)
	case TypeK8sNode:
		r = r.WithAttr("k8s.node.name", o.Name).WithAttr("k8s.node.uid", o.UID)
	}
	for k, v := range o.Attrs {
		r = r.WithAttr(k, v)
	}
	for k, v := range o.Labels {
		r = r.WithAttr("label."+k, v)
	}
	return r
}
