package kubernetes

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"k8s.io/client-go/rest"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// KubeletStats collects node / pod / container CPU and memory usage from the
// kubelet Summary API (`/stats/summary`). Requires the `nodes/stats` RBAC
// permission only (no cluster-admin, AGENTS.md §6.5).
type KubeletStats struct {
	sink      telemetry.Sink
	url       string
	tokenFile string
	token     func() string // overrides tokenFile (host mode: kubeconfig credentials)
	client    *http.Client
	cluster   func() (uid, name string)
	start     time.Time
}

// NewKubeletStats creates the collector. url defaults to https://$NODE_IP:10250.
func NewKubeletStats(sink telemetry.Sink, url, tokenFile string, insecure bool, cluster func() (string, string)) *KubeletStats {
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure, MinVersion: tls.VersionTLS12}} //nolint:gosec // kubelet serving certs are frequently self-signed; opt-in
	return &KubeletStats{sink: sink, url: strings.TrimRight(url, "/"), tokenFile: tokenFile, client: &http.Client{Transport: tr, Timeout: 15 * time.Second}, cluster: cluster, start: time.Now()}
}

// NewKubeletStatsFromREST creates the collector for a host-mode agent that
// reaches the local kubelet with its kubeconfig credentials (bearer token or
// client certificate). The kubelet authorizes /stats with nodes/stats.
func NewKubeletStatsFromREST(sink telemetry.Sink, url string, cfg *rest.Config, insecure bool, cluster func() (string, string)) (*KubeletStats, error) {
	tlsCfg, err := rest.TLSConfigFor(cfg)
	if err != nil {
		return nil, err
	}
	if tlsCfg == nil {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	tlsCfg = tlsCfg.Clone()
	tlsCfg.ServerName = ""               // the kubelet serving certificate is not the API server's
	tlsCfg.InsecureSkipVerify = insecure //nolint:gosec // kubelet serving certs are frequently self-signed; opt-in
	tr := &http.Transport{TLSClientConfig: tlsCfg}
	token := func() string {
		if cfg.BearerToken != "" {
			return cfg.BearerToken
		}
		if cfg.BearerTokenFile != "" {
			if b, err := os.ReadFile(cfg.BearerTokenFile); err == nil {
				return strings.TrimSpace(string(b))
			}
		}
		return ""
	}
	return &KubeletStats{sink: sink, url: strings.TrimRight(url, "/"), token: token, client: &http.Client{Transport: tr, Timeout: 15 * time.Second}, cluster: cluster, start: time.Now()}, nil
}

// Name implements MetricCollector.
func (k *KubeletStats) Name() string { return "kubelet" }

type summary struct {
	Node struct {
		NodeName string    `json:"nodeName"`
		CPU      cpuStats  `json:"cpu"`
		Memory   memStats  `json:"memory"`
		Network  *netStats `json:"network"`
		FS       *fsStats  `json:"fs"`
	} `json:"node"`
	Pods []struct {
		PodRef struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
			UID       string `json:"uid"`
		} `json:"podRef"`
		CPU        cpuStats  `json:"cpu"`
		Memory     memStats  `json:"memory"`
		Network    *netStats `json:"network"`
		Containers []struct {
			Name   string   `json:"name"`
			CPU    cpuStats `json:"cpu"`
			Memory memStats `json:"memory"`
		} `json:"containers"`
	} `json:"pods"`
}

type cpuStats struct {
	UsageNanoCores       *uint64 `json:"usageNanoCores"`
	UsageCoreNanoSeconds *uint64 `json:"usageCoreNanoSeconds"`
}
type memStats struct {
	WorkingSetBytes *uint64 `json:"workingSetBytes"`
	UsageBytes      *uint64 `json:"usageBytes"`
	RSSBytes        *uint64 `json:"rssBytes"`
}
type netStats struct {
	RxBytes *uint64 `json:"rxBytes"`
	TxBytes *uint64 `json:"txBytes"`
}
type fsStats struct {
	CapacityBytes *uint64 `json:"capacityBytes"`
	UsedBytes     *uint64 `json:"usedBytes"`
}

// Collect implements MetricCollector.
func (k *KubeletStats) Collect(ctx context.Context) error {
	if k.url == "" {
		return errors.Join(collector.ErrUnavailable, errors.New("kubelet URL not configured (set collectors.kubernetes.kubelet_url or NODE_IP)"))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url+"/stats/summary", nil)
	if err != nil {
		return err
	}
	if k.token != nil {
		if tok := k.token(); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	} else if tok, err := os.ReadFile(k.tokenFile); err == nil {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tok)))
	}
	resp, err := k.client.Do(req)
	if err != nil {
		return errors.Join(collector.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.Join(collector.ErrPermissionDenied, fmt.Errorf("kubelet returned %d; grant nodes/stats", resp.StatusCode))
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("kubelet returned %d: %s", resp.StatusCode, b)
	}
	var s summary
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return err
	}
	uid, cname := k.cluster()
	nodeRes := map[string]string{"k8s.cluster.name": cname, "k8s.node.name": s.Node.NodeName, "observepilot.resource.type": "k8s_node"}
	nb := telemetry.NewBuilder(nodeRes, k.start)
	gauge(nb, "k8s.node.cpu.usage", "{cpu}", nanoCores(s.Node.CPU.UsageNanoCores), nil)
	gaugeU(nb, "k8s.node.memory.working_set", "By", s.Node.Memory.WorkingSetBytes, nil)
	gaugeU(nb, "k8s.node.memory.usage", "By", s.Node.Memory.UsageBytes, nil)
	if s.Node.Network != nil {
		counterU(nb, "k8s.node.network.io", "By", s.Node.Network.RxBytes, telemetry.Attrs("direction", "receive"))
		counterU(nb, "k8s.node.network.io", "By", s.Node.Network.TxBytes, telemetry.Attrs("direction", "transmit"))
	}
	if s.Node.FS != nil {
		gaugeU(nb, "k8s.node.filesystem.capacity", "By", s.Node.FS.CapacityBytes, nil)
		gaugeU(nb, "k8s.node.filesystem.usage", "By", s.Node.FS.UsedBytes, nil)
	}
	metrics := nb.Metrics()
	for _, p := range s.Pods {
		res := map[string]string{
			"k8s.cluster.name": cname, "k8s.node.name": s.Node.NodeName, "k8s.namespace.name": p.PodRef.Namespace,
			"k8s.pod.name": p.PodRef.Name, "k8s.pod.uid": p.PodRef.UID, "observepilot.resource.type": "k8s_pod",
			"observepilot.resource.id": resource.NewID(resource.ClusterScope(uid), resource.TypeK8sPod, p.PodRef.UID),
		}
		pb := telemetry.NewBuilder(res, k.start)
		gauge(pb, "k8s.pod.cpu.usage", "{cpu}", nanoCores(p.CPU.UsageNanoCores), nil)
		gaugeU(pb, "k8s.pod.memory.working_set", "By", p.Memory.WorkingSetBytes, nil)
		if p.Network != nil {
			counterU(pb, "k8s.pod.network.io", "By", p.Network.RxBytes, telemetry.Attrs("direction", "receive"))
			counterU(pb, "k8s.pod.network.io", "By", p.Network.TxBytes, telemetry.Attrs("direction", "transmit"))
		}
		for _, c := range p.Containers {
			ca := telemetry.Attrs("k8s.container.name", c.Name)
			gauge(pb, "k8s.container.cpu.usage", "{cpu}", nanoCores(c.CPU.UsageNanoCores), ca)
			gaugeU(pb, "k8s.container.memory.working_set", "By", c.Memory.WorkingSetBytes, ca)
		}
		metrics = append(metrics, pb.Metrics()...)
	}
	k.sink.EmitMetrics(ctx, metrics...)
	return nil
}

func nanoCores(v *uint64) *float64 {
	if v == nil {
		return nil
	}
	f := float64(*v) / 1e9
	return &f
}

func gauge(b *telemetry.Builder, name, unit string, v *float64, attrs map[string]string) {
	if v != nil {
		b.Gauge(name, unit, *v, attrs)
	}
}

func gaugeU(b *telemetry.Builder, name, unit string, v *uint64, attrs map[string]string) {
	if v != nil {
		b.Gauge(name, unit, float64(*v), attrs)
	}
}

func counterU(b *telemetry.Builder, name, unit string, v *uint64, attrs map[string]string) {
	if v != nil {
		b.Counter(name, unit, float64(*v), attrs)
	}
}
