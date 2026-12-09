package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"

	apptasks "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/tasks"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// ── evict ───────────────────────────────────────────────────────────────

func (h k8sEvict) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Namespace == "" || p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "namespace and pod name are required")
	}
	if err := h.k.evict(ctx, p.Namespace, p.Name); err != nil {
		return nil, k8sErr(err)
	}
	return contract.K8sObject{Kind: "pod", Namespace: p.Namespace, Name: p.Name, Message: "eviction accepted; the controller will reschedule the pod"}, nil
}

func (k *Kubernetes) evict(ctx context.Context, ns, name string) error {
	ev := &policyv1.Eviction{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}
	return k.cs.PolicyV1().Evictions(ns).Evict(ctx, ev)
}

// ── apply / replace ─────────────────────────────────────────────────────

func (h k8sApply) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sApplyParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	strategy := p.Strategy
	if strategy == "" {
		strategy = contract.K8sApplyStrategyApply
	}
	if strategy != contract.K8sApplyStrategyApply && strategy != contract.K8sApplyStrategyReplace {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "strategy must be apply or replace")
	}
	docs, err := splitManifest(p.YAML)
	if err != nil {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "invalid YAML: %v", err)
	}
	if len(docs) == 0 {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "the manifest contains no objects")
	}
	if len(docs) > 50 {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "at most 50 objects per apply")
	}
	for _, d := range docs {
		if strings.EqualFold(d.GetKind(), "Secret") && (d.GetAPIVersion() == "v1" || d.GetAPIVersion() == "") {
			return nil, apptasks.Errorf(contract.TaskCodeForbidden, "Secrets cannot be applied through ObservePilot (keep them out of the platform and audit log)")
		}
		if d.GetName() == "" && d.GetGenerateName() == "" {
			return nil, apptasks.Errorf(contract.TaskCodeInvalid, "%s without metadata.name", d.GetKind())
		}
	}
	res := contract.K8sApplyResult{DryRun: p.DryRun}
	for _, d := range docs {
		ri, err := h.k.forObject(d, p.Namespace)
		if err != nil {
			return res, err
		}
		var live *unstructured.Unstructured
		if d.GetName() != "" {
			if l, err := ri.Get(ctx, d.GetName(), metav1.GetOptions{}); err == nil {
				live = l
			} else if !apierrors.IsNotFound(err) {
				return res, k8sErr(err)
			}
		}
		if live != nil {
			restoreRedacted(d.Object, live.Object)
		}
		if b, _ := json.Marshal(d.Object); bytes.Contains(b, []byte(apptasks.Redacted)) {
			return res, apptasks.Errorf(contract.TaskCodeInvalid, "%s %s: the manifest contains redacted values (%s) that were changed or have no live value to keep; type the real value or remove the key", d.GetKind(), d.GetName(), apptasks.Redacted)
		}
		var dry []string
		if p.DryRun {
			dry = []string{metav1.DryRunAll}
		}
		var out *unstructured.Unstructured
		verb := "applied"
		switch {
		case strategy == contract.K8sApplyStrategyReplace && live != nil:
			d.SetManagedFields(nil)
			if d.GetResourceVersion() == "" {
				d.SetResourceVersion(live.GetResourceVersion())
			}
			out, err = ri.Update(ctx, d, metav1.UpdateOptions{FieldManager: FieldManager, DryRun: dry})
			verb = "replaced"
		case strategy == contract.K8sApplyStrategyReplace || d.GetName() == "":
			stripServerFields(d)
			out, err = ri.Create(ctx, d, metav1.CreateOptions{FieldManager: FieldManager, DryRun: dry})
			verb = "created"
		default:
			stripServerFields(d)
			body, merr := json.Marshal(d.Object)
			if merr != nil {
				return res, merr
			}
			opts := metav1.PatchOptions{FieldManager: FieldManager, Force: &p.Force, DryRun: dry}
			out, err = ri.Patch(ctx, d.GetName(), types.ApplyPatchType, body, opts)
			if live == nil {
				verb = "created"
			}
		}
		if err != nil {
			return res, k8sErr(err)
		}
		redacted := clean(out)
		y, _ := yaml.Marshal(out.Object)
		msg := verb
		if p.DryRun {
			msg = "dry-run OK: would be " + verb + " (server-side validation passed, nothing changed)"
		}
		res.Objects = append(res.Objects, contract.K8sObject{Kind: out.GetKind(), Namespace: out.GetNamespace(), Name: out.GetName(), YAML: string(y), Redacted: redacted, DryRun: p.DryRun, Message: msg})
	}
	return res, nil
}

// forObject returns the resource client of a manifest document and sets its
// namespace (manifest, then default namespace, then "default").
func (k *Kubernetes) forObject(d *unstructured.Unstructured, defaultNS string) (dynamic.ResourceInterface, error) {
	gvk := d.GroupVersionKind()
	m, err := k.mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		k.mapper.Reset()
		if m, err = k.mapper.RESTMapping(gvk.GroupKind(), gvk.Version); err != nil {
			return nil, apptasks.Errorf(contract.TaskCodeInvalid, "unknown kind %s: %v", gvk, err)
		}
	}
	if isSecret(m.Resource) {
		return nil, errSecrets
	}
	if m.Scope.Name() != meta.RESTScopeNameNamespace {
		d.SetNamespace("")
		return k.dyn.Resource(m.Resource), nil
	}
	ns := d.GetNamespace()
	if ns == "" {
		ns = defaultNS
	}
	if ns == "" {
		ns = "default"
	}
	d.SetNamespace(ns)
	return k.dyn.Resource(m.Resource).Namespace(ns), nil
}

// stripServerFields removes fields server-side apply / create refuse or
// that would pin stale server state.
func stripServerFields(d *unstructured.Unstructured) {
	d.SetManagedFields(nil)
	d.SetResourceVersion("")
	d.SetUID("")
	d.SetGeneration(0)
	d.SetSelfLink("")
	unstructured.RemoveNestedField(d.Object, "metadata", "creationTimestamp")
	unstructured.RemoveNestedField(d.Object, "status")
}

// restoreRedacted replaces redaction placeholders the user left untouched
// with the live value, so editing an object whose YAML was shown redacted
// does not overwrite real values with "••••••••". Lists of named items
// (containers, env) are matched by name, other lists by index.
func restoreRedacted(doc, live any) any {
	switch d := doc.(type) {
	case map[string]any:
		l, _ := live.(map[string]any)
		for k, v := range d {
			if l != nil {
				d[k] = restoreRedacted(v, l[k])
			}
		}
		return d
	case []any:
		l, _ := live.([]any)
		for i, v := range d {
			var match any
			if name := itemName(v); name != "" {
				for _, lv := range l {
					if itemName(lv) == name {
						match = lv
						break
					}
				}
			} else if i < len(l) {
				match = l[i]
			}
			d[i] = restoreRedacted(v, match)
		}
		return d
	case string:
		if ls, ok := live.(string); ok && strings.Contains(d, apptasks.Redacted) && placeholderMatches(d, ls) {
			return ls
		}
	}
	return doc
}

func itemName(v any) string {
	if m, ok := v.(map[string]any); ok {
		if n, ok := m["name"].(string); ok {
			return n
		}
	}
	return ""
}

// placeholderMatches reports whether live, redacted, would read as doc
// (the placeholder stands for any text, e.g. passwords inside URLs).
func placeholderMatches(doc, live string) bool {
	parts := strings.Split(doc, apptasks.Redacted)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	re, err := regexp.Compile(`(?s)^` + strings.Join(parts, `.*`) + `$`)
	return err == nil && re.MatchString(live)
}

func splitManifest(text string) ([]*unstructured.Unstructured, error) {
	dec := k8syaml.NewYAMLOrJSONDecoder(bytes.NewBufferString(text), 4096)
	var out []*unstructured.Unstructured
	for {
		var obj map[string]any
		if err := dec.Decode(&obj); err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return nil, err
		}
		if len(obj) == 0 {
			continue
		}
		u := &unstructured.Unstructured{Object: obj}
		if u.GetKind() == "List" {
			items, _, _ := unstructured.NestedSlice(obj, "items")
			for _, it := range items {
				if m, ok := it.(map[string]any); ok {
					out = append(out, &unstructured.Unstructured{Object: m})
				}
			}
			continue
		}
		if u.GetAPIVersion() == "" || u.GetKind() == "" {
			return nil, fmt.Errorf("every document needs apiVersion and kind")
		}
		out = append(out, u)
	}
}

// ── delete ──────────────────────────────────────────────────────────────

func (h k8sDelete) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sDeleteParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "name is required")
	}
	ri, r, err := h.k.resource(p.Kind, p.Namespace)
	if err != nil {
		return nil, err
	}
	if r.namespaced && p.Namespace == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "namespace is required for %s", r.name)
	}
	if r.gvr.Group == "" && r.gvr.Resource == "namespaces" && protectedNamespaces[p.Name] {
		return nil, apptasks.Errorf(contract.TaskCodeForbidden, "namespace %s is protected and cannot be deleted from ObservePilot", p.Name)
	}
	var pol metav1.DeletionPropagation
	switch strings.ToLower(p.Propagation) {
	case "", "background":
		pol = metav1.DeletePropagationBackground
	case "foreground":
		pol = metav1.DeletePropagationForeground
	case "orphan":
		pol = metav1.DeletePropagationOrphan
	default:
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "propagation must be background, foreground or orphan")
	}
	opts := metav1.DeleteOptions{PropagationPolicy: &pol, GracePeriodSeconds: p.GraceSecs}
	if p.DryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	if err := ri.Delete(ctx, p.Name, opts); err != nil {
		return nil, k8sErr(err)
	}
	msg := "deleted"
	if p.DryRun {
		msg = "dry-run OK: would be deleted"
	}
	return contract.K8sObject{Kind: r.name, Namespace: p.Namespace, Name: p.Name, DryRun: p.DryRun, Message: msg}, nil
}

// ── scale ───────────────────────────────────────────────────────────────

func (h k8sScale) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sScaleParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Namespace == "" || p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "namespace and name are required")
	}
	if p.Replicas < 0 || p.Replicas > 1000 {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "replicas must be between 0 and 1000")
	}
	a, _ := aliasFor(p.Kind)
	if a != "deployment" && a != "statefulset" && a != "replicaset" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "scale supports deployment, statefulset and replicaset")
	}
	ri, _, err := h.k.resource(a, p.Namespace)
	if err != nil {
		return nil, err
	}
	patch := []byte(`{"spec":{"replicas":` + strconv.Itoa(int(p.Replicas)) + `}}`)
	if _, err := ri.Patch(ctx, p.Name, types.MergePatchType, patch, metav1.PatchOptions{FieldManager: FieldManager}); err != nil {
		return nil, k8sErr(err)
	}
	return contract.K8sObject{Kind: a, Namespace: p.Namespace, Name: p.Name, Message: fmt.Sprintf("scaled to %d replicas", p.Replicas)}, nil
}

// ── rollout restart ─────────────────────────────────────────────────────

func (h k8sRestart) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	kind, _ := aliasFor(p.Kind)
	if kind != "deployment" && kind != "statefulset" && kind != "daemonset" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "rollout restart supports deployment, statefulset and daemonset")
	}
	if p.Namespace == "" || p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "namespace and name are required")
	}
	ri, _, err := h.k.resource(kind, p.Namespace)
	if err != nil {
		return nil, err
	}
	patch := fmt.Sprintf(`{"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":%q}}}}}`, time.Now().UTC().Format(time.RFC3339))
	if _, err := ri.Patch(ctx, p.Name, types.MergePatchType, []byte(patch), metav1.PatchOptions{FieldManager: FieldManager}); err != nil {
		return nil, k8sErr(err)
	}
	return contract.K8sObject{Kind: kind, Namespace: p.Namespace, Name: p.Name, Message: "rollout restart triggered"}, nil
}

// ── node: cordon / uncordon / drain ─────────────────────────────────────

func (h k8sNode) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sNodeParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "node name is required")
	}
	res := contract.K8sNodeResult{Name: p.Name, Op: p.Op}
	switch p.Op {
	case "cordon", "uncordon":
		if err := h.k.setUnschedulable(ctx, p.Name, p.Op == "cordon"); err != nil {
			return nil, k8sErr(err)
		}
		res.Message = "node " + p.Op + "ed"
		return res, nil
	case "drain":
	default:
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "op must be cordon, uncordon or drain")
	}
	if err := h.k.setUnschedulable(ctx, p.Name, true); err != nil {
		return nil, k8sErr(err)
	}
	pods, err := h.k.cs.CoreV1().Pods("").List(ctx, metav1.ListOptions{FieldSelector: "spec.nodeName=" + p.Name})
	if err != nil {
		return nil, k8sErr(err)
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.Spec.NodeName != p.Name {
			continue // defensive: the field selector already filters by node
		}
		id := pod.Namespace + "/" + pod.Name
		switch {
		case pod.Annotations[corev1.MirrorPodAnnotationKey] != "":
			res.Skipped = append(res.Skipped, id+" (static pod)")
			continue
		case controllerKind(pod) == "DaemonSet":
			res.Skipped = append(res.Skipped, id+" (DaemonSet)")
			continue
		case pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed:
			res.Skipped = append(res.Skipped, id+" (finished)")
			continue
		case controllerKind(pod) == "" && !p.Force:
			res.Skipped = append(res.Skipped, id+" (no controller; use force)")
			continue
		}
		if err := h.k.evict(ctx, pod.Namespace, pod.Name); err != nil {
			res.Failed = append(res.Failed, id+": "+k8sErr(err).Error())
			continue
		}
		res.Evicted = append(res.Evicted, id)
	}
	res.Message = fmt.Sprintf("node cordoned; %d pod(s) evicted, %d skipped, %d failed", len(res.Evicted), len(res.Skipped), len(res.Failed))
	return res, nil
}

func (k *Kubernetes) setUnschedulable(ctx context.Context, node string, v bool) error {
	patch := []byte(`{"spec":{"unschedulable":` + strconv.FormatBool(v) + `}}`)
	_, err := k.cs.CoreV1().Nodes().Patch(ctx, node, types.StrategicMergePatchType, patch, metav1.PatchOptions{FieldManager: FieldManager})
	return err
}

func controllerKind(p *corev1.Pod) string {
	if ref := metav1.GetControllerOf(p); ref != nil {
		return ref.Kind
	}
	return ""
}

// ── cronjob: trigger / suspend / resume ─────────────────────────────────

func (h k8sCronJob) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sCronJobParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Namespace == "" || p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "namespace and name are required")
	}
	cjs := h.k.cs.BatchV1().CronJobs(p.Namespace)
	switch p.Op {
	case "suspend", "resume":
		patch := []byte(`{"spec":{"suspend":` + strconv.FormatBool(p.Op == "suspend") + `}}`)
		if _, err := cjs.Patch(ctx, p.Name, types.MergePatchType, patch, metav1.PatchOptions{FieldManager: FieldManager}); err != nil {
			return nil, k8sErr(err)
		}
		return contract.K8sObject{Kind: "cronjob", Namespace: p.Namespace, Name: p.Name, Message: "cronjob " + p.Op + "d"}, nil
	case "trigger":
	default:
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "op must be trigger, suspend or resume")
	}
	cj, err := cjs.Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil {
		return nil, k8sErr(err)
	}
	base := cj.Name
	if len(base) > 40 {
		base = base[:40]
	}
	ann := map[string]string{"cronjob.kubernetes.io/instantiate": "manual"}
	for k, v := range cj.Spec.JobTemplate.Annotations {
		ann[k] = v
	}
	ctrl := true
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name: base + "-manual-" + strconv.FormatInt(time.Now().Unix(), 36), Namespace: cj.Namespace,
			Labels: cj.Spec.JobTemplate.Labels, Annotations: ann,
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "CronJob", Name: cj.Name, UID: cj.UID, Controller: &ctrl}},
		},
		Spec: cj.Spec.JobTemplate.Spec,
	}
	created, err := h.k.cs.BatchV1().Jobs(cj.Namespace).Create(ctx, job, metav1.CreateOptions{FieldManager: FieldManager})
	if err != nil {
		return nil, k8sErr(err)
	}
	return contract.K8sObject{Kind: "job", Namespace: created.Namespace, Name: created.Name, Message: "job " + created.Name + " created from cronjob " + cj.Name}, nil
}

// ── logs ────────────────────────────────────────────────────────────────

const (
	defaultLogLines = 500
	maxLogLines     = 10000
	maxLogBytes     = 4 << 20
)

func (h k8sLogs) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sLogsParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Namespace == "" || p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "namespace and pod name are required")
	}
	pod, err := h.k.cs.CoreV1().Pods(p.Namespace).Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil {
		return nil, k8sErr(err)
	}
	out := contract.K8sLogs{Namespace: p.Namespace, Pod: p.Name, Previous: p.Previous}
	for _, c := range pod.Spec.InitContainers {
		out.Containers = append(out.Containers, "init:"+c.Name)
	}
	for _, c := range pod.Spec.Containers {
		out.Containers = append(out.Containers, c.Name)
	}
	container := strings.TrimPrefix(p.Container, "init:")
	if container == "" && len(pod.Spec.Containers) > 0 {
		container = pod.Spec.Containers[0].Name
	}
	out.Container = container
	tail := p.TailLines
	if tail <= 0 {
		tail = defaultLogLines
	}
	if tail > maxLogLines {
		tail = maxLogLines
	}
	limit := int64(maxLogBytes)
	opts := &corev1.PodLogOptions{Container: container, Previous: p.Previous, TailLines: &tail, Timestamps: true, LimitBytes: &limit}
	if p.SinceSeconds > 0 {
		opts.SinceSeconds = &p.SinceSeconds
	}
	raw, err := h.k.cs.CoreV1().Pods(p.Namespace).GetLogs(p.Name, opts).DoRaw(ctx)
	if err != nil {
		if apierrors.IsBadRequest(err) && p.Previous {
			return nil, apptasks.Errorf(contract.TaskCodeInvalid, "no previous instance of container %s (it has not restarted)", container)
		}
		return nil, k8sErr(err)
	}
	out.Text = string(raw)
	out.Truncated = int64(len(raw)) >= limit
	return out, nil
}
