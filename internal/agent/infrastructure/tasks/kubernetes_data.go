package tasks

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"sort"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	apptasks "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/tasks"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Key-value access to ConfigMaps and Secrets for the dashboard's data
// editor. Changes go through k8s.data, which only touches the keys it is
// given: values the user never saw (hidden Secret values, redacted
// ConfigMap values) stay as they are without travelling back to the agent.

var dataKey = regexp.MustCompile(`^[-._a-zA-Z0-9]+$`)

// dataKind normalizes kind to configmap or secret.
func (k *Kubernetes) dataKind(kind string) (string, error) {
	switch a, _ := aliasFor(kind); a {
	case "configmap":
		return a, nil
	case "secret":
		if !k.secrets {
			return "", errSecrets
		}
		return a, nil
	}
	return "", apptasks.Errorf(contract.TaskCodeInvalid, "key-value data is supported for configmap and secret")
}

// ── k8s.data.get ────────────────────────────────────────────────────────

func (h k8sDataGet) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	return h.k.readData(ctx, p, false)
}

// ── k8s.secret.get (privileged: operate permission, audited) ────────────

func (h k8sSecretGet) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sRef
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if !h.k.secrets {
		return nil, errSecrets
	}
	p.Kind = "secret"
	return h.k.readData(ctx, p, true)
}

func (k *Kubernetes) readData(ctx context.Context, p contract.K8sRef, reveal bool) (contract.K8sData, error) {
	kind, err := k.dataKind(p.Kind)
	if err != nil {
		return contract.K8sData{}, err
	}
	if p.Namespace == "" || p.Name == "" {
		return contract.K8sData{}, apptasks.Errorf(contract.TaskCodeInvalid, "namespace and name are required")
	}
	if kind == "configmap" {
		cm, err := k.cs.CoreV1().ConfigMaps(p.Namespace).Get(ctx, p.Name, metav1.GetOptions{})
		if err != nil {
			return contract.K8sData{}, k8sErr(err)
		}
		return configMapData(cm), nil
	}
	sec, err := k.cs.CoreV1().Secrets(p.Namespace).Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil {
		return contract.K8sData{}, k8sErr(err)
	}
	return secretData(sec, reveal), nil
}

func configMapData(cm *corev1.ConfigMap) contract.K8sData {
	out := contract.K8sData{Kind: "configmap", Namespace: cm.Namespace, Name: cm.Name, ResourceVersion: cm.ResourceVersion, Immutable: cm.Immutable != nil && *cm.Immutable}
	for key, v := range cm.Data {
		e := contract.K8sDataEntry{Key: key, Value: v, Size: len(v)}
		if nv, changed := apptasks.RedactValue(key, v); changed {
			e.Value, e.Redacted = nv, true
		}
		out.Entries = append(out.Entries, e)
	}
	for key, b := range cm.BinaryData {
		out.Entries = append(out.Entries, contract.K8sDataEntry{Key: key, Value: base64.StdEncoding.EncodeToString(b), Binary: true, Size: len(b)})
	}
	sortEntries(out.Entries)
	return out
}

func secretData(sec *corev1.Secret, reveal bool) contract.K8sData {
	out := contract.K8sData{Kind: "secret", Namespace: sec.Namespace, Name: sec.Name, Type: string(sec.Type), ResourceVersion: sec.ResourceVersion, Immutable: sec.Immutable != nil && *sec.Immutable}
	for key, b := range sec.Data {
		e := contract.K8sDataEntry{Key: key, Size: len(b)}
		switch {
		case !reveal:
			e.Hidden = true
		case utf8.Valid(b):
			e.Value = string(b)
		default:
			e.Value, e.Binary = base64.StdEncoding.EncodeToString(b), true
		}
		out.Entries = append(out.Entries, e)
	}
	sortEntries(out.Entries)
	return out
}

func sortEntries(e []contract.K8sDataEntry) {
	sort.Slice(e, func(i, j int) bool { return e[i].Key < e[j].Key })
}

// ── k8s.data (write) ────────────────────────────────────────────────────

func (h k8sData) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.K8sDataParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	kind, err := h.k.dataKind(p.Kind)
	if err != nil {
		return nil, err
	}
	if p.Namespace == "" || p.Name == "" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "namespace and name are required")
	}
	if len(p.Set)+len(p.SetBinary)+len(p.Delete) == 0 {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "nothing to change")
	}
	binary := map[string][]byte{}
	for key, v := range p.SetBinary {
		b, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return nil, apptasks.Errorf(contract.TaskCodeInvalid, "key %s: set_binary values must be base64", key)
		}
		binary[key] = b
	}
	for _, keys := range [][]string{mapKeys(p.Set), mapKeys(p.SetBinary), p.Delete} {
		for _, key := range keys {
			if len(key) > 253 || !dataKey.MatchString(key) {
				return nil, apptasks.Errorf(contract.TaskCodeInvalid, "invalid key %q (letters, digits, '-', '_' and '.' only)", key)
			}
		}
	}
	for key, v := range p.Set {
		if v == apptasks.Redacted {
			return nil, apptasks.Errorf(contract.TaskCodeInvalid, "key %s: the value is the redaction placeholder; leave the key out to keep it", key)
		}
	}
	opts := metav1.UpdateOptions{FieldManager: FieldManager}
	if p.DryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	checkRV := func(rv string) error {
		if p.ResourceVersion != "" && rv != p.ResourceVersion {
			return apptasks.Errorf(contract.TaskCodeInvalid, "%s %s/%s changed since it was loaded (resourceVersion %s, now %s): reload and edit again", kind, p.Namespace, p.Name, p.ResourceVersion, rv)
		}
		return nil
	}
	var out contract.K8sData
	if kind == "configmap" {
		cms := h.k.cs.CoreV1().ConfigMaps(p.Namespace)
		cm, err := cms.Get(ctx, p.Name, metav1.GetOptions{})
		if err != nil {
			return nil, k8sErr(err)
		}
		if err := checkRV(cm.ResourceVersion); err != nil {
			return nil, err
		}
		if cm.Data == nil {
			cm.Data = map[string]string{}
		}
		if cm.BinaryData == nil {
			cm.BinaryData = map[string][]byte{}
		}
		for key, v := range p.Set {
			delete(cm.BinaryData, key)
			cm.Data[key] = v
		}
		for key, b := range binary {
			delete(cm.Data, key)
			cm.BinaryData[key] = b
		}
		for _, key := range p.Delete {
			delete(cm.Data, key)
			delete(cm.BinaryData, key)
		}
		updated, err := cms.Update(ctx, cm, opts)
		if err != nil {
			return nil, k8sErr(err)
		}
		out = configMapData(updated)
	} else {
		secs := h.k.cs.CoreV1().Secrets(p.Namespace)
		sec, err := secs.Get(ctx, p.Name, metav1.GetOptions{})
		if err != nil {
			return nil, k8sErr(err)
		}
		if err := checkRV(sec.ResourceVersion); err != nil {
			return nil, err
		}
		if sec.Data == nil {
			sec.Data = map[string][]byte{}
		}
		sec.StringData = nil
		for key, v := range p.Set {
			sec.Data[key] = []byte(v)
		}
		for key, b := range binary {
			sec.Data[key] = b
		}
		for _, key := range p.Delete {
			delete(sec.Data, key)
		}
		updated, err := secs.Update(ctx, sec, opts)
		if err != nil {
			return nil, k8sErr(err)
		}
		out = secretData(updated, false)
	}
	out.DryRun = p.DryRun
	out.Message = "saved"
	if p.DryRun {
		out.Message = "dry-run OK (server-side validation passed, nothing changed)"
	}
	return out, nil
}

func mapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
