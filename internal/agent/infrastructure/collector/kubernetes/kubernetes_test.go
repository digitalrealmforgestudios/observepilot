package kubernetes

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	domres "github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	k8sdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/kubernetes"
)

type sink struct {
	mu   sync.Mutex
	ms   []telemetry.Metric
	logs []telemetry.LogRecord
}

func (s *sink) EmitMetrics(_ context.Context, ms ...telemetry.Metric) {
	s.mu.Lock()
	s.ms = append(s.ms, ms...)
	s.mu.Unlock()
}
func (s *sink) EmitLogs(_ context.Context, ls ...telemetry.LogRecord) {
	s.mu.Lock()
	s.logs = append(s.logs, ls...)
	s.mu.Unlock()
}

func value(ms []telemetry.Metric, name string, attrs map[string]string) (float64, bool) {
	for _, m := range ms {
		if m.Name != name {
			continue
		}
	next:
		for _, p := range m.Points {
			for k, v := range attrs {
				if p.Attributes[k] != v {
					continue next
				}
			}
			return p.Value, true
		}
	}
	return 0, false
}

func fixtures() *fake.Clientset {
	replicas := int32(3)
	ctrl := true
	return fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "cluster-uid-1"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "shop", UID: "ns-shop"}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-a", UID: "node-a-uid"},
			Status: corev1.NodeStatus{
				Capacity:    corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("4"), corev1.ResourceMemory: resource.MustParse("8Gi"), corev1.ResourcePods: resource.MustParse("110")},
				Allocatable: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("3800m"), corev1.ResourceMemory: resource.MustParse("7Gi")},
				Conditions:  []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}, {Type: corev1.NodeMemoryPressure, Status: corev1.ConditionFalse}},
			}},
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop", UID: "dep-web"},
			Spec:   appsv1.DeploymentSpec{Replicas: &replicas},
			Status: appsv1.DeploymentStatus{AvailableReplicas: 2, ReadyReplicas: 2, UpdatedReplicas: 3}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web-7d9f-abcde", Namespace: "shop", UID: "pod-1",
			OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-7d9f", Controller: &ctrl}}},
			Spec: corev1.PodSpec{NodeName: "node-a", Containers: []corev1.Container{{Name: "nginx",
				Resources: corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("250m")}}}}},
			Status: corev1.PodStatus{Phase: corev1.PodRunning,
				Conditions:        []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}, {Type: corev1.PodScheduled, Status: corev1.ConditionTrue}},
				ContainerStatuses: []corev1.ContainerStatus{{Name: "nginx", RestartCount: 4, Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}}},
	)
}

func TestKubernetesDiscoveryAndStateMetrics(t *testing.T) {
	cs := fixtures()
	cluster := k8sdisc.NewCluster(cs, "prod", "", time.Minute)
	disc := k8sdisc.NewDiscovery(cluster)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer cluster.Stop()

	var res []domres.Resource
	var err error
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if res, err = disc.Discover(ctx); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	types := map[domres.Type]int{}
	var pod domres.Resource
	for _, r := range res {
		types[r.Type]++
		if r.Type == domres.TypeK8sPod {
			pod = r
		}
	}
	for _, want := range []domres.Type{domres.TypeK8sCluster, domres.TypeK8sNamespace, domres.TypeK8sNode, domres.TypeK8sDeployment, domres.TypeK8sPod, domres.TypeK8sContainer} {
		if types[want] == 0 {
			t.Errorf("missing %s in discovery: %v", want, types)
		}
	}
	if pod.Attributes["k8s.owner"] != "Deployment/web" || pod.Attributes["k8s.cluster.name"] != "prod" || pod.State != domres.StateRunning {
		t.Fatalf("pod metadata wrong: %+v", pod)
	}

	s := &sink{}
	sc := NewStateCollector(s, cluster, nil)
	if err := sc.Collect(ctx); err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name  string
		attrs map[string]string
		want  float64
	}{
		{"k8s.cluster.nodes", nil, 1},
		{"k8s.cluster.nodes.ready", nil, 1},
		{"k8s.cluster.namespaces", nil, 2},
		{"k8s.node.cpu.allocatable", map[string]string{"k8s.node.name": "node-a"}, 3.8},
		{"k8s.deployment.desired", map[string]string{"k8s.deployment.name": "web"}, 3},
		{"k8s.deployment.available", map[string]string{"k8s.deployment.name": "web"}, 2},
		{"k8s.deployment.rollout_complete", map[string]string{"k8s.deployment.name": "web"}, 0},
		{"k8s.pod.ready", map[string]string{"k8s.pod.name": "web-7d9f-abcde"}, 1},
		{"k8s.container.restarts", map[string]string{"k8s.container.name": "nginx"}, 4},
		{"k8s.container.cpu.request", map[string]string{"k8s.container.name": "nginx"}, 0.25},
	}
	for _, c := range checks {
		got, ok := value(s.ms, c.name, c.attrs)
		if !ok || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s%v = %v (found=%v), want %v", c.name, c.attrs, got, ok, c.want)
		}
	}
}

func TestPodLogAttributesFromPath(t *testing.T) {
	attrs := PodLogAttributes("/var/log/pods", "/var/log/pods/shop_web-7d9f-abcde_pod-1/nginx/4.log", nil, "node-a")
	if attrs["k8s.namespace.name"] != "shop" || attrs["k8s.pod.name"] != "web-7d9f-abcde" || attrs["k8s.pod.uid"] != "pod-1" ||
		attrs["k8s.container.name"] != "nginx" || attrs["k8s.container.restart_count"] != "4" || attrs["k8s.node.name"] != "node-a" {
		t.Fatalf("unexpected attrs %v", attrs)
	}
}
