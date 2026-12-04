// Package table renders aligned text tables.
package table

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// Write renders a table with headers.
func Write(w io.Writer, headers []string, rows [][]string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if len(headers) > 0 {
		fmt.Fprintln(tw, strings.Join(headers, "\t"))
	}
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(clean(r), "\t"))
	}
	return tw.Flush()
}

// WritePlain renders rows as tab-separated values without headers (scripting).
func WritePlain(w io.Writer, rows [][]string) error {
	for _, r := range rows {
		if _, err := fmt.Fprintln(w, strings.Join(clean(r), "\t")); err != nil {
			return err
		}
	}
	return nil
}

func clean(r []string) []string {
	out := make([]string, len(r))
	for i, c := range r {
		c = strings.ReplaceAll(c, "\t", " ")
		c = strings.ReplaceAll(c, "\n", " ")
		if c == "" {
			c = "-"
		}
		out[i] = c
	}
	return out
}
