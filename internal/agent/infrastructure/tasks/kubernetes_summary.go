package tasks

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// maxLabels bounds the labels returned per object in k8s.list.
const maxLabels = 24

// summarizeObject builds the k8s.list row of one object: common metadata
// plus kind-specific columns (similar to `kubectl get -o wide`).
func summarizeObject(kind string, o *unstructured.Unstructured) contract.K8sObjectSummary {
	s := contract.K8sObjectSummary{
		Kind: kind, APIVersion: o.GetAPIVersion(), Namespace: o.GetNamespace(), Name: o.GetName(),
		Created: o.GetCreationTimestamp().Format(time.RFC3339), Owner: owner(o), Labels: limitLabels(o.GetLabels()),
	}
	if ts := o.GetCreationTimestamp(); ts.IsZero() {
		s.Created = ""
	}
	f := fields{o.Object}
	x := map[string]string{}
	set := func(k, v string) {
		if v != "" {
			x[k] = v
		}
	}
	switch o.GetKind() {
	case "Pod":
		s.Node = f.str("spec", "nodeName")
		ready, total, restarts, reason := podContainers(f)
		s.Ready = fmt.Sprintf("%d/%d", ready, total)
		s.Restarts = restarts
		s.Status = f.str("status", "phase")
		if reason != "" {
			s.Status = reason
		}
		if o.GetDeletionTimestamp() != nil {
			s.Status = "Terminating"
		}
		set("ip", f.str("status", "podIP"))
		set("qos", f.str("status", "qosClass"))
		set("images", strings.Join(images(f.slice("spec", "containers")), ", "))
		set("containers", strings.Join(names(f.slice("spec", "containers")), ", "))
	case "Deployment":
		s.Ready = fmt.Sprintf("%d/%d", f.i64("status", "readyReplicas"), f.i64("spec", "replicas"))
		s.Status = rolloutStatus(f)
		set("up_to_date", strconv.FormatInt(f.i64("status", "updatedReplicas"), 10))
		set("available", strconv.FormatInt(f.i64("status", "availableReplicas"), 10))
		set("replicas", strconv.FormatInt(f.i64("spec", "replicas"), 10))
		set("strategy", f.str("spec", "strategy", "type"))
		set("images", strings.Join(images(f.slice("spec", "template", "spec", "containers")), ", "))
		set("selector", selector(f.strMap("spec", "selector", "matchLabels")))
	case "StatefulSet":
		s.Ready = fmt.Sprintf("%d/%d", f.i64("status", "readyReplicas"), f.i64("spec", "replicas"))
		s.Status = s.Ready + " ready"
		set("replicas", strconv.FormatInt(f.i64("spec", "replicas"), 10))
		set("service", f.str("spec", "serviceName"))
		set("images", strings.Join(images(f.slice("spec", "template", "spec", "containers")), ", "))
	case "DaemonSet":
		s.Ready = fmt.Sprintf("%d/%d", f.i64("status", "numberReady"), f.i64("status", "desiredNumberScheduled"))
		s.Status = s.Ready + " ready"
		set("desired", strconv.FormatInt(f.i64("status", "desiredNumberScheduled"), 10))
		set("current", strconv.FormatInt(f.i64("status", "currentNumberScheduled"), 10))
		set("up_to_date", strconv.FormatInt(f.i64("status", "updatedNumberScheduled"), 10))
		set("available", strconv.FormatInt(f.i64("status", "numberAvailable"), 10))
		set("node_selector", selector(f.strMap("spec", "template", "spec", "nodeSelector")))
		set("images", strings.Join(images(f.slice("spec", "template", "spec", "containers")), ", "))
	case "ReplicaSet":
		s.Ready = fmt.Sprintf("%d/%d", f.i64("status", "readyReplicas"), f.i64("spec", "replicas"))
		s.Status = s.Ready + " ready"
		set("replicas", strconv.FormatInt(f.i64("spec", "replicas"), 10))
		set("images", strings.Join(images(f.slice("spec", "template", "spec", "containers")), ", "))
	case "Job":
		completions := f.i64("spec", "completions")
		s.Ready = fmt.Sprintf("%d/%d", f.i64("status", "succeeded"), completions)
		s.Status = jobStatus(f)
		set("active", strconv.FormatInt(f.i64("status", "active"), 10))
		set("failed", strconv.FormatInt(f.i64("status", "failed"), 10))
		if st, ok := parseTime(f.str("status", "startTime")); ok {
			end := time.Now()
			if ct, ok := parseTime(f.str("status", "completionTime")); ok {
				end = ct
			}
			set("duration", end.Sub(st).Round(time.Second).String())
		}
		set("images", strings.Join(images(f.slice("spec", "template", "spec", "containers")), ", "))
	case "CronJob":
		suspended := f.boolean("spec", "suspend")
		s.Status = "Active"
		if suspended {
			s.Status = "Suspended"
		}
		set("schedule", f.str("spec", "schedule"))
		set("suspend", strconv.FormatBool(suspended))
		set("active", strconv.Itoa(len(f.slice("status", "active"))))
		set("last_schedule", f.str("status", "lastScheduleTime"))
		set("last_success", f.str("status", "lastSuccessfulTime"))
		set("timezone", f.str("spec", "timeZone"))
	case "Service":
		s.Status = f.str("spec", "type")
		set("type", f.str("spec", "type"))
		set("cluster_ip", f.str("spec", "clusterIP"))
		set("external_ip", externalIPs(f))
		set("ports", servicePorts(f.slice("spec", "ports")))
		set("selector", selector(f.strMap("spec", "selector")))
	case "Ingress":
		set("class", f.str("spec", "ingressClassName"))
		var hosts []string
		for _, r := range f.slice("spec", "rules") {
			if h, ok := r.(map[string]any)["host"].(string); ok {
				hosts = append(hosts, h)
			}
		}
		set("hosts", strings.Join(hosts, ", "))
		set("address", lbAddresses(f.slice("status", "loadBalancer", "ingress")))
		if len(f.slice("spec", "tls")) > 0 {
			set("tls", "true")
		}
	case "ConfigMap":
		data, _, _ := unstructured.NestedMap(o.Object, "data")
		bin, _, _ := unstructured.NestedMap(o.Object, "binaryData")
		s.Keys = len(data) + len(bin)
		keys := make([]string, 0, len(data)+len(bin))
		for k := range data {
			keys = append(keys, k)
		}
		for k := range bin {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		set("keys", strings.Join(keys, ", "))
		if f.boolean("immutable") {
			set("immutable", "true")
		}
	case "Secret":
		data, _, _ := unstructured.NestedMap(o.Object, "data")
		s.Keys = len(data)
		s.Status = f.str("type")
		keys := make([]string, 0, len(data))
		for k := range data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		set("type", f.str("type"))
		set("keys", strings.Join(keys, ", "))
		if f.boolean("immutable") {
			set("immutable", "true")
		}
	case "PersistentVolumeClaim":
		s.Status = f.str("status", "phase")
		set("volume", f.str("spec", "volumeName"))
		set("capacity", f.str("status", "capacity", "storage"))
		set("requested", f.str("spec", "resources", "requests", "storage"))
		set("access_modes", strings.Join(f.strSlice("spec", "accessModes"), ","))
		set("storage_class", f.str("spec", "storageClassName"))
	case "PersistentVolume":
		s.Status = f.str("status", "phase")
		set("capacity", f.str("spec", "capacity", "storage"))
		set("access_modes", strings.Join(f.strSlice("spec", "accessModes"), ","))
		set("reclaim_policy", f.str("spec", "persistentVolumeReclaimPolicy"))
		if ns, n := f.str("spec", "claimRef", "namespace"), f.str("spec", "claimRef", "name"); n != "" {
			set("claim", ns+"/"+n)
		}
		set("storage_class", f.str("spec", "storageClassName"))
	case "Node":
		s.Status = nodeStatus(f)
		set("roles", nodeRoles(o.GetLabels()))
		set("version", f.str("status", "nodeInfo", "kubeletVersion"))
		set("internal_ip", nodeAddress(f, "InternalIP"))
		set("external_ip", nodeAddress(f, "ExternalIP"))
		set("os_image", f.str("status", "nodeInfo", "osImage"))
		set("kernel", f.str("status", "nodeInfo", "kernelVersion"))
		set("container_runtime", f.str("status", "nodeInfo", "containerRuntimeVersion"))
		set("cpu", f.str("status", "capacity", "cpu"))
		set("memory", f.str("status", "capacity", "memory"))
		set("pods", f.str("status", "capacity", "pods"))
		set("arch", f.str("status", "nodeInfo", "architecture"))
		if n := len(f.slice("spec", "taints")); n > 0 {
			set("taints", strconv.Itoa(n))
		}
	case "Namespace":
		s.Status = f.str("status", "phase")
	case "Event":
		s.Status = f.str("type")
		set("type", f.str("type"))
		set("reason", f.str("reason"))
		set("object", f.str("involvedObject", "kind")+"/"+f.str("involvedObject", "name"))
		set("message", f.str("message"))
		set("count", strconv.FormatInt(f.i64("count"), 10))
		last := f.str("lastTimestamp")
		if last == "" {
			last = f.str("eventTime")
		}
		set("last_seen", last)
		set("source", f.str("source", "component"))
	case "HorizontalPodAutoscaler":
		set("reference", f.str("spec", "scaleTargetRef", "kind")+"/"+f.str("spec", "scaleTargetRef", "name"))
		set("min", strconv.FormatInt(f.i64("spec", "minReplicas"), 10))
		set("max", strconv.FormatInt(f.i64("spec", "maxReplicas"), 10))
		set("replicas", strconv.FormatInt(f.i64("status", "currentReplicas"), 10))
		s.Ready = fmt.Sprintf("%d/%d", f.i64("status", "currentReplicas"), f.i64("status", "desiredReplicas"))
	case "NetworkPolicy":
		set("pod_selector", selector(f.strMap("spec", "podSelector", "matchLabels")))
		set("policy_types", strings.Join(f.strSlice("spec", "policyTypes"), ","))
	case "StorageClass":
		set("provisioner", f.str("provisioner"))
		set("reclaim_policy", f.str("reclaimPolicy"))
		set("binding_mode", f.str("volumeBindingMode"))
		if o.GetAnnotations()["storageclass.kubernetes.io/is-default-class"] == "true" {
			set("default", "true")
		}
	case "Role", "ClusterRole":
		set("rules", strconv.Itoa(len(f.slice("rules"))))
	case "RoleBinding", "ClusterRoleBinding":
		set("role", f.str("roleRef", "kind")+"/"+f.str("roleRef", "name"))
		var subj []string
		for _, sj := range f.slice("subjects") {
			if m, ok := sj.(map[string]any); ok {
				subj = append(subj, fmt.Sprint(m["kind"], "/", m["name"]))
			}
		}
		set("subjects", strings.Join(subj, ", "))
	case "PodDisruptionBudget":
		set("min_available", fmt.Sprint(f.any("spec", "minAvailable")))
		set("max_unavailable", fmt.Sprint(f.any("spec", "maxUnavailable")))
		set("allowed_disruptions", strconv.FormatInt(f.i64("status", "disruptionsAllowed"), 10))
	case "ServiceAccount":
		set("secrets", strconv.Itoa(len(f.slice("secrets"))))
	case "Endpoints":
		n := 0
		for _, sub := range f.slice("subsets") {
			if m, ok := sub.(map[string]any); ok {
				if a, ok := m["addresses"].([]any); ok {
					n += len(a)
				}
			}
		}
		set("addresses", strconv.Itoa(n))
	default:
		// Generic: CRDs and other kinds often expose status.phase or a Ready condition.
		if ph := f.str("status", "phase"); ph != "" {
			s.Status = ph
		} else if c := readyCondition(f); c != "" {
			s.Status = c
		}
	}
	for k, v := range x {
		if len(v) > 1024 {
			x[k] = v[:1024] + "…"
		}
	}
	if len(x) > 0 {
		s.Extra = x
	}
	return s
}

// fields is a typed accessor over an unstructured object.
type fields struct{ m map[string]any }

func (f fields) str(p ...string) string {
	v, _, _ := unstructured.NestedFieldNoCopy(f.m, p...)
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func (f fields) any(p ...string) any {
	v, _, _ := unstructured.NestedFieldNoCopy(f.m, p...)
	if v == nil {
		return "—"
	}
	return v
}

func (f fields) i64(p ...string) int64 {
	v, _, _ := unstructured.NestedFieldNoCopy(f.m, p...)
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case int32:
		return int64(t)
	case float64:
		return int64(t)
	}
	return 0
}

func (f fields) boolean(p ...string) bool {
	v, _, _ := unstructured.NestedBool(f.m, p...)
	return v
}

func (f fields) slice(p ...string) []any {
	v, _, _ := unstructured.NestedSlice(f.m, p...)
	return v
}

func (f fields) strSlice(p ...string) []string {
	v, _, _ := unstructured.NestedStringSlice(f.m, p...)
	return v
}

func (f fields) strMap(p ...string) map[string]string {
	v, _, _ := unstructured.NestedStringMap(f.m, p...)
	return v
}

func owner(o *unstructured.Unstructured) string {
	for _, r := range o.GetOwnerReferences() {
		if r.Controller != nil && *r.Controller {
			return r.Kind + "/" + r.Name
		}
	}
	if refs := o.GetOwnerReferences(); len(refs) > 0 {
		return refs[0].Kind + "/" + refs[0].Name
	}
	return ""
}

func limitLabels(l map[string]string) map[string]string {
	if len(l) <= maxLabels {
		return l
	}
	keys := make([]string, 0, len(l))
	for k := range l {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]string, maxLabels)
	for _, k := range keys[:maxLabels] {
		out[k] = l[k]
	}
	return out
}

// podContainers returns ready / total containers, restarts and a
// kubectl-like status reason (CrashLoopBackOff, ImagePullBackOff, OOMKilled…).
func podContainers(f fields) (ready, total int, restarts int64, reason string) {
	total = len(f.slice("spec", "containers"))
	for _, init := range f.slice("status", "initContainerStatuses") {
		m, _ := init.(map[string]any)
		st := fields{m}
		if r := st.str("state", "waiting", "reason"); r != "" && r != "PodInitializing" {
			reason = "Init:" + r
		} else if r := st.str("state", "terminated", "reason"); r != "" && r != "Completed" {
			reason = "Init:" + r
		}
		restarts += st.i64("restartCount")
	}
	for _, cs := range f.slice("status", "containerStatuses") {
		m, _ := cs.(map[string]any)
		st := fields{m}
		if st.boolean("ready") {
			ready++
		}
		restarts += st.i64("restartCount")
		if reason == "" {
			if r := st.str("state", "waiting", "reason"); r != "" && r != "ContainerCreating" {
				reason = r
			} else if r := st.str("state", "terminated", "reason"); r != "" && f.str("status", "phase") == "Running" {
				reason = r
			}
		}
	}
	return ready, total, restarts, reason
}

func images(containers []any) []string {
	var out []string
	for _, c := range containers {
		if m, ok := c.(map[string]any); ok {
			if img, ok := m["image"].(string); ok {
				out = append(out, img)
			}
		}
	}
	return out
}

func names(containers []any) []string {
	var out []string
	for _, c := range containers {
		if m, ok := c.(map[string]any); ok {
			if n, ok := m["name"].(string); ok {
				out = append(out, n)
			}
		}
	}
	return out
}

func selector(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	parts := make([]string, 0, len(m))
	for k, v := range m {
		parts = append(parts, k+"="+v)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func rolloutStatus(f fields) string {
	for _, c := range f.slice("status", "conditions") {
		m, _ := c.(map[string]any)
		if m["type"] == "Progressing" && m["reason"] == "ProgressDeadlineExceeded" {
			return "Rollout stalled"
		}
	}
	want := f.i64("spec", "replicas")
	if f.i64("status", "updatedReplicas") < want || f.i64("status", "availableReplicas") < want {
		if f.i64("status", "availableReplicas") == 0 && want > 0 {
			return "Unavailable"
		}
		return "Progressing"
	}
	if want == 0 {
		return "Scaled to 0"
	}
	return "Available"
}

func jobStatus(f fields) string {
	for _, c := range f.slice("status", "conditions") {
		m, _ := c.(map[string]any)
		if m["status"] != "True" {
			continue
		}
		switch m["type"] {
		case "Complete":
			return "Complete"
		case "Failed":
			return "Failed"
		case "Suspended":
			return "Suspended"
		}
	}
	if f.i64("status", "active") > 0 {
		return "Running"
	}
	return "Pending"
}

func externalIPs(f fields) string {
	ips := f.strSlice("spec", "externalIPs")
	if lb := lbAddresses(f.slice("status", "loadBalancer", "ingress")); lb != "" {
		ips = append(ips, lb)
	}
	return strings.Join(ips, ", ")
}

func lbAddresses(ing []any) string {
	var out []string
	for _, i := range ing {
		if m, ok := i.(map[string]any); ok {
			if ip, ok := m["ip"].(string); ok && ip != "" {
				out = append(out, ip)
			} else if h, ok := m["hostname"].(string); ok && h != "" {
				out = append(out, h)
			}
		}
	}
	return strings.Join(out, ", ")
}

func servicePorts(ports []any) string {
	var out []string
	for _, p := range ports {
		m, ok := p.(map[string]any)
		if !ok {
			continue
		}
		pf := fields{m}
		s := pf.str("port")
		if np := pf.str("nodePort"); np != "" {
			s += ":" + np
		}
		proto := pf.str("protocol")
		if proto == "" {
			proto = "TCP"
		}
		out = append(out, s+"/"+proto)
	}
	return strings.Join(out, ",")
}

func nodeStatus(f fields) string {
	st := "Unknown"
	for _, c := range f.slice("status", "conditions") {
		m, _ := c.(map[string]any)
		if m["type"] == "Ready" {
			if m["status"] == "True" {
				st = "Ready"
			} else {
				st = "NotReady"
			}
		}
	}
	if f.boolean("spec", "unschedulable") {
		st += ",SchedulingDisabled"
	}
	return st
}

func nodeRoles(l map[string]string) string {
	var roles []string
	for k := range l {
		if r, ok := strings.CutPrefix(k, "node-role.kubernetes.io/"); ok && r != "" {
			roles = append(roles, r)
		}
	}
	sort.Strings(roles)
	if len(roles) == 0 {
		return "<none>"
	}
	return strings.Join(roles, ",")
}

func nodeAddress(f fields, typ string) string {
	for _, a := range f.slice("status", "addresses") {
		if m, ok := a.(map[string]any); ok && m["type"] == typ {
			s, _ := m["address"].(string)
			return s
		}
	}
	return ""
}

func readyCondition(f fields) string {
	for _, c := range f.slice("status", "conditions") {
		m, _ := c.(map[string]any)
		if m["type"] == "Ready" || m["type"] == "Available" {
			if m["status"] == "True" {
				return fmt.Sprint(m["type"])
			}
			if r, ok := m["reason"].(string); ok && r != "" {
				return r
			}
			return "Not" + fmt.Sprint(m["type"])
		}
	}
	return ""
}

func parseTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}
