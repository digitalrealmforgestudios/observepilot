package kubernetes

import (
	"context"
	"net"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// DetectLocalNode finds the Kubernetes node this host is, so a host-mode
// agent can also collect node-level data (kubelet stats, pod log files)
// without a DaemonSet. It tries the given host names, then matches node
// addresses against the local interface addresses. "" means this host is
// not a node of the cluster (e.g. a workstation with a kubeconfig).
func DetectLocalNode(ctx context.Context, cs kubernetes.Interface, hostnames ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tried := map[string]bool{}
	for _, h := range hostnames {
		for _, cand := range []string{strings.ToLower(h), strings.ToLower(strings.SplitN(h, ".", 2)[0])} {
			if cand == "" || tried[cand] {
				continue
			}
			tried[cand] = true
			n, err := cs.CoreV1().Nodes().Get(ctx, cand, metav1.GetOptions{})
			if err == nil {
				return n.Name, nil
			}
			if !apierrors.IsNotFound(err) {
				return "", err
			}
		}
	}
	nodes, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", err
	}
	return matchNode(nodes.Items, localAddresses(), tried), nil
}

func matchNode(nodes []corev1.Node, local map[string]bool, names map[string]bool) string {
	for _, n := range nodes {
		for _, a := range n.Status.Addresses {
			if (a.Type == corev1.NodeHostName && names[strings.ToLower(a.Address)]) || ((a.Type == corev1.NodeInternalIP || a.Type == corev1.NodeExternalIP) && local[a.Address]) {
				return n.Name
			}
		}
	}
	return ""
}

func localAddresses() map[string]bool {
	out := map[string]bool{}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() {
			out[ipn.IP.String()] = true
		}
	}
	return out
}
