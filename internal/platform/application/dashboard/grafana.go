package dashboard

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Converted is a Grafana dashboard converted to the ObservePilot format.
type Converted struct {
	UID         string
	Title       string
	Description string
	Tags        []string
	Definition  json.RawMessage
	Panels      int
	Warnings    []string
}

type gDashboard struct {
	UID         string   `json:"uid"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Refresh     any      `json:"refresh"`
	Time        struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"time"`
	Panels     []gPanel `json:"panels"`
	Rows       []gRow   `json:"rows"` // pre-5.0 schema
	Templating struct {
		List []gVar `json:"list"`
	} `json:"templating"`
	Dashboard *gDashboard `json:"dashboard"` // export wrapper {"dashboard": {...}}
}

type gRow struct {
	Title  string   `json:"title"`
	Panels []gPanel `json:"panels"`
}

type gPanel struct {
	ID          any       `json:"id"`
	Type        string    `json:"type"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	GridPos     *gGridPos `json:"gridPos"`
	Span        float64   `json:"span"` // legacy width (12 columns)
	Datasource  any       `json:"datasource"`
	Targets     []gTarget `json:"targets"`
	Panels      []gPanel  `json:"panels"` // collapsed rows
	Collapsed   bool      `json:"collapsed"`
	Options     struct {
		Content string `json:"content"`
	} `json:"options"`
	Content     string `json:"content"` // legacy text panel
	Format      string `json:"format"`  // legacy unit
	Stack       bool   `json:"stack"`
	FieldConfig struct {
		Defaults struct {
			Unit       string   `json:"unit"`
			Decimals   *int     `json:"decimals"`
			Min        *float64 `json:"min"`
			Max        *float64 `json:"max"`
			Thresholds struct {
				Steps []struct {
					Color string   `json:"color"`
					Value *float64 `json:"value"`
				} `json:"steps"`
			} `json:"thresholds"`
			Custom struct {
				Stacking struct {
					Mode string `json:"mode"`
				} `json:"stacking"`
			} `json:"custom"`
		} `json:"defaults"`
	} `json:"fieldConfig"`
}

type gGridPos struct {
	X, Y, W, H int
}

type gTarget struct {
	Expr         string `json:"expr"`
	LegendFormat string `json:"legendFormat"`
	Hide         bool   `json:"hide"`
	Query        string `json:"query"` // tempo / text queries
	Datasource   any    `json:"datasource"`
	QueryType    string `json:"queryType"`
}

type gVar struct {
	Name       string `json:"name"`
	Label      string `json:"label"`
	Type       string `json:"type"`
	Query      any    `json:"query"`
	Definition string `json:"definition"`
	Multi      bool   `json:"multi"`
	IncludeAll bool   `json:"includeAll"`
	Current    struct {
		Value any `json:"value"`
	} `json:"current"`
	Options []struct {
		Value string `json:"value"`
	} `json:"options"`
}

var panelTypeMap = map[string]string{
	"timeseries": "timeseries", "graph": "timeseries", "trend": "timeseries", "state-timeline": "timeseries", "heatmap": "timeseries",
	"stat": "stat", "singlestat": "stat", "gauge": "gauge", "bargauge": "bar", "barchart": "bar", "table": "table", "table-old": "table",
	"piechart": "pie", "grafana-piechart-panel": "pie", "logs": "logs", "traces": "traces", "text": "text",
}

// Grafana units → ObservePilot units (the UI formats these).
var unitMap = map[string]string{
	"percentunit": "percent", "percent": "percent100", "bytes": "bytes", "decbytes": "bytes", "Bps": "bytesRate", "binBps": "bytesRate",
	"bps": "bits", "s": "seconds", "ms": "ms", "µs": "us", "ns": "ns", "short": "number", "none": "number", "reqps": "ops", "ops": "ops",
	"rps": "ops", "wps": "ops", "iops": "ops", "dtdurations": "seconds", "cores": "cores",
}

var legendRe = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_]+)\s*\}\}`)

func dsType(ds any) string {
	switch v := ds.(type) {
	case string:
		return strings.ToLower(v)
	case map[string]any:
		if t, ok := v["type"].(string); ok {
			return strings.ToLower(t)
		}
		if u, ok := v["uid"].(string); ok {
			return strings.ToLower(u)
		}
	}
	return ""
}

func isLogQLMetric(q string) bool {
	for _, f := range []string{"count_over_time", "rate(", "bytes_over_time", "bytes_rate", "sum_over_time", "avg_over_time", "max_over_time", "min_over_time", "quantile_over_time", "absent_over_time"} {
		if strings.Contains(q, f) {
			return true
		}
	}
	return false
}

// ConvertGrafana converts a Grafana dashboard JSON model (also accepts the
// export wrapper {"dashboard": …}).
func ConvertGrafana(raw json.RawMessage) (Converted, error) {
	var g gDashboard
	if err := json.Unmarshal(raw, &g); err != nil {
		return Converted{}, fmt.Errorf("%w: not a Grafana dashboard JSON: %v", domain.ErrInvalid, err)
	}
	if g.Dashboard != nil {
		g = *g.Dashboard
	}
	if strings.TrimSpace(g.Title) == "" {
		return Converted{}, fmt.Errorf("%w: Grafana dashboard has no title", domain.ErrInvalid)
	}
	c := Converted{Title: g.Title, Description: g.Description, Tags: g.Tags, UID: SlugUID(firstNonEmpty(g.UID, g.Title))}
	warn := func(f string, a ...any) { c.Warnings = append(c.Warnings, fmt.Sprintf(f, a...)) }

	// Flatten rows (collapsed rows carry their panels; legacy "rows").
	var flat []gPanel
	var walk func(ps []gPanel)
	walk = func(ps []gPanel) {
		for _, p := range ps {
			if p.Type == "row" {
				if p.Title != "" {
					flat = append(flat, gPanel{Type: "text", Title: p.Title, Content: "", GridPos: &gGridPos{X: 0, Y: gy(p), W: 24, H: 1}, Options: p.Options})
				}
				walk(p.Panels)
				continue
			}
			flat = append(flat, p)
		}
	}
	walk(g.Panels)
	y := 0
	for _, r := range g.Rows {
		x := 0
		for _, p := range r.Panels {
			w := int(p.Span * 2)
			if w <= 0 {
				w = 12
			}
			if x+w > 24 {
				x, y = 0, y+8
			}
			p.GridPos = &gGridPos{X: x, Y: y, W: w, H: 8}
			x += w
			flat = append(flat, p)
		}
		y += 8
	}
	sort.SliceStable(flat, func(i, j int) bool {
		if gy(flat[i]) != gy(flat[j]) {
			return gy(flat[i]) < gy(flat[j])
		}
		return gx(flat[i]) < gx(flat[j])
	})

	doc := Document{Panels: []Panel{}}
	if g.Time.From != "" {
		doc.Time = map[string]any{"from": strings.TrimPrefix(g.Time.From, "now-")}
	}
	if r, ok := g.Refresh.(string); ok {
		doc.Refresh = r
	}
	for i, p := range flat {
		if len(doc.Panels) >= MaxPanels {
			warn("only the first %d panels were imported", MaxPanels)
			break
		}
		typ, ok := panelTypeMap[p.Type]
		if !ok {
			warn("panel %q: unsupported type %q imported as time series", p.Title, p.Type)
			typ = "timeseries"
		}
		np := Panel{ID: fmt.Sprintf("p%d", i+1), Title: p.Title, Description: p.Description, Type: typ}
		if p.GridPos != nil {
			np.Grid = Grid{X: p.GridPos.X, Y: p.GridPos.Y, W: p.GridPos.W, H: p.GridPos.H}
		}
		if typ == "text" {
			np.Content = firstNonEmpty(p.Options.Content, p.Content)
			if np.Grid.H == 1 {
				np.Options = map[string]any{"row": true}
			}
		}
		d := p.FieldConfig.Defaults
		unit := firstNonEmpty(d.Unit, p.Format)
		if u, ok := unitMap[unit]; ok {
			np.Unit = u
		} else if unit != "" {
			np.Unit = "number"
			warn("panel %q: unit %q shown as a plain number", p.Title, unit)
		}
		np.Decimals, np.Min, np.Max = d.Decimals, d.Min, d.Max
		for _, st := range d.Thresholds.Steps {
			if st.Value != nil {
				np.Thresholds = append(np.Thresholds, Threshold{Value: *st.Value, Color: st.Color})
			}
		}
		np.Stacked = p.Stack || (d.Custom.Stacking.Mode != "" && d.Custom.Stacking.Mode != "none")
		for _, t := range p.Targets {
			if len(np.Targets) >= MaxTargets {
				break
			}
			ds := firstNonEmpty(dsType(t.Datasource), dsType(p.Datasource))
			q := strings.TrimSpace(t.Expr)
			kind := "metrics"
			switch {
			case strings.Contains(ds, "loki"):
				kind = "logs"
				if isLogQLMetric(q) {
					kind = "logs_metric"
				}
			case strings.Contains(ds, "tempo"):
				kind, q = "traces", firstNonEmpty(t.Query, q)
			case q == "":
				continue
			}
			if q == "" {
				continue
			}
			legend := legendRe.ReplaceAllString(t.LegendFormat, "{{$1}}")
			np.Targets = append(np.Targets, Target{Kind: kind, Query: q, Legend: legend, Hidden: t.Hide})
		}
		if typ == "logs" && len(np.Targets) == 0 {
			warn("panel %q: no Loki query, skipped", p.Title)
			continue
		}
		if typ != "text" && len(np.Targets) == 0 {
			warn("panel %q: no supported query (only Prometheus/VictoriaMetrics, Loki and Tempo targets are imported)", p.Title)
		}
		doc.Panels = append(doc.Panels, np)
	}
	for _, v := range g.Templating.List {
		nv := Variable{Name: v.Name, Label: v.Label, Multi: v.Multi, IncludeAll: v.IncludeAll}
		switch v.Type {
		case "query":
			nv.Type = "query"
			switch q := v.Query.(type) {
			case string:
				nv.Query = q
			case map[string]any:
				if s, ok := q["query"].(string); ok {
					nv.Query = s
				}
			}
			nv.Query = firstNonEmpty(nv.Query, v.Definition)
		case "custom":
			nv.Type = "custom"
			for _, o := range v.Options {
				if o.Value != "$__all" {
					nv.Values = append(nv.Values, o.Value)
				}
			}
			if len(nv.Values) == 0 {
				if q, ok := v.Query.(string); ok {
					for _, part := range strings.Split(q, ",") {
						if s := strings.TrimSpace(part); s != "" {
							nv.Values = append(nv.Values, s)
						}
					}
				}
			}
		case "interval":
			nv.Type = "interval"
			if q, ok := v.Query.(string); ok {
				for _, part := range strings.Split(q, ",") {
					if s := strings.TrimSpace(part); s != "" {
						nv.Values = append(nv.Values, s)
					}
				}
			}
		case "constant", "textbox":
			nv.Type = v.Type
			if q, ok := v.Query.(string); ok {
				nv.Default = q
			}
		case "datasource", "adhoc":
			continue // ObservePilot has one data source per signal
		default:
			warn("variable %q: unsupported type %q skipped", v.Name, v.Type)
			continue
		}
		if s, ok := v.Current.Value.(string); ok && s != "$__all" && nv.Default == "" {
			nv.Default = s
		}
		if !varNameRe.MatchString(nv.Name) || len(doc.Variables) >= MaxVariables {
			continue
		}
		doc.Variables = append(doc.Variables, nv)
	}
	def, err := json.Marshal(doc)
	if err != nil {
		return Converted{}, err
	}
	def, err = Validate(def)
	if err != nil {
		return Converted{}, err
	}
	c.Definition, c.Panels = def, len(doc.Panels)
	return c, nil
}

func gy(p gPanel) int {
	if p.GridPos == nil {
		return 0
	}
	return p.GridPos.Y
}

func gx(p gPanel) int {
	if p.GridPos == nil {
		return 0
	}
	return p.GridPos.X
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
