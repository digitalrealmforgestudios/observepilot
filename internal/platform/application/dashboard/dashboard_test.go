package dashboard

import (
	"encoding/json"
	"testing"
)

const grafanaJSON = `{"dashboard":{"uid":"Node Exporter!","title":"Node Exporter Full","tags":["linux"],"time":{"from":"now-6h"},
"templating":{"list":[{"name":"host","type":"query","query":{"query":"label_values(node_uname_info, instance)"},"multi":true,"includeAll":true},
{"name":"ds","type":"datasource"}]},
"panels":[
 {"type":"row","title":"CPU","gridPos":{"x":0,"y":0,"w":24,"h":1},"collapsed":true,"panels":[
   {"type":"graph","title":"CPU busy","gridPos":{"x":0,"y":1,"w":12,"h":8},"datasource":{"type":"prometheus"},
    "fieldConfig":{"defaults":{"unit":"percentunit","thresholds":{"steps":[{"color":"green","value":null},{"color":"red","value":0.9}]}}},
    "targets":[{"expr":"avg(rate(node_cpu_seconds_total{mode!=\"idle\",instance=~\"$host\"}[$__rate_interval]))","legendFormat":"{{ instance }}"}]}]},
 {"type":"logs","title":"Errors","gridPos":{"x":12,"y":1,"w":12,"h":8},"datasource":{"type":"loki"},"targets":[{"expr":"{job=\"app\"} |= \"error\""}]},
 {"type":"stat","title":"Error rate","gridPos":{"x":0,"y":9,"w":6,"h":4},"datasource":{"type":"loki"},"targets":[{"expr":"sum(count_over_time({job=\"app\"}[5m]))"}]},
 {"type":"news","title":"Feed","gridPos":{"x":6,"y":9,"w":6,"h":4}}
]}}`

func TestConvertGrafana(t *testing.T) {
	c, err := ConvertGrafana(json.RawMessage(grafanaJSON))
	if err != nil {
		t.Fatal(err)
	}
	if c.UID != "node-exporter" || c.Title != "Node Exporter Full" {
		t.Fatalf("uid/title: %q %q", c.UID, c.Title)
	}
	var doc Document
	if err := json.Unmarshal(c.Definition, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Variables) != 1 || doc.Variables[0].Query != "label_values(node_uname_info, instance)" || !doc.Variables[0].Multi {
		t.Fatalf("variables: %+v", doc.Variables)
	}
	byTitle := map[string]Panel{}
	for _, p := range doc.Panels {
		byTitle[p.Title] = p
	}
	cpu := byTitle["CPU busy"]
	if cpu.Type != "timeseries" || cpu.Unit != "percent" || len(cpu.Targets) != 1 || cpu.Targets[0].Kind != "metrics" || cpu.Targets[0].Legend != "{{instance}}" {
		t.Fatalf("cpu panel: %+v", cpu)
	}
	if len(cpu.Thresholds) != 1 || cpu.Thresholds[0].Value != 0.9 {
		t.Fatalf("thresholds: %+v", cpu.Thresholds)
	}
	if byTitle["Errors"].Targets[0].Kind != "logs" || byTitle["Error rate"].Targets[0].Kind != "logs_metric" {
		t.Fatalf("loki kinds: %+v %+v", byTitle["Errors"].Targets, byTitle["Error rate"].Targets)
	}
	if byTitle["Feed"].Type != "timeseries" || len(c.Warnings) == 0 {
		t.Fatalf("unsupported panel must be converted with a warning: %+v %v", byTitle["Feed"], c.Warnings)
	}
	if doc.Time["from"] != "6h" {
		t.Fatalf("time: %v", doc.Time)
	}
}

func TestValidateRejectsBadDefinitions(t *testing.T) {
	for _, def := range []string{
		`{"panels":[{"type":"bogus"}]}`,
		`{"panels":[{"type":"stat","targets":[{"kind":"sql","query":"x"}]}]}`,
		`{"variables":[{"name":"1bad","type":"query"}],"panels":[]}`,
		`[1,2]`,
	} {
		if _, err := Validate(json.RawMessage(def)); err == nil {
			t.Errorf("definition %s must be rejected", def)
		}
	}
	out, err := Validate(json.RawMessage(`{"panels":[{"type":"stat","grid":{"w":99}},{"id":"a","type":"text"},{"id":"a","type":"text"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var doc Document
	_ = json.Unmarshal(out, &doc)
	if doc.Panels[0].Grid.W != 12 || doc.Panels[0].ID == "" || doc.Panels[1].ID == doc.Panels[2].ID {
		t.Fatalf("normalization failed: %+v", doc.Panels)
	}
}
