package tasks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	apptasks "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/tasks"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func TestParseTuple(t *testing.T) {
	cases := []struct {
		line string
		want contract.FirewallRule
	}{
		{"### tuple ### allow tcp 22 0.0.0.0/0 any 0.0.0.0/0 in", contract.FirewallRule{Action: "allow", Protocol: "tcp", Port: "22", To: "any", From: "any", Direction: "in"}},
		{"### tuple ### deny udp 53 0.0.0.0/0 any 10.0.0.0/8 in_eth0 comment=646e73", contract.FirewallRule{Action: "deny", Protocol: "udp", Port: "53", To: "any", From: "10.0.0.0/8", Direction: "in", Interface: "eth0", Comment: "dns"}},
		{"### tuple ### allow tcp 22 0.0.0.0/0 any 0.0.0.0/0 OpenSSH - in", contract.FirewallRule{Action: "allow", Protocol: "tcp", Port: "OpenSSH (22)", To: "any", From: "any", Direction: "in"}},
		{"### tuple ### limit tcp 8000:8100 ::/0 any ::/0 in", contract.FirewallRule{Action: "limit", Protocol: "tcp", Port: "8000:8100", To: "any", From: "any", Direction: "in", IPv6: true}},
	}
	for _, c := range cases {
		got, ok := ParseTuple(c.line, c.want.IPv6)
		if !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseTuple(%q) = %+v, %v; want %+v", c.line, got, ok, c.want)
		}
	}
	for _, bad := range []string{"", "### tuple ###", "-A ufw-user-input -p tcp --dport 22 -j ACCEPT"} {
		if _, ok := ParseTuple(bad, false); ok {
			t.Errorf("ParseTuple(%q) accepted", bad)
		}
	}
}

func TestRuleArgs(t *testing.T) {
	got, err := RuleArgs(contract.FirewallRuleParams{Op: "add", Action: "allow", Protocol: "tcp", Port: "443", From: "10.0.0.0/8", Comment: "https lb"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"allow", "in", "proto", "tcp", "from", "10.0.0.0/8", "to", "any", "port", "443", "comment", "https lb"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
	bad := []contract.FirewallRuleParams{
		{Action: "allow; rm -rf /", Port: "22"},
		{Action: "allow", Port: "22; reboot"},
		{Action: "allow", Port: "70000", Protocol: "tcp"},
		{Action: "allow", Port: "8000:8100"}, // range without protocol
		{Action: "allow", From: "evil.example.com"},
		{Action: "allow", Comment: "$(id)"},
		{Action: "allow", Direction: "sideways"},
	}
	for _, p := range bad {
		if _, err := RuleArgs(p); err == nil {
			t.Errorf("RuleArgs(%+v) accepted", p)
		}
	}
}

func TestSSHGuard(t *testing.T) {
	h := firewallRule{NewFirewall(t.TempDir(), true)}
	for _, p := range []contract.FirewallRuleParams{
		{Op: "add", Action: "deny", Protocol: "tcp", Port: "22"},
		{Op: "add", Action: "deny", Protocol: "tcp", Port: "1:1024"},
		{Op: "delete", Action: "allow", Protocol: "tcp", Port: "22"},
	} {
		raw, _ := json.Marshal(p)
		_, err := h.Run(context.Background(), raw)
		var te *apptasks.Error
		if err == nil || !strings.Contains(err.Error(), "lock you out") {
			t.Errorf("%+v: expected SSH guard, got %v", p, err)
		} else if !asTaskErr(err, &te) || te.Code != contract.TaskCodeInvalid {
			t.Errorf("guard error not classified: %v", err)
		}
	}
}

func asTaskErr(err error, te **apptasks.Error) bool {
	e, ok := err.(*apptasks.Error)
	*te = e
	return ok
}

func TestFirewallStatusFromFiles(t *testing.T) {
	root := t.TempDir()
	write := func(p, s string) {
		full := filepath.Join(root, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("/etc/ufw/ufw.conf", "ENABLED=yes\nLOGLEVEL=low\n")
	write("/etc/default/ufw", "IPV6=yes\nDEFAULT_INPUT_POLICY=\"DROP\"\nDEFAULT_OUTPUT_POLICY=\"ACCEPT\"\nDEFAULT_FORWARD_POLICY=\"DROP\"\n")
	write("/etc/ufw/user.rules", "*filter\n### tuple ### allow tcp 22 0.0.0.0/0 any 0.0.0.0/0 in\n-A ufw-user-input -p tcp --dport 22 -j ACCEPT\n### tuple ### allow udp 51820 0.0.0.0/0 any 0.0.0.0/0 in comment=7767\nCOMMIT\n")
	write("/etc/ufw/user6.rules", "### tuple ### allow tcp 22 ::/0 any ::/0 in\n")
	st, err := NewFirewall(root, false).read()
	if err != nil {
		t.Fatal(err)
	}
	if !st.Installed || !st.Active || st.Defaults["incoming"] != "deny" || st.Defaults["outgoing"] != "allow" || !st.IPv6 || st.Logging != "low" {
		t.Fatalf("status = %+v", st)
	}
	if len(st.Rules) != 3 || st.Rules[1].Comment != "wg" || st.Rules[1].Protocol != "udp" || !st.Rules[2].IPv6 || st.Rules[2].Number != 3 {
		t.Fatalf("rules = %+v", st.Rules)
	}
	if !allowsSSH(st.Rules) {
		t.Fatal("allowsSSH = false")
	}
}

func TestWriteRequiresRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root")
	}
	h := firewallRule{NewFirewall(t.TempDir(), true)}
	raw, _ := json.Marshal(contract.FirewallRuleParams{Op: "add", Action: "allow", Protocol: "tcp", Port: "8080"})
	_, err := h.Run(context.Background(), raw)
	if err == nil || !strings.Contains(err.Error(), "firewall-admin") {
		t.Fatalf("expected root requirement, got %v", err)
	}
}
