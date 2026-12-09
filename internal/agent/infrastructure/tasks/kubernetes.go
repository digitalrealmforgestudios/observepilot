package tasks

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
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

// aliases are short names the dashboard uses for common kinds; any other
// listable API resource is resolved through API discovery. Secrets are only
// reachable when the agent allows "kubernetes-secrets" (see resolveKind).
var aliases = map[string]schema.GroupVersionResource{
	"pod":                      {Version: "v1", Resource: "pods"},
	"service":                  {Version: "v1", Resource: "services"},
	"configmap":                {Version: "v1", Resource: "configmaps"},
	"secret":                   {Version: "v1", Resource: "secrets"},
	"namespace":                {Version: "v1", Resource: "namespaces"},
	"node":                     {Version: "v1", Resource: "nodes"},
	"persistentvolumeclaim":    {Version: "v1", Resource: "persistentvolumeclaims"},
	"persistentvolume":         {Version: "v1", Resource: "persistentvolumes"},
	"serviceaccount":           {Version: "v1", Resource: "serviceaccounts"},
	"endpoints":                {Version: "v1", Resource: "endpoints"},
	"event":                    {Version: "v1", Resource: "events"},
	"limitrange":               {Version: "v1", Resource: "limitranges"},
	"resourcequota":            {Version: "v1", Resource: "resourcequotas"},
	"deployment":               {Group: "apps", Version: "v1", Resource: "deployments"},
	"statefulset":              {Group: "apps", Version: "v1", Resource: "statefulsets"},
	"daemonset":                {Group: "apps", Version: "v1", Resource: "daemonsets"},
	"replicaset":               {Group: "apps", Version: "v1", Resource: "replicasets"},
	"job":                      {Group: "batch", Version: "v1", Resource: "jobs"},
	"cronjob":                  {Group: "batch", Version: "v1", Resource: "cronjobs"},
	"ingress":                  {Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"},
	"ingressclass":             {Group: "networking.k8s.io", Version: "v1", Resource: "ingressclasses"},
	"networkpolicy":            {Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"},
	"horizontalpodautoscaler":  {Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers"},
	"poddisruptionbudget":      {Group: "policy", Version: "v1", Resource: "poddisruptionbudgets"},
	"storageclass":             {Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses"},
	"role":                     {Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "roles"},
	"rolebinding":              {Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "rolebindings"},
	"clusterrole":              {Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "clusterroles"},
	"clusterrolebinding":       {Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "clusterrolebindings"},
	"customresourcedefinition": {Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"},
	"priorityclass":            {Group: "scheduling.k8s.io", Version: "v1", Resource: "priorityclasses"},
}

// clusterScoped lists the cluster-scoped aliases (used when discovery is unavailable).
var clusterScoped = map[string]bool{
	"namespace": true, "node": true, "persistentvolume": true, "ingressclass": true, "storageclass": true,
	"clusterrole": true, "clusterrolebinding": true, "customresourcedefinition": true, "priorityclass": true,
}

// protectedNamespaces cannot be deleted from the dashboard.
var protectedNamespaces = map[string]bool{"default": true, "kube-system": true, "kube-public": true, "kube-node-lease": true, "observepilot": true}

// Kubernetes implements the Kubernetes task handlers. It is registered on
// every agent that can reach the Kubernetes API (host agent with a
// kubeconfig, or the in-cluster collector).
type Kubernetes struct {
	cs     kubernetes.Interface
	dyn    dynamic.Interface
	mapper meta.ResettableRESTMapper
	disco  discovery.CachedDiscoveryInterface // nil in tests: aliases only
	// secrets allows reading and changing Secrets (local opt-in:
	// actions.allow: [kubernetes-secrets]). Off: Secrets are unreachable.
	secrets bool
}

// EnableSecrets allows Secret access (local opt-in, "kubernetes-secrets").
func (k *Kubernetes) EnableSecrets(on bool) *Kubernetes {
	k.secrets = on
	return k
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
	cached := memory.NewMemCacheClient(dc)
	return &Kubernetes{cs: cs, dyn: dyn, mapper: restmapper.NewDeferredDiscoveryRESTMapper(cached), disco: cached}, nil
}

// NewKubernetesWith builds the handlers from existing clients (tests).
func NewKubernetesWith(cs kubernetes.Interface, dyn dynamic.Interface, mapper meta.ResettableRESTMapper) *Kubernetes {
	return &Kubernetes{cs: cs, dyn: dyn, mapper: mapper}
}

// Handlers returns every Kubernetes task handler.
func (k *Kubernetes) Handlers() []apptasks.Handler {
	return []apptasks.Handler{
		k8sList{k}, k8sGet{k}, k8sResources{k}, k8sLogs{k}, k8sDataGet{k}, k8sSecretGet{k},
		k8sEvict{k}, k8sApply{k}, k8sRestart{k}, k8sDelete{k}, k8sScale{k}, k8sNode{k}, k8sCronJob{k}, k8sData{k},
	}
}

type k8sList struct{ k *Kubernetes }
type k8sGet struct{ k *Kubernetes }
type k8sResources struct{ k *Kubernetes }
type k8sLogs struct{ k *Kubernetes }
type k8sEvict struct{ k *Kubernetes }
type k8sApply struct{ k *Kubernetes }
type k8sRestart struct{ k *Kubernetes }
type k8sDelete struct{ k *Kubernetes }
type k8sScale struct{ k *Kubernetes }
type k8sNode struct{ k *Kubernetes }
type k8sCronJob struct{ k *Kubernetes }
type k8sData struct{ k *Kubernetes }
type k8sDataGet struct{ k *Kubernetes }
type k8sSecretGet struct{ k *Kubernetes }

func (k8sList) Kind() string      { return contract.TaskK8sList }
func (k8sGet) Kind() string       { return contract.TaskK8sGet }
func (k8sResources) Kind() string { return contract.TaskK8sResources }
func (k8sLogs) Kind() string      { return contract.TaskK8sLogs }
func (k8sEvict) Kind() string     { return contract.TaskK8sEvict }
func (k8sApply) Kind() string     { return contract.TaskK8sApply }
func (k8sRestart) Kind() string   { return contract.TaskK8sRestart }
func (k8sDelete) Kind() string    { return contract.TaskK8sDelete }
func (k8sScale) Kind() string     { return contract.TaskK8sScale }
func (k8sNode) Kind() string      { return contract.TaskK8sNode }
func (k8sCronJob) Kind() string   { return contract.TaskK8sCronJob }
func (k8sData) Kind() string      { return contract.TaskK8sData }
func (k8sDataGet) Kind() string   { return contract.TaskK8sDataGet }
func (k8sSecretGet) Kind() string { return contract.TaskK8sSecretGet }

// resolved is a kind resolved to an API resource.
type resolved struct {
	name       string // alias or "resource.group" id
	gvr        schema.GroupVersionResource
	namespaced bool
}

var errSecrets = apptasks.Errorf(contract.TaskCodeForbidden,
	"Secrets are disabled on this agent: enable them locally with actions.allow: [kubernetes-secrets] (installer: OBSERVEPILOT_K8S_SECRETS=1) and the Secret RBAC")

func isSecret(gvr schema.GroupVersionResource) bool {
	return gvr.Group == "" && gvr.Resource == "secrets"
}

// aliasFor normalizes a kind to an alias ("Deployments" → "deployment").
func aliasFor(kind string) (string, bool) {
	k := strings.ToLower(strings.TrimSpace(kind))
	if _, ok := aliases[k]; ok {
		return k, true
	}
	for _, c := range []string{strings.TrimSuffix(k, "s"), strings.TrimSuffix(k, "es"), strings.TrimSuffix(k, "ies") + "y"} {
		if _, ok := aliases[c]; ok {
			return c, true
		}
	}
	return "", false
}

// resolveKind maps a kind to an API resource: an alias, a plural resource,
// "resource.group", a Kind, or a short name. Secrets are always refused.
func (k *Kubernetes) resolveKind(kind string) (resolved, error) {
	k0 := strings.ToLower(strings.TrimSpace(kind))
	if k0 == "" {
		return resolved{}, apptasks.Errorf(contract.TaskCodeInvalid, "kind is required")
	}
	if (k0 == "secret" || k0 == "secrets" || k0 == "secrets.v1") && !k.secrets {
		return resolved{}, errSecrets
	}
	if a, ok := aliasFor(k0); ok {
		r := resolved{name: a, gvr: aliases[a], namespaced: !clusterScoped[a]}
		if k.disco != nil { // prefer the server's scope / preferred version
			if d, ok := k.discover(a); ok && d.gvr.GroupResource() == r.gvr.GroupResource() {
				r.gvr, r.namespaced = d.gvr, d.namespaced
			}
		}
		return r, nil
	}
	if k.disco != nil {
		if r, ok := k.discover(k0); ok {
			if isSecret(r.gvr) && !k.secrets {
				return resolved{}, errSecrets
			}
			return r, nil
		}
	}
	return resolved{}, apptasks.Errorf(contract.TaskCodeInvalid, "unknown or unsupported kind %q (use k8s.resources for the list)", kind)
}

// discover looks a kind up in the server's preferred API resources.
func (k *Kubernetes) discover(q string) (resolved, bool) {
	for attempt := 0; attempt < 2; attempt++ {
		for _, rt := range k.apiResources() {
			id := strings.ToLower(rt.ID)
			match := q == id || q == strings.ToLower(rt.Resource) || q == strings.ToLower(rt.Kind) ||
				(rt.Group != "" && (q == strings.ToLower(rt.Resource+"."+rt.Group) || q == strings.ToLower(rt.Kind+"."+rt.Group)))
			for _, sn := range rt.ShortNames {
				match = match || q == strings.ToLower(sn)
			}
			if match {
				return resolved{name: rt.ID, gvr: schema.GroupVersionResource{Group: rt.Group, Version: rt.Version, Resource: rt.Resource}, namespaced: rt.Namespaced}, true
			}
		}
		if attempt == 0 { // a CRD may have been installed since the cache was filled
			k.disco.Invalidate()
		}
	}
	return resolved{}, false
}

// apiResources lists the listable API resources (no subresources, no Secrets).
func (k *Kubernetes) apiResources() []contract.K8sResourceType {
	if k.disco == nil {
		out := make([]contract.K8sResourceType, 0, len(aliases))
		for a, gvr := range aliases {
			if isSecret(gvr) && !k.secrets {
				continue
			}
			out = append(out, contract.K8sResourceType{ID: a, Group: gvr.Group, Version: gvr.Version, Resource: gvr.Resource, Kind: a, Namespaced: !clusterScoped[a],
				Verbs: []string{"get", "list"}, Category: category(gvr.Group, gvr.Resource)})
		}
		return out
	}
	lists, err := k.disco.ServerPreferredResources()
	if err != nil && len(lists) == 0 {
		return nil // partial discovery failures (e.g. metrics API down) still return the other groups
	}
	byGR := map[schema.GroupResource]string{}
	for a, gvr := range aliases {
		byGR[gvr.GroupResource()] = a
	}
	var out []contract.K8sResourceType
	for _, l := range lists {
		gv, err := schema.ParseGroupVersion(l.GroupVersion)
		if err != nil {
			continue
		}
		for _, r := range l.APIResources {
			if strings.Contains(r.Name, "/") || !contains(r.Verbs, "list") {
				continue
			}
			gvr := gv.WithResource(r.Name)
			if isSecret(gvr) && !k.secrets {
				continue
			}
			id := byGR[gvr.GroupResource()]
			if id == "" {
				id = r.Name
				if gv.Group != "" {
					id = r.Name + "." + gv.Group
				}
			}
			out = append(out, contract.K8sResourceType{ID: id, Group: gv.Group, Version: gv.Version, Kind: r.Kind, Resource: r.Name, Namespaced: r.Namespaced,
				Verbs: append([]string(nil), r.Verbs...), ShortNames: r.ShortNames, Category: category(gv.Group, r.Name)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// category groups resource types in the dashboard's resource browser.
func category(group, resource string) string {
	switch group {
	case "", "apps", "batch", "autoscaling", "policy", "networking.k8s.io", "storage.k8s.io", "rbac.authorization.k8s.io",
		"scheduling.k8s.io", "node.k8s.io", "discovery.k8s.io", "coordination.k8s.io", "apiextensions.k8s.io",
		"admissionregistration.k8s.io", "certificates.k8s.io", "flowcontrol.apiserver.k8s.io", "events.k8s.io",
		"apiregistration.k8s.io", "resource.k8s.io", "storagemigration.k8s.io", "internal.apiserver.k8s.io", "authentication.k8s.io", "authorization.k8s.io":
	default:
		return "custom"
	}
	switch resource {
	case "pods", "deployments", "statefulsets", "daemonsets", "replicasets", "jobs", "cronjobs", "replicationcontrollers", "horizontalpodautoscalers", "poddisruptionbudgets":
		return "workloads"
	case "services", "endpoints", "endpointslices", "ingresses", "ingressclasses", "networkpolicies":
		return "network"
	case "configmaps", "limitranges", "resourcequotas", "priorityclasses", "runtimeclasses", "leases", "mutatingwebhookconfigurations", "validatingwebhookconfigurations", "validatingadmissionpolicies", "validatingadmissionpolicybindings":
		return "config"
	case "persistentvolumeclaims", "persistentvolumes", "storageclasses", "volumeattachments", "csidrivers", "csinodes", "csistoragecapacities", "volumeattributesclasses":
		return "storage"
	case "serviceaccounts", "roles", "rolebindings", "clusterroles", "clusterrolebindings", "certificatesigningrequests":
		return "access"
	}
	return "cluster"
}

func (k *Kubernetes) resource(kind, ns string) (dynamic.ResourceInterface, resolved, error) {
	r, err := k.resolveKind(kind)
	if err != nil {
		return nil, r, err
	}
	if !r.namespaced {
		return k.dyn.Resource(r.gvr), r, nil
	}
	return k.dyn.Resource(r.gvr).Namespace(ns), r, nil
}

func k8sErr(err error) error {
	switch {
	case apierrors.IsNotFound(err):
		return apptasks.Errorf(contract.TaskCodeInvalid, "%v", err)
	case apierrors.IsForbidden(err):
		return apptasks.Errorf(contract.TaskCodeForbidden, "%v (the agent's Kubernetes RBAC does not allow this; write actions need the operate role, see deployments/kubernetes/host-agent)", err)
	case apierrors.IsConflict(err):
		return apptasks.Errorf(contract.TaskCodeInvalid, "%v (the object changed since it was loaded: reload it and edit again)", err)
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err), apierrors.IsAlreadyExists(err):
		return apptasks.Errorf(contract.TaskCodeInvalid, "%v", err)
	case apierrors.IsTooManyRequests(err):
		return apptasks.Errorf(contract.TaskCodeFailed, "%v (a PodDisruptionBudget may forbid this eviction right now)", err)
	}
	return err
}

// ── resources ───────────────────────────────────────────────────────────

func (h k8sResources) Run(context.Context, json.RawMessage) (any, error) {
	out := h.k.apiResources()
	if out == nil {
		return nil, apptasks.Errorf(contract.TaskCodeUnavailable, "Kubernetes API discovery failed")
	}
	return out, nil
}

// ── list ────────────────────────────────────────────────────────────────

func (h k8sList) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	ri, r, err := h.k.resource(p.Kind, p.Namespace)
	if err != nil {
		return nil, err
	}
	list, err := ri.List(ctx, metav1.ListOptions{Limit: 2000, LabelSelector: p.LabelSelector, FieldSelector: p.FieldSelector})
	if err != nil {
		return nil, k8sErr(err)
	}
	out := make([]contract.K8sObjectSummary, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, summarizeObject(r.name, &list.Items[i]))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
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
	ri, r, err := h.k.resource(p.Kind, p.Namespace)
	if err != nil {
		return nil, err
	}
	o, err := ri.Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil {
		return nil, k8sErr(err)
	}
	redacted := clean(o)
	y, err := yaml.Marshal(o.Object)
	if err != nil {
		return nil, err
	}
	return contract.K8sObject{Kind: r.name, Namespace: o.GetNamespace(), Name: o.GetName(), YAML: string(y), Redacted: redacted}, nil
}

// clean strips server bookkeeping and redacts sensitive ConfigMap values /
// container env values. It returns the number of redacted values.
func clean(o *unstructured.Unstructured) int {
	o.SetManagedFields(nil)
	ann := o.GetAnnotations()
	if _, ok := ann["kubectl.kubernetes.io/last-applied-configuration"]; ok {
		delete(ann, "kubectl.kubernetes.io/last-applied-configuration")
		o.SetAnnotations(ann)
	}
	n := 0
	if o.GetKind() == "Secret" && o.GetAPIVersion() == "v1" {
		for _, field := range []string{"data", "stringData"} {
			if data, ok, _ := unstructured.NestedMap(o.Object, field); ok {
				for key := range data {
					data[key] = apptasks.Redacted
					n++
				}
				_ = unstructured.SetNestedMap(o.Object, data, field)
			}
		}
	}
	if o.GetKind() == "ConfigMap" {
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
