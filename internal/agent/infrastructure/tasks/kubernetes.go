package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"sigs.k8s.io/yaml"

	apptasks "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/tasks"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// FieldManager identifies ObservePilot in server-side apply.
const FieldManager = "observepilot"

// kinds the dashboard can browse (Secrets are deliberately absent).
var kinds = map[string]schema.GroupVersionResource{
	"pod":                     {Version: "v1", Resource: "pods"},
	"service":                 {Version: "v1", Resource: "services"},
	"configmap":               {Version: "v1", Resource: "configmaps"},
	"namespace":               {Version: "v1", Resource: "namespaces"},
	"node":                    {Version: "v1", Resource: "nodes"},
	"persistentvolumeclaim":   {Version: "v1", Resource: "persistentvolumeclaims"},
	"serviceaccount":          {Version: "v1", Resource: "serviceaccounts"},
	"deployment":              {Group: "apps", Version: "v1", Resource: "deployments"},
	"statefulset":             {Group: "apps", Version: "v1", Resource: "statefulsets"},
	"daemonset":               {Group: "apps", Version: "v1", Resource: "daemonsets"},
	"replicaset":              {Group: "apps", Version: "v1", Resource: "replicasets"},
	"job":                     {Group: "batch", Version: "v1", Resource: "jobs"},
	"cronjob":                 {Group: "batch", Version: "v1", Resource: "cronjobs"},
	"ingress":                 {Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"},
	"horizontalpodautoscaler": {Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers"},
}

var clusterScoped = map[string]bool{"namespace": true, "node": true}

// Kubernetes implements the Kubernetes task handlers of the cluster collector.
type Kubernetes struct {
	cs     kubernetes.Interface
	dyn    dynamic.Interface
	mapper meta.ResettableRESTMapper
}

// NewKubernetes builds the handlers from a REST config.
func NewKubernetes(cfg *rest.Config) (*Kubernetes, error) {
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dc, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Kubernetes{cs: cs, dyn: dyn, mapper: restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(dc))}, nil
}

// NewKubernetesWith builds the handlers from existing clients (tests).
func NewKubernetesWith(cs kubernetes.Interface, dyn dynamic.Interface, mapper meta.ResettableRESTMapper) *Kubernetes {
	return &Kubernetes{cs: cs, dyn: dyn, mapper: mapper}
}

// Handlers returns every Kubernetes task handler.
func (k *Kubernetes) Handlers() []apptasks.Handler {
	return []apptasks.Handler{k8sList{k}, k8sGet{k}, k8sEvict{k}, k8sApply{k}, k8sRestart{k}}
}

type k8sList struct{ k *Kubernetes }
type k8sGet struct{ k *Kubernetes }
type k8sEvict struct{ k *Kubernetes }
type k8sApply struct{ k *Kubernetes }
type k8sRestart struct{ k *Kubernetes }

func (k8sList) Kind() string    { return contract.TaskK8sList }
func (k8sGet) Kind() string     { return contract.TaskK8sGet }
func (k8sEvict) Kind() string   { return contract.TaskK8sEvict }
func (k8sApply) Kind() string   { return contract.TaskK8sApply }
func (k8sRestart) Kind() string { return contract.TaskK8sRestart }

func resolveKind(kind string) (string, schema.GroupVersionResource, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "secret" || k == "secrets" {
		return "", schema.GroupVersionResource{}, apptasks.Errorf(contract.TaskCodeForbidden, "Secrets are never read or written by ObservePilot")
	}
	k = strings.TrimSuffix(k, "s")
	if k == "ingresse" {
		k = "ingress"
	}
	gvr, ok := kinds[k]
	if !ok {
		names := make([]string, 0, len(kinds))
		for n := range kinds {
			names = append(names, n)
		}
		sort.Strings(names)
		return "", gvr, apptasks.Errorf(contract.TaskCodeInvalid, "unsupported kind %q (supported: %s)", kind, strings.Join(names, ", "))
	}
	return k, gvr, nil
}

func (k *Kubernetes) resource(kind, ns string) (dynamic.ResourceInterface, string, error) {
	name, gvr, err := resolveKind(kind)
	if err != nil {
		return nil, "", err
	}
	if clusterScoped[name] {
		return k.dyn.Resource(gvr), name, nil
	}
	return k.dyn.Resource(gvr).Namespace(ns), name, nil
}

func k8sErr(err error) error {
	switch {
	case apierrors.IsNotFound(err):
		return apptasks.Errorf(contract.TaskCodeInvalid, "%v", err)
	case apierrors.IsForbidden(err):
		return apptasks.Errorf(contract.TaskCodeForbidden, "%v (grant the RBAC in deployments/kubernetes/agent/rbac-actions.yaml for write actions)", err)
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err), apierrors.IsConflict(err):
		return apptasks.Errorf(contract.TaskCodeInvalid, "%v", err)
	case apierrors.IsTooManyRequests(err):
		return apptasks.Errorf(contract.TaskCodeFailed, "%v (a PodDisruptionBudget may forbid this eviction right now)", err)
	}
	return err
}

// ── list ────────────────────────────────────────────────────────────────

func (h k8sList) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	ri, kind, err := h.k.resource(p.Kind, p.Namespace)
	if err != nil {
		return nil, err
	}
	list, err := ri.List(ctx, metav1.ListOptions{Limit: 2000})
	if err != nil {
		return nil, k8sErr(err)
	}
	out := make([]contract.K8sObjectSummary, 0, len(list.Items))
	for i := range list.Items {
		o := &list.Items[i]
		s := contract.K8sObjectSummary{Kind: kind, Namespace: o.GetNamespace(), Name: o.GetName(), Created: o.GetCreationTimestamp().Format(time.RFC3339), Status: summarize(kind, o)}
		if kind == "pod" {
			s.Node, _, _ = unstructured.NestedString(o.Object, "spec", "nodeName")
		}
		if kind == "configmap" {
			data, _, _ := unstructured.NestedMap(o.Object, "data")
			bin, _, _ := unstructured.NestedMap(o.Object, "binaryData")
			s.Keys = len(data) + len(bin)
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func summarize(kind string, o *unstructured.Unstructured) string {
	i64 := func(f ...string) int64 { v, _, _ := unstructured.NestedInt64(o.Object, f...); return v }
	str := func(f ...string) string { v, _, _ := unstructured.NestedString(o.Object, f...); return v }
	switch kind {
	case "pod":
		return str("status", "phase")
	case "deployment", "statefulset", "replicaset":
		return fmt.Sprintf("%d/%d ready", i64("status", "readyReplicas"), i64("spec", "replicas"))
	case "daemonset":
		return fmt.Sprintf("%d/%d ready", i64("status", "numberReady"), i64("status", "desiredNumberScheduled"))
	case "job":
		return fmt.Sprintf("%d succeeded, %d failed", i64("status", "succeeded"), i64("status", "failed"))
	case "service":
		return str("spec", "type")
	case "persistentvolumeclaim", "namespace":
		return str("status", "phase")
	}
	return ""
}

// ── get ─────────────────────────────────────────────────────────────────

func (h k8sGet) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "name is required")
	}
	ri, kind, err := h.k.resource(p.Kind, p.Namespace)
	if err != nil {
		return nil, err
	}
	o, err := ri.Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil {
		return nil, k8sErr(err)
	}
	redacted := clean(o, kind)
	y, err := yaml.Marshal(o.Object)
	if err != nil {
		return nil, err
	}
	return contract.K8sObject{Kind: kind, Namespace: o.GetNamespace(), Name: o.GetName(), YAML: string(y), Redacted: redacted}, nil
}

// clean strips server bookkeeping and redacts sensitive ConfigMap values /
// container env values. It returns the number of redacted values.
func clean(o *unstructured.Unstructured, kind string) int {
	o.SetManagedFields(nil)
	ann := o.GetAnnotations()
	if _, ok := ann["kubectl.kubernetes.io/last-applied-configuration"]; ok {
		delete(ann, "kubectl.kubernetes.io/last-applied-configuration")
		o.SetAnnotations(ann)
	}
	n := 0
	if kind == "configmap" {
		if data, ok, _ := unstructured.NestedStringMap(o.Object, "data"); ok {
			n += apptasks.RedactMap(data)
			_ = unstructured.SetNestedStringMap(o.Object, data, "data")
		}
	}
	n += redactPodEnv(o.Object)
	return n
}

// redactPodEnv walks any pod template / pod spec and redacts literal env values.
func redactPodEnv(obj map[string]any) int {
	n := 0
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			if env, ok := t["env"].([]any); ok {
				for _, e := range env {
					if m, ok := e.(map[string]any); ok {
						name, _ := m["name"].(string)
						if val, ok := m["value"].(string); ok {
							if nv, changed := apptasks.RedactValue(name, val); changed {
								m["value"] = nv
								n++
							}
						}
					}
				}
			}
			for _, c := range t {
				walk(c)
			}
		case []any:
			for _, c := range t {
				walk(c)
			}
		}
	}
	walk(obj)
	return n
}

// ── evict ───────────────────────────────────────────────────────────────

func (h k8sEvict) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Namespace == "" || p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "namespace and pod name are required")
	}
	ev := &policyv1.Eviction{ObjectMeta: metav1.ObjectMeta{Name: p.Name, Namespace: p.Namespace}}
	if err := h.k.cs.PolicyV1().Evictions(p.Namespace).Evict(ctx, ev); err != nil {
		return nil, k8sErr(err)
	}
	return contract.K8sObject{Kind: "pod", Namespace: p.Namespace, Name: p.Name, Message: "eviction accepted; the controller will reschedule the pod"}, nil
}

// ── apply ───────────────────────────────────────────────────────────────

func (h k8sApply) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sApplyParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if strings.Contains(p.YAML, apptasks.Redacted) {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "the manifest still contains redacted values (%s); replace them with real values or remove those keys before applying", apptasks.Redacted)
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
		if strings.EqualFold(d.GetKind(), "Secret") {
			return nil, apptasks.Errorf(contract.TaskCodeForbidden, "Secrets cannot be applied through ObservePilot (keep them out of the platform and audit log)")
		}
		if d.GetName() == "" {
			return nil, apptasks.Errorf(contract.TaskCodeInvalid, "%s without metadata.name", d.GetKind())
		}
	}
	res := contract.K8sApplyResult{DryRun: p.DryRun}
	for _, d := range docs {
		gvk := d.GroupVersionKind()
		m, err := h.k.mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		if err != nil {
			h.k.mapper.Reset()
			if m, err = h.k.mapper.RESTMapping(gvk.GroupKind(), gvk.Version); err != nil {
				return res, apptasks.Errorf(contract.TaskCodeInvalid, "unknown kind %s: %v", gvk, err)
			}
		}
		var ri dynamic.ResourceInterface = h.k.dyn.Resource(m.Resource)
		if m.Scope.Name() == meta.RESTScopeNameNamespace {
			ns := d.GetNamespace()
			if ns == "" {
				ns = p.Namespace
			}
			if ns == "" {
				ns = "default"
			}
			d.SetNamespace(ns)
			ri = h.k.dyn.Resource(m.Resource).Namespace(ns)
		}
		d.SetManagedFields(nil)
		d.SetResourceVersion("")
		body, err := json.Marshal(d.Object)
		if err != nil {
			return res, err
		}
		opts := metav1.PatchOptions{FieldManager: FieldManager, Force: &p.Force}
		if p.DryRun {
			opts.DryRun = []string{metav1.DryRunAll}
		}
		out, err := ri.Patch(ctx, d.GetName(), types.ApplyPatchType, body, opts)
		if err != nil {
			return res, k8sErr(err)
		}
		redacted := clean(out, strings.ToLower(out.GetKind()))
		y, _ := yaml.Marshal(out.Object)
		msg := "applied"
		if p.DryRun {
			msg = "dry-run OK (server-side validation passed, nothing changed)"
		}
		res.Objects = append(res.Objects, contract.K8sObject{Kind: out.GetKind(), Namespace: out.GetNamespace(), Name: out.GetName(), YAML: string(y), Redacted: redacted, DryRun: p.DryRun, Message: msg})
	}
	return res, nil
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

// ── rollout restart ─────────────────────────────────────────────────────

func (h k8sRestart) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	kind := strings.TrimSuffix(strings.ToLower(p.Kind), "s")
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
	if _, err := ri.Patch(ctx, p.Name, types.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{FieldManager: FieldManager}); err != nil {
		return nil, k8sErr(err)
	}
	return contract.K8sObject{Kind: kind, Namespace: p.Namespace, Name: p.Name, Message: "rollout restart triggered"}, nil
}
