// Package notify delivers alert notifications (generic webhook and Slack).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/alert"
)

// Webhook implements port.Notifier.
type Webhook struct {
	client    *http.Client
	publicURL string
}

// New creates the notifier.
func New(publicURL string) *Webhook {
	return &Webhook{client: &http.Client{Timeout: 10 * time.Second}, publicURL: strings.TrimRight(publicURL, "/")}
}

var _ port.Notifier = (*Webhook)(nil)

// Notify implements port.Notifier.
func (w *Webhook) Notify(ctx context.Context, ch alert.Channel, a alert.Alert, transition string) error {
	var payload any
	switch ch.Type {
	case "slack":
		emoji := ":rotating_light:"
		if transition == alert.StateResolved {
			emoji = ":white_check_mark:"
		}
		keys := make([]string, 0, len(a.Labels))
		for k := range a.Labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var lbl []string
		for _, k := range keys {
			lbl = append(lbl, k+"="+a.Labels[k])
		}
		payload = map[string]string{"text": fmt.Sprintf("%s *[%s] %s* (%s) value=%.4g\n%s\n%s/alerts/%s",
			emoji, strings.ToUpper(transition), a.RuleName, a.Severity, a.Value, strings.Join(lbl, ", "), w.publicURL, a.ID)}
	default:
		payload = map[string]any{
			"version": "1", "status": transition, "alert_id": a.ID, "rule": a.RuleName, "severity": a.Severity,
			"labels": a.Labels, "value": a.Value, "starts_at": a.StartsAt, "ends_at": a.EndsAt,
			"project_id": a.ProjectID, "url": w.publicURL + "/alerts/" + a.ID,
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ch.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "observepilot-alertmanager")
	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned %d", resp.StatusCode)
	}
	return nil
}
