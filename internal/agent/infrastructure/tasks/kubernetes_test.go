package tasks

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
	dyn := dynfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		{Version: "v1", Resource: "configmaps"}: "ConfigMapList",
		{Version: "v1", Resource: "pods"}:       "PodList",
	}, cm, pod)
	mapper := meta.NewDefaultRESTMapper(nil)
	return NewKubernetesWith(kfake.NewSimpleClientset(pod.DeepCopy()), dyn, resettable{mapper})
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

func TestK8sApplyRefusesRedactedValues(t *testing.T) {
	k := newK8s(t)
	_, err := run(t, k8sApply{k}, contract.K8sApplyParams{YAML: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app\ndata:\n  DB_PASSWORD: \"••••••••\"\n"})
	if err == nil || !strings.Contains(err.Error(), "redacted") {
		t.Fatalf("redacted apply: %v", err)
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
