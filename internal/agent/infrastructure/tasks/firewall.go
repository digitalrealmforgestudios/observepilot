package tasks

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	apptasks "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/tasks"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Firewall reads and (optionally) changes UFW.
//
// Reading parses /etc/ufw/{ufw.conf,user.rules,user6.rules} and
// /etc/default/ufw instead of running `ufw status` (which requires root), so
// the read path works with only CAP_DAC_READ_SEARCH (capability profile
// "firewall"). Writing runs the ufw binary with validated arguments and no
// shell; it requires root (capability profile "firewall-admin").
type Firewall struct {
	root     string // host filesystem prefix ("" or e.g. /host)
	writable bool   // remote firewall actions enabled in agent.yaml
	bin      string
}

// NewFirewall creates the handler set. root is agent.host_root.
func NewFirewall(root string, writable bool) *Firewall {
	return &Firewall{root: root, writable: writable, bin: "ufw"}
}

// Status returns the read handler.
func (f *Firewall) Status() apptasks.Handler { return firewallStatus{f} }

// Rule returns the add / delete rule handler.
func (f *Firewall) Rule() apptasks.Handler { return firewallRule{f} }

// State returns the enable / disable / reload handler.
func (f *Firewall) State() apptasks.Handler { return firewallState{f} }

type firewallStatus struct{ f *Firewall }
type firewallRule struct{ f *Firewall }
type firewallState struct{ f *Firewall }

func (firewallStatus) Kind() string { return contract.TaskFirewallStatus }
func (firewallRule) Kind() string   { return contract.TaskFirewallRule }
func (firewallState) Kind() string  { return contract.TaskFirewallState }

func (h firewallStatus) Run(ctx context.Context, _ json.RawMessage) (any, error) { return h.f.read() }

func (f *Firewall) path(p string) string { return filepath.Join(f.root, p) }

func (f *Firewall) read() (contract.FirewallStatus, error) {
	st := contract.FirewallStatus{Backend: "ufw", Defaults: map[string]string{}, Rules: []contract.FirewallRule{}, Writable: f.writable}
	conf, err := readKV(f.path("/etc/ufw/ufw.conf"))
	if errors.Is(err, fs.ErrNotExist) {
		if _, lerr := exec.LookPath(f.bin); lerr != nil {
			st.Note = "UFW is not installed on this server."
			return st, nil
		}
	}
	st.Installed = true
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return st, apptasks.Errorf(contract.TaskCodeForbidden, "cannot read %s: %v", f.path("/etc/ufw/ufw.conf"), err)
	}
	st.Active = strings.EqualFold(conf["ENABLED"], "yes")
	st.Logging = strings.ToLower(conf["LOGLEVEL"])
	if def, err := readKV(f.path("/etc/default/ufw")); err == nil {
		st.Defaults["incoming"] = policyName(def["DEFAULT_INPUT_POLICY"])
		st.Defaults["outgoing"] = policyName(def["DEFAULT_OUTPUT_POLICY"])
		st.Defaults["routed"] = policyName(def["DEFAULT_FORWARD_POLICY"])
		st.IPv6 = strings.EqualFold(def["IPV6"], "yes")
	}
	n := 0
	for _, file := range []string{"/etc/ufw/user.rules", "/etc/ufw/user6.rules"} {
		rules, err := parseUserRules(f.path(file), strings.Contains(file, "6"))
		if errors.Is(err, fs.ErrPermission) {
			st.Note = fmt.Sprintf("Permission denied reading %s. Enable the \"firewall\" capability profile (CAP_DAC_READ_SEARCH) to list rules.", file)
			continue
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return st, err
		}
		for _, r := range rules {
			n++
			r.Number = n
			st.Rules = append(st.Rules, r)
		}
	}
	return st, nil
}

func readKV(path string) (map[string]string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out, sc.Err()
}

func policyName(p string) string {
	switch strings.ToUpper(p) {
	case "ACCEPT":
		return "allow"
	case "DROP":
		return "deny"
	case "REJECT":
		return "reject"
	case "":
		return ""
	}
	return strings.ToLower(p)
}

// parseUserRules parses "### tuple ### …" lines of ufw's user rules files:
//
//	### tuple ### allow tcp 22 0.0.0.0/0 any 0.0.0.0/0 in comment=6f7073
//	### tuple ### allow tcp 22 0.0.0.0/0 any 0.0.0.0/0 OpenSSH - in
//	### tuple ### deny udp 53 0.0.0.0/0 any 10.0.0.0/8 in_eth0
func parseUserRules(path string, v6 bool) ([]contract.FirewallRule, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	var out []contract.FirewallRule
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		if r, ok := ParseTuple(sc.Text(), v6); ok {
			out = append(out, r)
		}
	}
	return out, sc.Err()
}

// ParseTuple parses one ufw tuple line.
func ParseTuple(line string, v6 bool) (contract.FirewallRule, bool) {
	const prefix = "### tuple ###"
	if !strings.HasPrefix(line, prefix) {
		return contract.FirewallRule{}, false
	}
	fields := strings.Fields(strings.TrimSpace(strings.TrimPrefix(line, prefix)))
	if len(fields) == 0 {
		return contract.FirewallRule{}, false
	}
	comment := ""
	if last := fields[len(fields)-1]; strings.HasPrefix(last, "comment=") {
		if b, err := hex.DecodeString(strings.TrimPrefix(last, "comment=")); err == nil {
			comment = string(b)
		}
		fields = fields[:len(fields)-1]
	}
	var action, proto, dport, dst, sport, src, dir, dapp string
	switch len(fields) {
	case 7:
		action, proto, dport, dst, sport, src, dir = fields[0], fields[1], fields[2], fields[3], fields[4], fields[5], fields[6]
	case 9:
		action, proto, dport, dst, sport, src, dapp, dir = fields[0], fields[1], fields[2], fields[3], fields[4], fields[5], fields[6], fields[8]
	default:
		return contract.FirewallRule{}, false
	}
	r := contract.FirewallRule{Action: action, Protocol: proto, Port: dport, To: anyAddr(dst), From: anyAddr(src), IPv6: v6, Comment: comment}
	if sport != "any" {
		r.FromPort = sport
	}
	if dapp != "" && dapp != "-" {
		r.Port = strings.ReplaceAll(dapp, "%20", " ") + " (" + dport + ")"
	}
	r.Direction = dir
	if d, iface, ok := strings.Cut(dir, "_"); ok {
		r.Direction, r.Interface = d, iface
	}
	return r, true
}

func anyAddr(a string) string {
	if a == "0.0.0.0/0" || a == "::/0" || a == "any" {
		return "any"
	}
	return a
}

// ── Write path ───────────────────────────────────────────────────────────

var (
	portRe    = regexp.MustCompile(`^\d{1,5}(:\d{1,5})?(,\d{1,5}(:\d{1,5})?){0,14}$`)
	commentRe = regexp.MustCompile(`^[A-Za-z0-9 _.,:/@()+-]{0,64}$`)
)

func (f *Firewall) exec(ctx context.Context, args ...string) (string, error) {
	if os.Geteuid() != 0 {
		return "", apptasks.Errorf(contract.TaskCodeForbidden,
			"changing UFW requires root: enable the \"firewall-admin\" capability profile on this agent (see docs/agent/remote-actions.md)")
	}
	bin, err := exec.LookPath(f.bin)
	if err != nil {
		return "", apptasks.Errorf(contract.TaskCodeUnavailable, "ufw is not installed")
	}
	cmd := exec.CommandContext(ctx, bin, args...) // no shell; arguments validated
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), apptasks.Errorf(contract.TaskCodeFailed, "ufw %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// RuleArgs builds the ufw arguments for a rule (exported for tests).
func RuleArgs(p contract.FirewallRuleParams) ([]string, error) {
	switch p.Action {
	case "allow", "deny", "reject", "limit":
	default:
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "action must be allow, deny, reject or limit")
	}
	dir := p.Direction
	if dir == "" {
		dir = "in"
	}
	if dir != "in" && dir != "out" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "direction must be in or out")
	}
	proto := p.Protocol
	if proto == "" {
		proto = "any"
	}
	if proto != "tcp" && proto != "udp" && proto != "any" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "protocol must be tcp, udp or any")
	}
	if p.Port != "" && !portRe.MatchString(p.Port) {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "port must be a number, a range a:b or a comma-separated list")
	}
	if p.Port != "" && proto == "any" && strings.ContainsAny(p.Port, ":,") {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "port ranges and lists need protocol tcp or udp")
	}
	for _, part := range strings.FieldsFunc(p.Port, func(r rune) bool { return r == ':' || r == ',' }) {
		if n, _ := strconv.Atoi(part); n < 1 || n > 65535 {
			return nil, apptasks.Errorf(contract.TaskCodeInvalid, "port %s out of range", part)
		}
	}
	from, err := addrArg(p.From)
	if err != nil {
		return nil, err
	}
	to, err := addrArg(p.To)
	if err != nil {
		return nil, err
	}
	if !commentRe.MatchString(p.Comment) {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "comment may contain letters, digits and _ . , : / @ ( ) + - (max 64)")
	}
	args := []string{p.Action, dir}
	if proto != "any" {
		args = append(args, "proto", proto)
	}
	args = append(args, "from", from, "to", to)
	if p.Port != "" {
		args = append(args, "port", p.Port)
	}
	if p.Comment != "" && p.Op != "delete" {
		args = append(args, "comment", p.Comment)
	}
	return args, nil
}

func addrArg(a string) (string, error) {
	a = strings.TrimSpace(a)
	if a == "" || a == "any" {
		return "any", nil
	}
	if net.ParseIP(a) != nil {
		return a, nil
	}
	if _, _, err := net.ParseCIDR(a); err == nil {
		return a, nil
	}
	return "", apptasks.Errorf(contract.TaskCodeInvalid, "%q is not an IP address or CIDR", a)
}

// touchesSSH reports whether a port spec includes 22.
func touchesSSH(port string) bool {
	if port == "" {
		return true // all ports
	}
	for _, part := range strings.Split(port, ",") {
		lo, hi, isRange := strings.Cut(part, ":")
		a, _ := strconv.Atoi(lo)
		b := a
		if isRange {
			b, _ = strconv.Atoi(hi)
		}
		if a <= 22 && 22 <= b {
			return true
		}
	}
	return false
}

func (h firewallRule) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.FirewallRuleParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Op != "add" && p.Op != "delete" {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "op must be add or delete")
	}
	args, err := RuleArgs(p)
	if err != nil {
		return nil, err
	}
	incoming := p.Direction == "" || p.Direction == "in"
	blocking := p.Action == "deny" || p.Action == "reject"
	removesAccess := p.Op == "delete" && (p.Action == "allow" || p.Action == "limit")
	if !p.Force && incoming && touchesSSH(p.Port) && ((p.Op == "add" && blocking) || removesAccess) {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "this change may block SSH (port 22) and lock you out of the server; confirm with force to proceed")
	}
	if p.Op == "delete" {
		args = append([]string{"delete"}, args...)
	}
	if _, err := h.f.exec(ctx, args...); err != nil {
		return nil, err
	}
	return h.f.read()
}

func (h firewallState) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.FirewallStateParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	var args []string
	switch p.Op {
	case "enable":
		if !p.Force {
			st, err := h.f.read()
			if err == nil && st.Defaults["incoming"] != "allow" && !allowsSSH(st.Rules) {
				return nil, apptasks.Errorf(contract.TaskCodeInvalid, "no rule allows SSH (port 22): enabling UFW would lock you out; add an allow rule first or confirm with force")
			}
		}
		args = []string{"--force", "enable"}
	case "disable":
		args = []string{"disable"}
	case "reload":
		args = []string{"reload"}
	default:
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "op must be enable, disable or reload")
	}
	if _, err := h.f.exec(ctx, args...); err != nil {
		return nil, err
	}
	return h.f.read()
}

func allowsSSH(rules []contract.FirewallRule) bool {
	for _, r := range rules {
		if (r.Action == "allow" || r.Action == "limit") && r.Direction == "in" && r.Protocol != "udp" {
			port := r.Port
			if i := strings.Index(port, "("); i >= 0 { // app profile "OpenSSH (22)"
				port = strings.Trim(port[i:], "()")
			}
			if port == "any" || touchesSSH(port) {
				return true
			}
		}
	}
	return false
}
