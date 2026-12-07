package terminal

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/terminal"
)

// recorder writes terminal output as asciicast v2
// (https://docs.asciinema.org/manual/asciicast/v2/): a JSON header line, then
// one [seconds, "o"|"r", data] event per line.
type recorder struct {
	mu      sync.Mutex
	w       io.WriteCloser
	buf     *bufio.Writer
	start   time.Time
	pending []byte // incomplete UTF-8 sequence carried to the next chunk
	written int64
	max     int64
	stopped bool
	err     error
}

func newRecorder(w io.WriteCloser, max int64, s terminal.Session, start time.Time) *recorder {
	r := &recorder{w: w, buf: bufio.NewWriterSize(w, 64<<10), start: start, max: max}
	hdr, _ := json.Marshal(map[string]any{
		"version": 2, "width": s.Cols, "height": s.Rows, "timestamp": start.Unix(),
		"title": fmt.Sprintf("%s@%s (%s)", s.Username, s.ServerName, s.Address),
		"env":   map[string]string{"TERM": "xterm-256color"},
	})
	r.write(append(hdr, '\n'))
	return r
}

func (r *recorder) write(b []byte) {
	if r.stopped {
		return
	}
	if r.max > 0 && r.written+int64(len(b)) > r.max {
		r.stopped = true
		msg := "\r\n[observepilot: recording size limit reached; the rest of the session is not recorded]\r\n"
		ev, _ := json.Marshal([]any{r.elapsed(), "o", msg})
		_, _ = r.buf.Write(append(ev, '\n'))
		return
	}
	n, err := r.buf.Write(b)
	r.written += int64(n)
	if err != nil {
		r.stopped, r.err = true, err
	}
}

func (r *recorder) elapsed() json.Number {
	return json.Number(strconv.FormatFloat(time.Since(r.start).Seconds(), 'f', 6, 64))
}

func (r *recorder) event(kind, data string) {
	ev, _ := json.Marshal([]any{r.elapsed(), kind, data})
	r.write(append(ev, '\n'))
}

func (r *recorder) output(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return
	}
	data := p
	if len(r.pending) > 0 {
		data = append(r.pending, p...)
		r.pending = nil
	}
	complete, rest := splitUTF8(data)
	if len(rest) > 0 {
		r.pending = append([]byte(nil), rest...)
	}
	if len(complete) > 0 {
		r.event("o", string(complete))
	}
}

func (r *recorder) resize(cols, rows int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.event("r", fmt.Sprintf("%dx%d", cols, rows))
}

func (r *recorder) close() (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pending) > 0 && !r.stopped {
		r.event("o", string(r.pending))
	}
	ferr := r.buf.Flush()
	cerr := r.w.Close()
	r.stopped = true
	for _, e := range []error{r.err, ferr, cerr} {
		if e != nil {
			return r.written, e
		}
	}
	return r.written, nil
}

// splitUTF8 splits b before a trailing incomplete UTF-8 sequence.
func splitUTF8(b []byte) (complete, rest []byte) {
	for i := len(b) - 1; i >= 0 && i >= len(b)-4; i-- {
		c := b[i]
		switch {
		case c < 0x80:
			return b, nil
		case c >= 0xC0:
			need := 2
			if c >= 0xF0 {
				need = 4
			} else if c >= 0xE0 {
				need = 3
			}
			if len(b)-i < need {
				return b[:i], b[i:]
			}
			return b, nil
		}
	}
	return b, nil
}
