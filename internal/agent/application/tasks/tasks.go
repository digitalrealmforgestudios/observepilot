// Package tasks runs on-demand tasks requested by the platform over the
// control stream: read-only inspections (container inspect, connections,
// firewall rules, Kubernetes YAML) and opt-in write actions (firewall rules,
// Kubernetes evict / apply / restart).
//
// Write actions are refused unless enabled in the LOCAL agent.yaml
// (actions.enabled + actions.allow). Remote configuration can never enable
// them, so a compromised platform cannot grant itself new powers.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Handler implements one task kind.
type Handler interface {
	Kind() string
	Run(ctx context.Context, params json.RawMessage) (any, error)
}

// Error is a classified task error (contract.TaskCode*).
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// Errorf builds a classified error.
func Errorf(code, format string, args ...any) error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// Policy decides whether an action group may run.
type Policy interface {
	Allows(group string) bool
}

// Runner dispatches tasks to handlers.
type Runner struct {
	log      *zap.Logger
	mode     string
	policy   Policy
	enabled  bool
	allow    []string
	handlers map[string]Handler
}

// NewRunner creates a runner. enabled / allow are reported to the platform.
func NewRunner(log *zap.Logger, mode string, policy Policy, enabled bool, allow []string) *Runner {
	return &Runner{log: log, mode: mode, policy: policy, enabled: enabled, allow: allow, handlers: map[string]Handler{}}
}

// Register adds handlers (nil handlers are ignored).
func (r *Runner) Register(hs ...Handler) {
	for _, h := range hs {
		if h != nil {
			r.handlers[h.Kind()] = h
		}
	}
}

// Run executes a task and always returns a result (errors are encoded).
func (r *Runner) Run(ctx context.Context, t contract.AgentTask) contract.AgentTaskResult {
	if t.Kind == contract.TaskAgentActions {
		return encode(r.actions(), nil)
	}
	h, ok := r.handlers[t.Kind]
	if !ok {
		return contract.AgentTaskResult{Code: contract.TaskCodeUnsupported, Error: fmt.Sprintf("this agent (mode %s) does not support %q — upgrade the agent or use the right collector", r.mode, t.Kind)}
	}
	if group, write := contract.WriteTasks[t.Kind]; write && !r.policy.Allows(group) {
		return contract.AgentTaskResult{Code: contract.TaskCodeForbidden, Error: fmt.Sprintf(
			"remote %s actions are disabled on this agent; enable them in agent.yaml (actions.enabled: true, actions.allow: [%s]) and grant the required privileges", group, group)}
	}
	timeout := time.Duration(t.TimeoutSeconds) * time.Second
	if timeout <= 0 || timeout > 2*time.Minute {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	out, err := h.Run(ctx, t.Params)
	if contract.IsWriteTask(t.Kind) {
		r.log.Info("remote action executed", zap.String("task", t.Kind), zap.Duration("took", time.Since(start)), zap.Error(err))
	}
	return encode(out, err)
}

func (r *Runner) actions() contract.AgentActions {
	kinds := []string{contract.TaskAgentActions}
	for k := range r.handlers {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	allowed := []string{}
	if r.enabled {
		allowed = append(allowed, r.allow...)
	}
	return contract.AgentActions{Enabled: r.enabled, Allowed: allowed, Available: kinds, Mode: r.mode}
}

func encode(v any, err error) contract.AgentTaskResult {
	if err != nil {
		var te *Error
		if errors.As(err, &te) {
			return contract.AgentTaskResult{Code: te.Code, Error: te.Msg}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return contract.AgentTaskResult{Code: contract.TaskCodeFailed, Error: "task timed out on the agent"}
		}
		return contract.AgentTaskResult{Code: contract.TaskCodeFailed, Error: err.Error()}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return contract.AgentTaskResult{Code: contract.TaskCodeFailed, Error: "encode result: " + err.Error()}
	}
	return contract.AgentTaskResult{Data: raw}
}

// Decode parses task parameters into v.
func Decode(params json.RawMessage, v any) error {
	if len(params) == 0 {
		return nil
	}
	if err := json.Unmarshal(params, v); err != nil {
		return Errorf(contract.TaskCodeInvalid, "invalid parameters: %v", err)
	}
	return nil
}
