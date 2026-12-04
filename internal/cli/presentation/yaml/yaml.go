// Package yaml renders YAML output.
package yaml

import (
	stdjson "encoding/json"
	"io"

	"gopkg.in/yaml.v3"
)

// Write encodes v as YAML. Values are round-tripped through JSON so the
// field names match the API's JSON names.
func Write(w io.Writer, v any) error {
	b, err := stdjson.Marshal(v)
	if err != nil {
		return err
	}
	var generic any
	if err := yaml.Unmarshal(b, &generic); err != nil {
		return err
	}
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	defer enc.Close()
	return enc.Encode(generic)
}
