package terminal

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/terminal"
)

type nopCloser struct{ *bytes.Buffer }

func (nopCloser) Close() error { return nil }

func TestSplitUTF8(t *testing.T) {
	e := []byte("é") // 0xC3 0xA9
	for _, tc := range []struct {
		in       []byte
		complete string
	}{
		{[]byte("abc"), "abc"},
		{append([]byte("ab"), e[0]), "ab"},
		{append([]byte("ab"), e...), "abé"},
		{append([]byte("x"), []byte("€")[:2]...), "x"},
	} {
		c, _ := splitUTF8(tc.in)
		if string(c) != tc.complete {
			t.Errorf("splitUTF8(%q) = %q, want %q", tc.in, c, tc.complete)
		}
	}
}

func TestRecorderJoinsSplitRunesAndCapsSize(t *testing.T) {
	var buf bytes.Buffer
	r := newRecorder(nopCloser{&buf}, 400, terminal.Session{Cols: 80, Rows: 24}, time.Now())
	e := []byte("é")
	r.output(append([]byte("a"), e[0]))
	r.output(append([]byte{e[1]}, 'b'))
	r.output(bytes.Repeat([]byte("z"), 1000)) // exceeds the cap
	r.output([]byte("never"))
	if _, err := r.close(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, `"a"`) || !strings.Contains(out, `"éb"`) || strings.Contains(out, "�") {
		t.Fatalf("split rune not joined:\n%s", out)
	}
	if !strings.Contains(out, "size limit") || strings.Contains(out, "never") {
		t.Fatalf("size cap not applied:\n%s", out)
	}
}
