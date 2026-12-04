package victoriametrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
)

func TestQueryEnforcesTenantExtraLabels(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got = r.Form["extra_label"]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"host_name":"a"},"values":[[1700000000,"0.5"],[1700000015,"0.7"]]}]}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, time.Second)
	series, err := c.QueryRange(context.Background(), port.Scope{OrganizationID: "org1", ProjectID: "prj1"}, "up", time.Now().Add(-time.Hour), time.Now(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "observepilot_organization_id=org1" || got[1] != "observepilot_project_id=prj1" {
		t.Fatalf("extra_label = %v", got)
	}
	if len(series) != 1 || len(series[0].Points) != 2 || series[0].Points[1][1] != 0.7 {
		t.Fatalf("unexpected series %+v", series)
	}
	if _, err := c.QueryInstant(context.Background(), port.Scope{}, "up", time.Now()); err == nil {
		t.Fatal("query without tenant scope allowed")
	}
}
