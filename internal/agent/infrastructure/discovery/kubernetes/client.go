// Package kubernetes implements Kubernetes detection and cluster discovery
// using client-go informers (Watch API) with periodic resync (AGENTS.md §6).
package kubernetes

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
)

// RestConfig resolves a Kubernetes client configuration: explicit kubeconfig,
// in-cluster service account, then $KUBECONFIG / ~/.kube/config.
func RestConfig(kubeconfig string) (*rest.Config, error) {
	if kubeconfig != "" {
		return clientcmd.BuildConfigFromFlags("", kubeconfig)
	}
	if cfg, err := rest.InClusterConfig(); err == nil {
		return cfg, nil
	}
	if env := os.Getenv("KUBECONFIG"); env != "" {
		return clientcmd.BuildConfigFromFlags("", env)
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".kube", "config")
		if _, err := os.Stat(p); err == nil {
			return clientcmd.BuildConfigFromFlags("", p)
		}
	}
	return nil, errors.Join(collector.ErrUnavailable, errors.New("no in-cluster service account or kubeconfig found"))
}

// NewClientset builds a clientset with conservative rate limits.
func NewClientset(kubeconfig string) (*kubernetes.Clientset, *rest.Config, error) {
	cfg, err := RestConfig(kubeconfig)
	if err != nil {
		return nil, nil, err
	}
	cfg.QPS, cfg.Burst = 20, 40
	cfg.UserAgent = "observepilot-agent"
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, nil, err
	}
	return cs, cfg, nil
}

// ClusterUID returns the UID of the kube-system namespace, a stable cluster identifier.
func ClusterUID(ctx context.Context, cs kubernetes.Interface) (string, error) {
	ns, err := cs.CoreV1().Namespaces().Get(ctx, "kube-system", metav1GetOptions)
	if err != nil {
		return "", err
	}
	return string(ns.UID), nil
}
