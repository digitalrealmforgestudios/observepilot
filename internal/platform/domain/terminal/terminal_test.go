package terminal

import (
	"strings"
	"testing"
)

func TestNormalizeHost(t *testing.T) {
	ok := map[string]string{
		"10.8.0.5":            "10.8.0.5", // VPN (WireGuard / OpenVPN)
		"192.168.1.20":        "192.168.1.20",
		"172.16.4.9":          "172.16.4.9",
		"100.64.0.7":          "100.64.0.7", // CGNAT / Tailscale
		" 203.0.113.10 ":      "203.0.113.10",
		"fd00::12":            "fd00::12",
		"[2001:db8::1]":       "2001:db8::1",
		"fe80::1%wg0":         "fe80::1%wg0",
		"db-01.internal":      "db-01.internal",
		"web_01.corp.lan":     "web_01.corp.lan",
		"server.example.com.": "server.example.com.",
		"localhost":           "localhost",
	}
	for in, want := range ok {
		got, err := NormalizeHost(in)
		if err != nil || got != want {
			t.Errorf("NormalizeHost(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]string{
		"":              "required",
		"10.8.0.5:2222": "Port field",
		"10.8.0.0/24":   "CIDR",
		"root@10.0.0.1": "Username",
		"bad host":      "invalid",
		"-x.example":    "invalid",
	}
	for in, hint := range bad {
		if _, err := NormalizeHost(in); err == nil || !strings.Contains(err.Error(), hint) {
			t.Errorf("NormalizeHost(%q) error = %v; want hint %q", in, err, hint)
		}
	}
}

func TestAddress(t *testing.T) {
	for _, tc := range []struct {
		host string
		port int
		want string
	}{
		{"10.8.0.5", 22, "10.8.0.5:22"},
		{"10.8.0.5", 2222, "10.8.0.5:2222"},
		{"fd00::12", 22, "[fd00::12]:22"},
		{"fe80::1%wg0", 2200, "[fe80::1%wg0]:2200"},
		{"db.internal", 60022, "db.internal:60022"},
	} {
		if got := (Credential{Host: tc.host, Port: tc.port}).Address(); got != tc.want {
			t.Errorf("Address(%s, %d) = %s, want %s", tc.host, tc.port, got, tc.want)
		}
	}
}
