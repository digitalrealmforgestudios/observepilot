// Package json renders JSON output.
package json

import (
	stdjson "encoding/json"
	"io"
)

// Write encodes v as indented JSON.
func Write(w io.Writer, v any) error {
	enc := stdjson.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
