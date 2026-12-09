package kubernetes

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestDetectLocalNode(t *testing.T) {
	cs := fake.NewSimpleClientset(&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "gravitas"}})
	if n, err := DetectLocalNode(context.Background(), cs, "Gravitas.example.com"); err != nil || n != "gravitas" {
		t.Fatalf("by hostname: %q %v", n, err)
	}
	if n, err := DetectLocalNode(context.Background(), cs, "laptop"); err != nil || n != "" {
		t.Fatalf("non-node host: %q %v", n, err)
	}
	nodes := []corev1.Node{{ObjectMeta: metav1.ObjectMeta{Name: "worker-1"}, Status: corev1.NodeStatus{Addresses: []corev1.NodeAddress{{Type: corev1.NodeInternalIP, Address: "10.0.0.5"}}}}}
	if got := matchNode(nodes, map[string]bool{"10.0.0.5": true}, nil); got != "worker-1" {
		t.Fatalf("by address: %q", got)
	}
}
