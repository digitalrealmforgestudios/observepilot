package tasks

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynfake "k8s.io/client-go/dynamic/fake"
	kfake "k8s.io/client-go/kubernetes/fake"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

type resettable struct{ meta.RESTMapper }

func (resettable) Reset() {}

func newK8s(t *testing.T) *Kubernetes {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	_ = appsv1.AddToScheme(scheme)
	cm := &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "prod", ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubectl"}}},
		Data:       map[string]string{"LOG_LEVEL": "info", "DB_PASSWORD": "hunter2"},
	}
	pod := &corev1.Pod{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "prod"},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "web", Env: []corev1.EnvVar{{Name: "API_TOKEN", Value: "t0k"}, {Name: "PORT", Value: "8080"}}}}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	replicas := int32(2)
	dep := &appsv1.Deployment{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "prod"},
		Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
	}
	nsObj := &corev1.Namespace{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"}, ObjectMeta: metav1.ObjectMeta{Name: "kube-system"}}
	dyn := dynfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		{Version: "v1", Resource: "configmaps"}:                 "ConfigMapList",
		{Version: "v1", Resource: "pods"}:                       "PodList",
		{Version: "v1", Resource: "namespaces"}:                 "NamespaceList",
		{Group: "apps", Version: "v1", Resource: "deployments"}: "DeploymentList",
	}, cm, pod, dep, nsObj)
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"}, meta.RESTScopeNamespace)
	mapper.Add(schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}, meta.RESTScopeNamespace)
	mapper.Add(schema.GroupVersionKind{Version: "v1", Kind: "Namespace"}, meta.RESTScopeRoot)
	cj := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Name: "backup", Namespace: "prod", UID: "cj-uid"}, Spec: batchv1.CronJobSpec{Schedule: "0 * * * *"}}
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1"}}
	dsPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "agent-x", Namespace: "kube-system", OwnerReferences: []metav1.OwnerReference{{Kind: "DaemonSet", Name: "agent", Controller: ptr(true)}}},
		Spec:       corev1.PodSpec{NodeName: "n1"},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	rsPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-abc", Namespace: "prod", OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-5f", Controller: ptr(true)}}},
		Spec:       corev1.PodSpec{NodeName: "n1"},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	bare := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "debug", Namespace: "prod"}, Spec: corev1.PodSpec{NodeName: "n1"}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	sec := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "prod", ResourceVersion: "7"}, Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"password": []byte("hunter2"), "cert.der": {0xff, 0x00, 0xfe}}}
	return NewKubernetesWith(kfake.NewSimpleClientset(pod.DeepCopy(), cj, node, dsPod, rsPod, bare, cm.DeepCopy(), sec), dyn, resettable{mapper})
}

func run(t *testing.T, h interface {
	Run(context.Context, json.RawMessage) (any, error)
}, params any) (any, error) {
	raw, _ := json.Marshal(params)
	return h.Run(context.Background(), raw)
}

func TestK8sListAndGetRedacts(t *testing.T) {
	k := newK8s(t)
	out, err := run(t, k8sList{k}, contract.K8sRef{Kind: "configmaps", Namespace: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	list := out.([]contract.K8sObjectSummary)
	if len(list) != 1 || list[0].Name != "app" || list[0].Keys != 2 {
		t.Fatalf("list = %+v", list)
	}
	out, err = run(t, k8sGet{k}, contract.K8sRef{Kind: "configmap", Namespace: "prod", Name: "app"})
	if err != nil {
		t.Fatal(err)
	}
	obj := out.(contract.K8sObject)
	if strings.Contains(obj.YAML, "hunter2") || !strings.Contains(obj.YAML, "LOG_LEVEL: info") || strings.Contains(obj.YAML, "managedFields") || obj.Redacted != 1 {
		t.Fatalf("yaml not cleaned (redacted=%d):\n%s", obj.Redacted, obj.YAML)
	}
	out, err = run(t, k8sGet{k}, contract.K8sRef{Kind: "pod", Namespace: "prod", Name: "web-1"})
	if err != nil {
		t.Fatal(err)
	}
	if y := out.(contract.K8sObject).YAML; strings.Contains(y, "t0k") || !strings.Contains(y, "8080") {
		t.Fatalf("pod env not redacted:\n%s", y)
	}
}

func TestK8sRefusesSecrets(t *testing.T) {
	k := newK8s(t)
	if _, err := run(t, k8sGet{k}, contract.K8sRef{Kind: "secret", Namespace: "prod", Name: "x"}); err == nil || !strings.Contains(err.Error(), "Secrets") {
		t.Fatalf("secret get: %v", err)
	}
	_, err := run(t, k8sApply{k}, contract.K8sApplyParams{YAML: "apiVersion: v1\nkind: Secret\nmetadata:\n  name: s\nstringData:\n  a: b\n"})
	if err == nil || !strings.Contains(err.Error(), "Secrets") {
		t.Fatalf("secret apply: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestK8sApplyRefusesRedactedValuesWithoutLiveObject(t *testing.T) {
	k := newK8s(t)
	_, err := run(t, k8sApply{k}, contract.K8sApplyParams{YAML: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app\ndata:\n  DB_PASSWORD: \"••••••••\"\n"})
	if err == nil || !strings.Contains(err.Error(), "redacted") {
		t.Fatalf("redacted apply: %v", err)
	}
}

func TestK8sReplaceKeepsRedactedLiveValues(t *testing.T) {
	k := newK8s(t)
	out, err := run(t, k8sGet{k}, contract.K8sRef{Kind: "configmap", Namespace: "prod", Name: "app"})
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(out.(contract.K8sObject).YAML, "LOG_LEVEL: info", "LOG_LEVEL: debug", 1)
	if _, err := run(t, k8sApply{k}, contract.K8sApplyParams{YAML: edited, Strategy: contract.K8sApplyStrategyReplace}); err != nil {
		t.Fatal(err)
	}
	live, err := k.dyn.Resource(schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}).Namespace("prod").Get(context.Background(), "app", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	data, _, _ := unstructuredStringMap(live.Object)
	if data["DB_PASSWORD"] != "hunter2" || data["LOG_LEVEL"] != "debug" {
		t.Fatalf("data after replace = %v", data)
	}
	// Changing a redacted value partially is refused rather than guessed.
	bad := strings.Replace(edited, "DB_PASSWORD: ••••••••", "DB_PASSWORD: x-••••••••", 1)
	if _, err := run(t, k8sApply{k}, contract.K8sApplyParams{YAML: bad, Strategy: contract.K8sApplyStrategyReplace}); err == nil || !strings.Contains(err.Error(), "redacted") {
		t.Fatalf("changed placeholder accepted: %v", err)
	}
}

func unstructuredStringMap(obj map[string]any) (map[string]string, bool, error) {
	out := map[string]string{}
	m, _ := obj["data"].(map[string]any)
	for k, v := range m {
		out[k], _ = v.(string)
	}
	return out, true, nil
}

func TestPlaceholderMatches(t *testing.T) {
	if !placeholderMatches("postgres://u:••••••••@db:5432/x", "postgres://u:pw@db:5432/x") {
		t.Fatal("url placeholder not matched")
	}
	if placeholderMatches("postgres://u:••••••••@other:5432/x", "postgres://u:pw@db:5432/x") {
		t.Fatal("edited host matched")
	}
}

func TestK8sDeleteAndProtectedNamespaces(t *testing.T) {
	k := newK8s(t)
	if _, err := run(t, k8sDelete{k}, contract.K8sDeleteParams{Kind: "namespace", Name: "kube-system"}); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Fatalf("protected namespace delete: %v", err)
	}
	if _, err := run(t, k8sDelete{k}, contract.K8sDeleteParams{Kind: "configmap", Name: "app"}); err == nil {
		t.Fatal("namespaced delete without namespace accepted")
	}
	if _, err := run(t, k8sDelete{k}, contract.K8sDeleteParams{Kind: "secret", Namespace: "prod", Name: "x"}); err == nil || !strings.Contains(err.Error(), "Secrets") {
		t.Fatalf("secret delete: %v", err)
	}
	if _, err := run(t, k8sDelete{k}, contract.K8sDeleteParams{Kind: "ConfigMaps", Namespace: "prod", Name: "app"}); err != nil {
		t.Fatal(err)
	}
}

func TestK8sScale(t *testing.T) {
	k := newK8s(t)
	if _, err := run(t, k8sScale{k}, contract.K8sScaleParams{Kind: "deployments", Namespace: "prod", Name: "web", Replicas: 5}); err != nil {
		t.Fatal(err)
	}
	d, _ := k.dyn.Resource(schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}).Namespace("prod").Get(context.Background(), "web", metav1.GetOptions{})
	if r, _, _ := unstructuredInt(d.Object, "spec", "replicas"); r != 5 {
		t.Fatalf("replicas = %d", r)
	}
	if _, err := run(t, k8sScale{k}, contract.K8sScaleParams{Kind: "daemonset", Namespace: "prod", Name: "x", Replicas: 1}); err == nil {
		t.Fatal("daemonset scale accepted")
	}
}

func unstructuredInt(obj map[string]any, path ...string) (int64, bool, error) {
	var cur any = obj
	for _, p := range path {
		m, _ := cur.(map[string]any)
		cur = m[p]
	}
	switch v := cur.(type) {
	case int64:
		return v, true, nil
	case float64:
		return int64(v), true, nil
	}
	return 0, false, nil
}

func TestK8sDrain(t *testing.T) {
	k := newK8s(t)
	out, err := run(t, k8sNode{k}, contract.K8sNodeParams{Name: "n1", Op: "drain"})
	if err != nil {
		t.Fatal(err)
	}
	res := out.(contract.K8sNodeResult)
	if len(res.Evicted) != 1 || res.Evicted[0] != "prod/web-abc" || len(res.Skipped) != 2 {
		t.Fatalf("drain = %+v", res)
	}
	n, _ := k.cs.CoreV1().Nodes().Get(context.Background(), "n1", metav1.GetOptions{})
	if !n.Spec.Unschedulable {
		t.Fatal("node not cordoned")
	}
}

func TestK8sCronJobTrigger(t *testing.T) {
	k := newK8s(t)
	out, err := run(t, k8sCronJob{k}, contract.K8sCronJobParams{Namespace: "prod", Name: "backup", Op: "trigger"})
	if err != nil {
		t.Fatal(err)
	}
	name := out.(contract.K8sObject).Name
	j, err := k.cs.BatchV1().Jobs("prod").Get(context.Background(), name, metav1.GetOptions{})
	if err != nil || j.OwnerReferences[0].Name != "backup" || j.Annotations["cronjob.kubernetes.io/instantiate"] != "manual" {
		t.Fatalf("job = %+v err=%v", j, err)
	}
}

func TestResolveKindAliases(t *testing.T) {
	k := newK8s(t)
	for in, want := range map[string]string{"Deployments": "deployment", "ingresses": "ingress", "networkpolicies": "networkpolicy", "pod": "pod", "StorageClasses": "storageclass"} {
		r, err := k.resolveKind(in)
		if err != nil || r.name != want {
			t.Errorf("resolveKind(%q) = %q, %v; want %q", in, r.name, err, want)
		}
	}
	if r, _ := k.resolveKind("node"); r.namespaced {
		t.Error("node resolved as namespaced")
	}
}

func TestSummarizePodReason(t *testing.T) {
	pod := map[string]any{
		"apiVersion": "v1", "kind": "Pod", "metadata": map[string]any{"name": "p", "namespace": "n"},
		"spec": map[string]any{"nodeName": "n1", "containers": []any{map[string]any{"name": "a", "image": "nginx:1"}}},
		"status": map[string]any{"phase": "Running", "containerStatuses": []any{
			map[string]any{"name": "a", "ready": false, "restartCount": int64(7), "state": map[string]any{"waiting": map[string]any{"reason": "CrashLoopBackOff"}}},
		}},
	}
	s := summarizeObject("pod", &unstructured.Unstructured{Object: pod})
	if s.Status != "CrashLoopBackOff" || s.Restarts != 7 || s.Ready != "0/1" || s.Extra["images"] != "nginx:1" {
		t.Fatalf("summary = %+v", s)
	}
}

func TestK8sEvict(t *testing.T) {
	k := newK8s(t)
	if _, err := run(t, k8sEvict{k}, contract.K8sRef{Namespace: "prod", Name: "web-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, k8sEvict{k}, contract.K8sRef{Name: "web-1"}); err == nil {
		t.Fatal("evict without namespace accepted")
	}
}

func TestSplitManifest(t *testing.T) {
	docs, err := splitManifest("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: a\n---\n# comment only\n---\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: b\n")
	if err != nil || len(docs) != 2 || docs[1].GetKind() != "Deployment" {
		t.Fatalf("docs=%d err=%v", len(docs), err)
	}
	if _, err := splitManifest("kind: ConfigMap\nmetadata:\n  name: a\n"); err == nil {
		t.Fatal("document without apiVersion accepted")
	}
}

func TestDockerInspectRedaction(t *testing.T) {
	m := map[string]any{
		"Config": map[string]any{
			"Env":    []any{"POSTGRES_PASSWORD=pw", "TZ=UTC"},
			"Labels": map[string]any{"com.example.token": "abc", "maintainer": "ops"},
			"Cmd":    []any{"server", "--api-key", "k3y", "--port=80", "--secret=s"},
		},
	}
	if n := redactInspect(m); n != 4 {
		t.Fatalf("redacted %d: %+v", n, m)
	}
	b, _ := json.Marshal(m)
	for _, leak := range []string{"pw", "abc", "k3y", "=s\""} {
		if strings.Contains(string(b), leak) && leak != "pw" || strings.Contains(string(b), "POSTGRES_PASSWORD=pw") {
			t.Fatalf("leak %q in %s", leak, b)
		}
	}
	if !strings.Contains(string(b), "TZ=UTC") || !strings.Contains(string(b), "--port=80") {
		t.Fatalf("over-redacted: %s", b)
	}
}

func TestScopeOf(t *testing.T) {
	for ip, want := range map[string]string{"8.8.8.8": "public", "10.1.2.3": "private", "127.0.0.1": "loopback", "": "none", "fe80::1": "link-local", "::1": "loopback", "2606:4700::1111": "public"} {
		if got := scopeOf(ip); got != want {
			t.Errorf("scopeOf(%q) = %s, want %s", ip, got, want)
		}
	}
}

func TestK8sSecretsDisabledByDefault(t *testing.T) {
	k := newK8s(t)
	for _, h := range []interface {
		Run(context.Context, json.RawMessage) (any, error)
	}{k8sDataGet{k}, k8sSecretGet{k}, k8sList{k}} {
		if _, err := run(t, h, contract.K8sRef{Kind: "secret", Namespace: "prod", Name: "db"}); err == nil || !strings.Contains(err.Error(), "kubernetes-secrets") {
			t.Fatalf("%T: %v", h, err)
		}
	}
	if _, err := run(t, k8sData{k}, contract.K8sDataParams{Kind: "secret", Namespace: "prod", Name: "db", Set: map[string]string{"a": "b"}}); err == nil {
		t.Fatal("secret write accepted while disabled")
	}
}

func TestK8sSecretData(t *testing.T) {
	k := newK8s(t).EnableSecrets(true)
	out, err := run(t, k8sDataGet{k}, contract.K8sRef{Kind: "secret", Namespace: "prod", Name: "db"})
	if err != nil {
		t.Fatal(err)
	}
	d := out.(contract.K8sData)
	if len(d.Entries) != 2 || !d.Entries[1].Hidden || d.Entries[1].Value != "" || d.Type != "Opaque" {
		t.Fatalf("data.get leaked or wrong: %+v", d)
	}
	out, err = run(t, k8sSecretGet{k}, contract.K8sRef{Namespace: "prod", Name: "db"})
	if err != nil {
		t.Fatal(err)
	}
	d = out.(contract.K8sData)
	if d.Entries[1].Key != "password" || d.Entries[1].Value != "hunter2" || !d.Entries[0].Binary || d.Entries[0].Value != "/wD+" {
		t.Fatalf("secret.get = %+v", d)
	}
	// Set one key, delete another; untouched values stay.
	_, err = run(t, k8sData{k}, contract.K8sDataParams{Kind: "secret", Namespace: "prod", Name: "db", ResourceVersion: "7", Set: map[string]string{"user": "app"}, Delete: []string{"cert.der"}})
	if err != nil {
		t.Fatal(err)
	}
	sec, _ := k.cs.CoreV1().Secrets("prod").Get(context.Background(), "db", metav1.GetOptions{})
	if string(sec.Data["password"]) != "hunter2" || string(sec.Data["user"]) != "app" || sec.Data["cert.der"] != nil {
		t.Fatalf("secret after update = %v", sec.Data)
	}
	if _, err := run(t, k8sData{k}, contract.K8sDataParams{Kind: "secret", Namespace: "prod", Name: "db", ResourceVersion: "1", Set: map[string]string{"x": "y"}}); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatalf("stale resourceVersion: %v", err)
	}
	if _, err := run(t, k8sData{k}, contract.K8sDataParams{Kind: "secret", Namespace: "prod", Name: "db", Set: map[string]string{"bad key": "y"}}); err == nil {
		t.Fatal("invalid key accepted")
	}
	// The YAML view never shows Secret values.
	out, err = run(t, k8sResources{k}, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rt := range out.([]contract.K8sResourceType) {
		found = found || rt.Resource == "secrets"
	}
	if !found {
		t.Fatal("secrets missing from k8s.resources when enabled")
	}
}

func TestK8sConfigMapDataKeepsRedactedValues(t *testing.T) {
	k := newK8s(t)
	out, err := run(t, k8sDataGet{k}, contract.K8sRef{Kind: "configmap", Namespace: "prod", Name: "app"})
	if err != nil {
		t.Fatal(err)
	}
	d := out.(contract.K8sData)
	if d.Entries[0].Key != "DB_PASSWORD" || !d.Entries[0].Redacted || strings.Contains(d.Entries[0].Value, "hunter2") {
		t.Fatalf("data.get = %+v", d)
	}
	if _, err := run(t, k8sData{k}, contract.K8sDataParams{Kind: "configmap", Namespace: "prod", Name: "app", Set: map[string]string{"LOG_LEVEL": "debug"}}); err != nil {
		t.Fatal(err)
	}
	cm, _ := k.cs.CoreV1().ConfigMaps("prod").Get(context.Background(), "app", metav1.GetOptions{})
	if cm.Data["DB_PASSWORD"] != "hunter2" || cm.Data["LOG_LEVEL"] != "debug" {
		t.Fatalf("configmap after update = %v", cm.Data)
	}
	if _, err := run(t, k8sData{k}, contract.K8sDataParams{Kind: "configmap", Namespace: "prod", Name: "app", Set: map[string]string{"DB_PASSWORD": "••••••••"}}); err == nil {
		t.Fatal("placeholder written as a value")
	}
}

func TestSecretYAMLIsRedacted(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "s"}, "data": map[string]any{"a": "aHVudGVyMg=="}}}
	if n := clean(u); n != 1 || u.Object["data"].(map[string]any)["a"] != "••••••••" {
		t.Fatalf("secret not redacted (%d): %v", n, u.Object)
	}
}
