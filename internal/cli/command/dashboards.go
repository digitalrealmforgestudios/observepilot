package command

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// dashboardsCmd implements dashboards-as-code: keep dashboard files in git
// and apply them with `observe dashboards apply -f dir/`.
func dashboardsCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "dashboards", Aliases: []string{"dashboard", "dash"}, Short: "Manage custom dashboards (dashboards as code)"}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List dashboards",
		RunE: func(cmd *cobra.Command, args []string) error {
			var out []contract.Dashboard
			if err := a.Client.Get(ctx(cmd), "/api/v1/dashboards", nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, d := range out {
				t := d.UpdatedAt
				rows = append(rows, []string{d.UID, d.Title, strings.Join(d.Tags, ","), fmt.Sprint(d.Version), ago(&t)})
			}
			return a.Printer.Print(out, []string{"UID", "TITLE", "TAGS", "VERSION", "UPDATED"}, rows)
		},
	})

	var exportFormat, outFile string
	export := &cobra.Command{
		Use:   "export <uid>",
		Short: "Export a dashboard as a portable document (YAML or JSON)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var doc contract.DashboardDocument
			if err := a.Client.Get(ctx(cmd), "/api/v1/dashboards/"+url.PathEscape(args[0])+"/export", nil, &doc); err != nil {
				return err
			}
			b, err := encodeDoc(doc, exportFormat)
			if err != nil {
				return err
			}
			if outFile == "" {
				_, err = os.Stdout.Write(b)
				return err
			}
			if err := os.WriteFile(outFile, b, 0o644); err != nil {
				return err
			}
			a.Printer.Message("exported %s to %s", doc.UID, outFile)
			return nil
		},
	}
	export.Flags().StringVar(&exportFormat, "format", "yaml", "yaml or json")
	export.Flags().StringVarP(&outFile, "file", "f", "", "write to a file instead of stdout")
	cmd.AddCommand(export)

	var files []string
	var dryRun bool
	apply := &cobra.Command{
		Use:     "apply -f <file|dir> [...]",
		Short:   "Create or update dashboards from files (upsert by uid)",
		Example: "  observe dashboards apply -f dashboards/\n  observe dashboards apply -f api.yaml -f db.json --project production",
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := expandFiles(files)
			if err != nil {
				return err
			}
			if len(paths) == 0 {
				return fmt.Errorf("no dashboard files given (-f)")
			}
			for _, p := range paths {
				doc, err := readDoc(p)
				if err != nil {
					return fmt.Errorf("%s: %w", p, err)
				}
				if dryRun {
					a.Printer.Message("%s: would apply %q (uid %s)", p, doc.Title, doc.UID)
					continue
				}
				var out contract.Dashboard
				if err := a.Client.Do(ctx(cmd), http.MethodPost, "/api/v1/dashboards/apply", nil, doc, &out); err != nil {
					return fmt.Errorf("%s: %w", p, err)
				}
				a.Printer.Message("%s: %s applied (version %d)", p, out.UID, out.Version)
			}
			return nil
		},
	}
	apply.Flags().StringArrayVarP(&files, "file", "f", nil, "dashboard file or directory (.yaml, .yml, .json); repeatable")
	apply.Flags().BoolVar(&dryRun, "dry-run", false, "only parse and validate the files locally")
	cmd.AddCommand(apply)

	var grafanaFile string
	var overwrite bool
	imp := &cobra.Command{
		Use:   "import-grafana -f <dashboard.json>",
		Short: "Import a Grafana dashboard JSON model",
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := os.ReadFile(grafanaFile)
			if err != nil {
				return err
			}
			var rep contract.ImportReport
			in := contract.GrafanaImportRequest{Dashboard: json.RawMessage(b), Overwrite: overwrite}
			if err := a.Client.Do(ctx(cmd), http.MethodPost, "/api/v1/dashboards/import/grafana", nil, in, &rep); err != nil {
				return err
			}
			a.Printer.Message("imported %q as %s (%d panels)", rep.Dashboard.Title, rep.Dashboard.UID, rep.Panels)
			for _, w := range rep.Warnings {
				a.Printer.Message("  warning: %s", w)
			}
			return nil
		},
	}
	imp.Flags().StringVarP(&grafanaFile, "file", "f", "", "Grafana dashboard JSON file")
	imp.Flags().BoolVar(&overwrite, "overwrite", false, "replace an existing dashboard with the same uid")
	_ = imp.MarkFlagRequired("file")
	cmd.AddCommand(imp)

	cmd.AddCommand(&cobra.Command{
		Use:   "delete <uid>",
		Short: "Delete a dashboard",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.Client.Do(ctx(cmd), http.MethodDelete, "/api/v1/dashboards/"+url.PathEscape(args[0]), nil, nil, nil); err != nil {
				return err
			}
			a.Printer.Message("deleted %s", args[0])
			return nil
		},
	})
	return cmd
}

// yamlDoc mirrors DashboardDocument with a YAML-friendly definition.
type yamlDoc struct {
	APIVersion  string   `yaml:"apiVersion" json:"apiVersion"`
	Kind        string   `yaml:"kind" json:"kind"`
	UID         string   `yaml:"uid" json:"uid"`
	Title       string   `yaml:"title" json:"title"`
	Description string   `yaml:"description,omitempty" json:"description,omitempty"`
	Tags        []string `yaml:"tags,omitempty" json:"tags,omitempty"`
	Definition  any      `yaml:"definition" json:"definition"`
}

func encodeDoc(doc contract.DashboardDocument, format string) ([]byte, error) {
	var def any
	if len(doc.Definition) > 0 {
		if err := json.Unmarshal(doc.Definition, &def); err != nil {
			return nil, err
		}
	}
	y := yamlDoc{APIVersion: firstNonEmptyStr(doc.APIVersion, "observepilot.io/v1"), Kind: "Dashboard", UID: doc.UID, Title: doc.Title,
		Description: doc.Description, Tags: doc.Tags, Definition: def}
	if format == "json" {
		return json.MarshalIndent(y, "", "  ")
	}
	return yaml.Marshal(y)
}

func readDoc(path string) (contract.DashboardDocument, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return contract.DashboardDocument{}, err
	}
	var y yamlDoc
	if err := yaml.Unmarshal(b, &y); err != nil { // YAML is a superset of JSON
		return contract.DashboardDocument{}, err
	}
	if y.Kind != "" && y.Kind != "Dashboard" {
		return contract.DashboardDocument{}, fmt.Errorf("kind must be Dashboard")
	}
	if strings.TrimSpace(y.Title) == "" {
		return contract.DashboardDocument{}, fmt.Errorf("title is required")
	}
	def, err := json.Marshal(normalizeYAML(y.Definition))
	if err != nil {
		return contract.DashboardDocument{}, err
	}
	return contract.DashboardDocument{APIVersion: y.APIVersion, Kind: "Dashboard", UID: y.UID, Title: y.Title, Description: y.Description,
		Tags: y.Tags, Definition: def}, nil
}

// normalizeYAML converts map[any]any (yaml) into JSON-compatible maps.
func normalizeYAML(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = normalizeYAML(e)
		}
		return x
	case map[any]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[fmt.Sprint(k)] = normalizeYAML(e)
		}
		return m
	case []any:
		for i, e := range x {
			x[i] = normalizeYAML(e)
		}
		return x
	case nil:
		return map[string]any{"panels": []any{}}
	}
	return v
}

func expandFiles(in []string) ([]string, error) {
	var out []string
	for _, p := range in {
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			out = append(out, p)
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if !e.IsDir() && (ext == ".yaml" || ext == ".yml" || ext == ".json") {
				out = append(out, filepath.Join(p, e.Name()))
			}
		}
	}
	return out, nil
}

func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
