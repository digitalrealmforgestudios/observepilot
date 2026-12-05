package telemetry

import (
	"errors"
	"testing"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

func TestBuildLogQLSearchModes(t *testing.T) {
	scope := port.Scope{OrganizationID: "org_1", ProjectID: "prj_1"}
	cases := map[string]string{
		"contains":     `{host_name="web-01", observepilot_project_id="prj_1"} |= ` + "`timeout`",
		"":             `{host_name="web-01", observepilot_project_id="prj_1"} |= ` + "`timeout`",
		"not_contains": `{host_name="web-01", observepilot_project_id="prj_1"} != ` + "`timeout`",
		"icontains":    `{host_name="web-01", observepilot_project_id="prj_1"} |~ ` + "`(?i)timeout`",
	}
	for mode, want := range cases {
		got, err := BuildLogQL(LogQuery{Server: "web-01", Search: "timeout", SearchMode: mode}, scope)
		if err != nil || got != want {
			t.Errorf("mode %q: got %q (%v), want %q", mode, got, err, want)
		}
	}
	got, err := BuildLogQL(LogQuery{Container: "api", Search: `5\d\d`, SearchMode: "regex"}, scope)
	if err != nil || got != `{container_name="api", observepilot_project_id="prj_1"} |~ `+"`5\\d\\d`" {
		t.Errorf("regex: %q %v", got, err)
	}
	if _, err := BuildLogQL(LogQuery{Search: "(", SearchMode: "regex"}, scope); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("bad regex accepted: %v", err)
	}
	if _, err := BuildLogQL(LogQuery{Search: "x", SearchMode: "glob"}, scope); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("bad mode accepted: %v", err)
	}
	if got, _ := BuildLogQL(LogQuery{Search: `a.b"c`, SearchMode: "icontains"}, scope); got != `{observepilot_project_id="prj_1"} |~ `+"`(?i)a\\.b\"c`" {
		t.Errorf("icontains escaping: %q", got)
	}
}
