package buffer

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
)

func TestQueuePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "q.db")
	q, err := Open(Options{Path: path, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := q.Enqueue(ctx, pipeline.SignalMetrics, []byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
	}
	_ = q.Close()

	q, err = Open(Options{Path: path, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if st := q.Stats(); st.Items != 3 {
		t.Fatalf("items after reopen = %d, want 3", st.Items)
	}
	items, err := q.Peek(ctx, 10)
	if err != nil || len(items) != 3 {
		t.Fatalf("peek: %v len=%d", err, len(items))
	}
	if !bytes.Equal(items[0].Payload, []byte{0}) || items[0].Signal != pipeline.SignalMetrics {
		t.Fatalf("unexpected first item %+v", items[0])
	}
	if err := q.Ack(items[0].ID, items[1].ID); err != nil {
		t.Fatal(err)
	}
	if st := q.Stats(); st.Items != 1 {
		t.Fatalf("items after ack = %d", st.Items)
	}
}

func TestQueueBoundedDropOldest(t *testing.T) {
	q, err := Open(Options{Path: filepath.Join(t.TempDir(), "q.db"), MaxBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	ctx := context.Background()
	payload := make([]byte, 30) // 39 bytes with header
	for i := 0; i < 5; i++ {
		payload[0] = byte(i)
		if err := q.Enqueue(ctx, pipeline.SignalLogs, payload); err != nil {
			t.Fatal(err)
		}
	}
	st := q.Stats()
	if st.Bytes > 100 {
		t.Fatalf("queue exceeded bound: %d", st.Bytes)
	}
	if st.Dropped != 3 {
		t.Fatalf("dropped = %d, want 3", st.Dropped)
	}
	items, _ := q.Peek(ctx, 10)
	if items[0].Payload[0] != 3 {
		t.Fatalf("oldest remaining = %d, want 3", items[0].Payload[0])
	}
}

func TestQueueDropNewest(t *testing.T) {
	q, err := Open(Options{Path: filepath.Join(t.TempDir(), "q.db"), MaxBytes: 50, FullBehavior: DropNewest})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	ctx := context.Background()
	if err := q.Enqueue(ctx, pipeline.SignalLogs, make([]byte, 30)); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(ctx, pipeline.SignalLogs, make([]byte, 30)); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("want ErrQueueFull, got %v", err)
	}
}

func TestQueueExpiresOldItems(t *testing.T) {
	q, err := Open(Options{Path: filepath.Join(t.TempDir(), "q.db"), MaxBytes: 1 << 20, MaxAge: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	ctx := context.Background()
	_ = q.Enqueue(ctx, pipeline.SignalMetrics, []byte("old"))
	time.Sleep(20 * time.Millisecond)
	items, err := q.Peek(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 || q.Stats().Items != 0 || q.Stats().Dropped != 1 {
		t.Fatalf("expected expiry, got %d items stats=%+v", len(items), q.Stats())
	}
}
