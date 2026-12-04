// Package terminal renders CLI output in table, JSON, YAML or plain format.
package terminal

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/presentation/json"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/presentation/table"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/presentation/yaml"
)

// Format is an output format.
type Format string

// Formats.
const (
	Table Format = "table"
	JSON  Format = "json"
	YAML  Format = "yaml"
	Plain Format = "plain"
)

// Printer writes structured results.
type Printer struct {
	Out    io.Writer
	Format Format
}

// New creates a printer for the given format name.
func New(format string) (*Printer, error) {
	f := Format(strings.ToLower(format))
	switch f {
	case Table, JSON, YAML, Plain:
	case "":
		f = Table
	default:
		return nil, fmt.Errorf("unknown output format %q (table, json, yaml, plain)", format)
	}
	return &Printer{Out: os.Stdout, Format: f}, nil
}

// Print renders data. For table / plain output, headers and rows are used;
// for JSON / YAML the raw value is encoded.
func (p *Printer) Print(raw any, headers []string, rows [][]string) error {
	switch p.Format {
	case JSON:
		return json.Write(p.Out, raw)
	case YAML:
		return yaml.Write(p.Out, raw)
	case Plain:
		return table.WritePlain(p.Out, rows)
	default:
		return table.Write(p.Out, headers, rows)
	}
}

// Message prints a human message (suppressed for machine formats).
func (p *Printer) Message(format string, args ...any) {
	if p.Format == JSON || p.Format == YAML {
		fmt.Fprintf(os.Stderr, format+"\n", args...)
		return
	}
	fmt.Fprintf(p.Out, format+"\n", args...)
}
