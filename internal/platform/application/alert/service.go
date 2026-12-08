// Package alert implements alert rule management, evaluation against the
// metrics store, silences, routing and notifications.
package alert

import (
	"context"
	"fmt"
	"sort"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Service manages alerting.
type Service struct {
	store    port.Store
	metrics  port.MetricsStore
	logs     port.LogStore // log-based alert rules (optional)
	notifier port.Notifier
	locker   port.Locker
	audit    *audit.Service
	log      *zap.Logger
	now      port.Clock
}

// WithLogs enables log-based alert rules (LogQL metric queries on Loki).
func (s *Service) WithLogs(l port.LogStore) *Service {
	s.logs = l
	return s
}

// NewService creates the service.
func NewService(store port.Store, metrics port.MetricsStore, notifier port.Notifier, locker port.Locker, a *audit.Service, log *zap.Logger, now port.Clock) *Service {
	return &Service{store: store, metrics: metrics, notifier: notifier, locker: locker, audit: a, log: log, now: now}
}

func (s *Service) project(ctx context.Context, projectID string, perm organization.Permission) (string, error) {
	p, err := s.store.Projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	if _, err := auth.Require(ctx, p.OrganizationID, perm); err != nil {
		return "", err
	}
	return p.OrganizationID, nil
}

// CreateRule creates an alert rule.
func (s *Service) CreateRule(ctx context.Context, in contract.AlertRule) (contract.AlertRule, error) {
	orgID, err := s.project(ctx, in.ProjectID, organization.PermManageAlerts)
	if err != nil {
		return in, err
	}
	r, err := fromDTO(in)
	if err != nil {
		return in, err
	}
	r.ID, r.OrgID, r.CreatedAt = application.NewID("rul"), orgID, s.now()
	if p, ok := auth.FromContext(ctx); ok {
		r.CreatedBy = p.User.ID
	}
	if err := r.Validate(); err != nil {
		return in, err
	}
	if err := s.store.Alerts.CreateRule(ctx, r); err != nil {
		return in, err
	}
	s.audit.Record(ctx, orgID, "alert_rule.create", r.ID, map[string]any{"name": r.Name})
	return RuleDTO(r), nil
}

// UpdateRule updates an alert rule.
func (s *Service) UpdateRule(ctx context.Context, id string, in contract.AlertRule) (contract.AlertRule, error) {
	cur, err := s.store.Alerts.GetRule(ctx, id)
	if err != nil {
		return in, err
	}
	if _, err := auth.Require(ctx, cur.OrgID, organization.PermManageAlerts); err != nil {
		return in, err
	}
	r, err := fromDTO(in)
	if err != nil {
		return in, err
	}
	r.ID, r.OrgID, r.ProjectID, r.CreatedAt, r.CreatedBy = cur.ID, cur.OrgID, cur.ProjectID, cur.CreatedAt, cur.CreatedBy
	if err := r.Validate(); err != nil {
		return in, err
	}
	if err := s.store.Alerts.UpdateRule(ctx, r); err != nil {
		return in, err
	}
	s.audit.Record(ctx, r.OrgID, "alert_rule.update", r.ID, nil)
	return RuleDTO(r), nil
}

// DeleteRule deletes a rule.
func (s *Service) DeleteRule(ctx context.Context, id string) error {
	cur, err := s.store.Alerts.GetRule(ctx, id)
	if err != nil {
		return err
	}
	if _, err := auth.Require(ctx, cur.OrgID, organization.PermManageAlerts); err != nil {
		return err
	}
	if err := s.store.Alerts.DeleteRule(ctx, id); err != nil {
		return err
	}
	s.audit.Record(ctx, cur.OrgID, "alert_rule.delete", id, nil)
	return nil
}

// ListRules lists rules.
func (s *Service) ListRules(ctx context.Context, orgID, projectID string) ([]contract.AlertRule, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	rs, err := s.store.Alerts.ListRules(ctx, orgID, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.AlertRule, 0, len(rs))
	for _, r := range rs {
		out = append(out, RuleDTO(r))
	}
	return out, nil
}

// ListAlerts lists active (or all) alerts with silence flags.
func (s *Service) ListAlerts(ctx context.Context, orgID, projectID string, activeOnly bool) ([]contract.Alert, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	as, err := s.store.Alerts.ListAlerts(ctx, orgID, projectID, activeOnly)
	if err != nil {
		return nil, err
	}
	now := s.now()
	silences, _ := s.store.Alerts.ListSilences(ctx, orgID, projectID, &now)
	out := make([]contract.Alert, 0, len(as))
	for _, a := range as {
		out = append(out, AlertDTO(a, silenced(silences, a)))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartsAt.After(out[j].StartsAt) })
	return out, nil
}

// GetAlert returns one alert.
func (s *Service) GetAlert(ctx context.Context, id string) (contract.Alert, error) {
	a, err := s.store.Alerts.GetAlert(ctx, id)
	if err != nil {
		return contract.Alert{}, err
	}
	if _, err := auth.Require(ctx, a.OrgID, organization.PermRead); err != nil {
		return contract.Alert{}, err
	}
	now := s.now()
	silences, _ := s.store.Alerts.ListSilences(ctx, a.OrgID, a.ProjectID, &now)
	return AlertDTO(a, silenced(silences, a)), nil
}

// Events returns the incident history.
func (s *Service) Events(ctx context.Context, orgID, projectID string, limit int) ([]contract.AlertEvent, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	es, err := s.store.Alerts.ListEvents(ctx, orgID, projectID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.AlertEvent, 0, len(es))
	for _, e := range es {
		out = append(out, contract.AlertEvent{ID: e.ID, AlertID: e.AlertID, RuleName: e.RuleName, Severity: e.Severity, State: e.State, Labels: e.Labels, Value: e.Value, CreatedAt: e.CreatedAt})
	}
	return out, nil
}

// CreateSilence silences matching alerts for a duration.
func (s *Service) CreateSilence(ctx context.Context, in contract.Silence) (contract.Silence, error) {
	orgID, err := s.project(ctx, in.ProjectID, organization.PermManageAlerts)
	if err != nil {
		return in, err
	}
	if len(in.Matchers) == 0 {
		return in, fmt.Errorf("%w: at least one matcher is required", domain.ErrInvalid)
	}
	now := s.now()
	if in.StartsAt.IsZero() {
		in.StartsAt = now
	}
	if !in.EndsAt.After(in.StartsAt) {
		return in, fmt.Errorf("%w: ends_at must be after starts_at", domain.ErrInvalid)
	}
	sl := alert.Silence{ID: application.NewID("sil"), ProjectID: in.ProjectID, OrgID: orgID, Matchers: in.Matchers, Comment: in.Comment, StartsAt: in.StartsAt, EndsAt: in.EndsAt}
	if p, ok := auth.FromContext(ctx); ok {
		sl.CreatedBy = p.User.Email
		if sl.CreatedBy == "" {
			sl.CreatedBy = p.User.ID
		}
	}
	if err := s.store.Alerts.CreateSilence(ctx, sl); err != nil {
		return in, err
	}
	s.audit.Record(ctx, orgID, "silence.create", sl.ID, map[string]any{"matchers": sl.Matchers, "ends_at": sl.EndsAt})
	return SilenceDTO(sl), nil
}

// SilenceAlert silences one alert by its labels.
func (s *Service) SilenceAlert(ctx context.Context, alertID string, d time.Duration, comment string) (contract.Silence, error) {
	a, err := s.store.Alerts.GetAlert(ctx, alertID)
	if err != nil {
		return contract.Silence{}, err
	}
	m := map[string]string{"alertname": a.RuleName}
	for k, v := range a.Labels {
		m[k] = v
	}
	return s.CreateSilence(ctx, contract.Silence{ProjectID: a.ProjectID, Matchers: m, Comment: comment, EndsAt: s.now().Add(d)})
}

// ListSilences lists silences.
func (s *Service) ListSilences(ctx context.Context, orgID, projectID string) ([]contract.Silence, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	ss, err := s.store.Alerts.ListSilences(ctx, orgID, projectID, nil)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Silence, 0, len(ss))
	for _, sl := range ss {
		out = append(out, SilenceDTO(sl))
	}
	return out, nil
}

// DeleteSilence expires a silence.
func (s *Service) DeleteSilence(ctx context.Context, orgID, id string) error {
	if _, err := auth.Require(ctx, orgID, organization.PermManageAlerts); err != nil {
		return err
	}
	return s.store.Alerts.DeleteSilence(ctx, id)
}

// CreateChannel creates a notification channel.
func (s *Service) CreateChannel(ctx context.Context, in contract.NotificationChannel) (contract.NotificationChannel, error) {
	orgID, err := s.project(ctx, in.ProjectID, organization.PermManageAlerts)
	if err != nil {
		return in, err
	}
	if in.URL == "" || (in.Type != "webhook" && in.Type != "slack") {
		return in, fmt.Errorf("%w: type must be webhook or slack and url is required", domain.ErrInvalid)
	}
	ch := alert.Channel{ID: application.NewID("chn"), ProjectID: in.ProjectID, OrgID: orgID, Name: in.Name, Type: in.Type, URL: in.URL,
		MinSeverity: in.MinSeverity, Matchers: in.Matchers, Enabled: true}
	if err := s.store.Alerts.CreateChannel(ctx, ch); err != nil {
		return in, err
	}
	s.audit.Record(ctx, orgID, "channel.create", ch.ID, map[string]any{"type": ch.Type})
	in.ID, in.Enabled = ch.ID, true
	return in, nil
}

// ListChannels lists channels (URLs are masked for non-admins).
func (s *Service) ListChannels(ctx context.Context, orgID, projectID string) ([]contract.NotificationChannel, error) {
	p, err := auth.Require(ctx, orgID, organization.PermRead)
	if err != nil {
		return nil, err
	}
	cs, err := s.store.Alerts.ListChannels(ctx, orgID, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.NotificationChannel, 0, len(cs))
	for _, c := range cs {
		url := c.URL
		if !p.Can(orgID, organization.PermManageAlerts) {
			url = "***"
		}
		out = append(out, contract.NotificationChannel{ID: c.ID, ProjectID: c.ProjectID, Name: c.Name, Type: c.Type, URL: url, MinSeverity: c.MinSeverity, Matchers: c.Matchers, Enabled: c.Enabled})
	}
	return out, nil
}

// DeleteChannel removes a channel.
func (s *Service) DeleteChannel(ctx context.Context, orgID, id string) error {
	if _, err := auth.Require(ctx, orgID, organization.PermManageAlerts); err != nil {
		return err
	}
	return s.store.Alerts.DeleteChannel(ctx, id)
}

// --- Evaluation ------------------------------------------------------------------

// RunEvaluator evaluates rules periodically. Only the replica holding the
// lock evaluates (HA).
func (s *Service) RunEvaluator(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s.locker != nil {
				ok, err := s.locker.TryLock(ctx, "alert-evaluator", 2*every)
				if err != nil || !ok {
					continue
				}
			}
			if err := s.EvaluateAll(ctx); err != nil {
				s.log.Warn("alert evaluation failed", zap.Error(err))
			}
		}
	}
}

// EvaluateAll evaluates every enabled rule once.
func (s *Service) EvaluateAll(ctx context.Context) error {
	rules, err := s.store.Alerts.ListEnabledRules(ctx)
	if err != nil {
		return err
	}
	for _, r := range rules {
		if err := s.Evaluate(ctx, r); err != nil {
			s.log.Debug("rule evaluation failed", zap.String("rule", r.Name), zap.Error(err))
		}
	}
	return nil
}

// Evaluate evaluates one rule: each returned series is an alert candidate.
func (s *Service) Evaluate(ctx context.Context, r alert.Rule) error {
	now := s.now()
	scope := port.Scope{OrganizationID: r.OrgID, ProjectID: r.ProjectID}
	var series []contract.MetricSeries
	var err error
	if r.Source == alert.SourceLogs {
		if s.logs == nil {
			return fmt.Errorf("%w: log storage not configured", domain.ErrUnavailable)
		}
		q, qerr := scopeLogQL(r.Expr, scope)
		if qerr != nil {
			return qerr
		}
		series, err = s.logs.QueryMetricInstant(ctx, scope, q, now)
	} else {
		series, err = s.metrics.QueryInstant(ctx, scope, r.Expr, now)
	}
	if err != nil {
		return err
	}
	existing, err := s.store.Alerts.ListAlertsForRule(ctx, r.ID)
	if err != nil {
		return err
	}
	byFP := map[string]alert.Alert{}
	for _, a := range existing {
		byFP[a.Fingerprint] = a
	}
	silences, _ := s.store.Alerts.ListSilences(ctx, r.OrgID, r.ProjectID, &now)
	channels, _ := s.store.Alerts.ListChannels(ctx, r.OrgID, r.ProjectID)
	seen := map[string]bool{}
	for _, se := range series {
		if len(se.Points) == 0 {
			continue
		}
		v := se.Points[len(se.Points)-1][1]
		labels := map[string]string{}
		for k, val := range se.Labels {
			labels[k] = val
		}
		for k, val := range r.Labels {
			labels[k] = val
		}
		labels["alertname"] = r.Name
		fp := alert.Fingerprint(r.ID, labels)
		if !r.Breached(v) {
			continue
		}
		seen[fp] = true
		a, ok := byFP[fp]
		if !ok || a.State == alert.StateResolved {
			a = alert.Alert{ID: application.NewID("alr"), RuleID: r.ID, RuleName: r.Name, ProjectID: r.ProjectID, OrgID: r.OrgID,
				Fingerprint: fp, State: alert.StatePending, Severity: r.Severity, Labels: labels, ActiveSince: now}
		}
		a.Value, a.LastEval = v, now
		if a.State == alert.StatePending && now.Sub(a.ActiveSince) >= r.For {
			a.State, a.StartsAt, a.EndsAt = alert.StateFiring, now, nil
			s.transition(ctx, a, alert.StateFiring, silences, channels)
		}
		if err := s.store.Alerts.UpsertAlert(ctx, a); err != nil {
			return err
		}
	}
	// Resolve alerts whose condition no longer holds.
	for fp, a := range byFP {
		if seen[fp] || a.State == alert.StateResolved {
			continue
		}
		wasFiring := a.State == alert.StateFiring
		t := now
		a.State, a.EndsAt, a.LastEval = alert.StateResolved, &t, now
		if err := s.store.Alerts.UpsertAlert(ctx, a); err != nil {
			return err
		}
		if wasFiring {
			s.transition(ctx, a, alert.StateResolved, silences, channels)
		}
	}
	return nil
}

func (s *Service) transition(ctx context.Context, a alert.Alert, state string, silences []alert.Silence, channels []alert.Channel) {
	_ = s.store.Alerts.AppendEvent(ctx, alert.Event{ID: application.NewID("evt"), AlertID: a.ID, RuleName: a.RuleName, ProjectID: a.ProjectID,
		OrgID: a.OrgID, Severity: a.Severity, State: state, Labels: a.Labels, Value: a.Value, CreatedAt: s.now()})
	if silenced(silences, a) || s.notifier == nil {
		return
	}
	for _, ch := range channels {
		if !ch.Accepts(a.Severity, a.Labels) {
			continue
		}
		if err := s.notifier.Notify(ctx, ch, a, state); err != nil {
			s.log.Warn("alert notification failed", zap.String("channel", ch.Name), zap.Error(err))
		}
	}
}

func silenced(ss []alert.Silence, a alert.Alert) bool {
	labels := map[string]string{"alertname": a.RuleName}
	for k, v := range a.Labels {
		labels[k] = v
	}
	for _, s := range ss {
		if s.Matches(labels) {
			return true
		}
	}
	return false
}

func fromDTO(in contract.AlertRule) (alert.Rule, error) {
	var d time.Duration
	if in.For != "" {
		var err error
		if d, err = time.ParseDuration(in.For); err != nil {
			return alert.Rule{}, fmt.Errorf("%w: invalid for duration", domain.ErrInvalid)
		}
	}
	return alert.Rule{ProjectID: in.ProjectID, Source: in.Source, Name: in.Name, Description: in.Description, Expr: in.Expr, Operator: in.Operator,
		Threshold: in.Threshold, For: d, Severity: in.Severity, Labels: in.Labels, Enabled: in.Enabled}, nil
}

// RuleDTO maps a rule.
func RuleDTO(r alert.Rule) contract.AlertRule {
	source := r.Source
	if source == "" {
		source = alert.SourceMetrics
	}
	return contract.AlertRule{ID: r.ID, ProjectID: r.ProjectID, Source: source, Name: r.Name, Description: r.Description, Expr: r.Expr, Operator: r.Operator,
		Threshold: r.Threshold, For: r.For.String(), Severity: r.Severity, Labels: r.Labels, Enabled: r.Enabled, CreatedAt: r.CreatedAt}
}

// AlertDTO maps an alert.
func AlertDTO(a alert.Alert, silenced bool) contract.Alert {
	return contract.Alert{ID: a.ID, RuleID: a.RuleID, RuleName: a.RuleName, ProjectID: a.ProjectID, Fingerprint: a.Fingerprint, State: a.State,
		Severity: a.Severity, Labels: a.Labels, Value: a.Value, StartsAt: firstTime(a.StartsAt, a.ActiveSince), EndsAt: a.EndsAt, Silenced: silenced}
}

// SilenceDTO maps a silence.
func SilenceDTO(s alert.Silence) contract.Silence {
	return contract.Silence{ID: s.ID, ProjectID: s.ProjectID, Matchers: s.Matchers, Comment: s.Comment, CreatedBy: s.CreatedBy, StartsAt: s.StartsAt, EndsAt: s.EndsAt}
}

func firstTime(ts ...time.Time) time.Time {
	for _, t := range ts {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

// scopeLogQL is set by the composition root to the telemetry LogQL scoper
// (keeps this package independent of the telemetry service).
var scopeLogQL = func(q string, _ port.Scope) (string, error) { return q, nil }

// SetLogQLScoper installs the function that restricts LogQL to a project.
func SetLogQLScoper(f func(string, port.Scope) (string, error)) { scopeLogQL = f }

// DefaultRules returns starter rules created for new projects.
func DefaultRules(projectID string) []contract.AlertRule {
	return []contract.AlertRule{
		{ProjectID: projectID, Name: "HighCPU", Expr: `avg by (host_name) (system_cpu_busy)`, Operator: ">", Threshold: 0.9, For: "10m", Severity: "warning", Enabled: true},
		{ProjectID: projectID, Name: "HighMemory", Expr: `max by (host_name) (system_memory_utilization)`, Operator: ">", Threshold: 0.9, For: "10m", Severity: "warning", Enabled: true},
		{ProjectID: projectID, Name: "DiskAlmostFull", Expr: `max by (host_name, mountpoint) (system_filesystem_utilization)`, Operator: ">", Threshold: 0.9, For: "5m", Severity: "critical", Enabled: true},
		{ProjectID: projectID, Name: "ContainerRestarting", Expr: `sum by (host_name, container_name) (increase(container_restarts[15m]))`, Operator: ">", Threshold: 3, For: "0s", Severity: "warning", Enabled: true},
		{ProjectID: projectID, Name: "SystemServiceFailed", Expr: `max by (host_name, service_name) (system_service_failed)`, Operator: "==", Threshold: 1, For: "2m", Severity: "critical", Enabled: true},
		{ProjectID: projectID, Name: "TLSCertificateExpiring", Expr: `min by (probe_name) (probe_tls_cert_expiry)`, Operator: "<", Threshold: 14 * 24 * 3600, For: "0s", Severity: "warning", Enabled: true},
		{ProjectID: projectID, Name: "SSHBruteForce", Description: "Many failed SSH logins in the last 24 hours", Expr: `max by (host_name) (security_ssh_failed_logins)`, Operator: ">", Threshold: 500, For: "0s", Severity: "warning", Enabled: true},
		{ProjectID: projectID, Name: "CriticalVulnerabilities", Description: "Running container images with critical CVEs", Expr: `sum by (host_name) (security_vulnerabilities{severity="critical"})`, Operator: ">", Threshold: 0, For: "0s", Severity: "warning", Enabled: true},
		{ProjectID: projectID, Name: "SecurityUpdatesPending", Description: "Security updates waiting to be installed", Expr: `max by (host_name) (security_packages_upgradable{type="security"})`, Operator: ">", Threshold: 0, For: "24h", Severity: "info", Enabled: true},
	}
}
