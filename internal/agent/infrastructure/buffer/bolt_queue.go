// Package buffer implements the durable, bounded telemetry queue on top of
// bbolt (AGENTS.md §10 "Buffering"). The queue survives restarts and
// platform outages, enforces a maximum disk usage and a maximum age and has
// explicit behaviour when full.
package buffer

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
)

var bucketItems = []byte("items")

// ErrQueueFull is returned when the queue is full and the full behaviour is drop_newest.
var ErrQueueFull = errors.New("telemetry queue full")

// FullBehavior controls what happens when the queue reaches MaxBytes.
type FullBehavior string

// Full behaviours.
const (
	DropOldest FullBehavior = "drop_oldest" // evict the oldest batches (favor fresh data)
	DropNewest FullBehavior = "drop_newest" // reject new batches (favor history)
)

// Options configure the queue.
type Options struct {
	Path         string
	MaxBytes     int64
	MaxAge       time.Duration
	FullBehavior FullBehavior
}

// BoltQueue is a persistent FIFO queue.
type BoltQueue struct {
	db   *bolt.DB
	opts Options

	mu      sync.Mutex
	items   int64
	bytes   int64
	dropped atomic.Int64
}

const headerLen = 1 + 8 // signal + created unix nanos

// Open opens (or creates) the queue file.
func Open(opts Options) (*BoltQueue, error) {
	if opts.MaxBytes <= 0 {
		return nil, errors.New("buffer: MaxBytes must be positive")
	}
	if opts.FullBehavior == "" {
		opts.FullBehavior = DropOldest
	}
	if err := os.MkdirAll(filepath.Dir(opts.Path), 0o750); err != nil {
		return nil, fmt.Errorf("buffer: create dir: %w", err)
	}
	db, err := bolt.Open(opts.Path, 0o600, &bolt.Options{Timeout: 5 * time.Second, NoFreelistSync: true})
	if err != nil {
		return nil, fmt.Errorf("buffer: open %s: %w", opts.Path, err)
	}
	q := &BoltQueue{db: db, opts: opts}
	err = db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(bucketItems)
		if err != nil {
			return err
		}
		return b.ForEach(func(_, v []byte) error {
			q.items++
			q.bytes += int64(len(v))
			return nil
		})
	})
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return q, nil
}

// Enqueue appends a payload.
func (q *BoltQueue) Enqueue(_ context.Context, sig pipeline.Signal, payload []byte) error {
	size := int64(len(payload) + headerLen)
	if size > q.opts.MaxBytes {
		q.dropped.Add(1)
		return fmt.Errorf("buffer: batch of %d bytes exceeds queue capacity", size)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketItems)
		if q.bytes+size > q.opts.MaxBytes {
			if q.opts.FullBehavior == DropNewest {
				q.dropped.Add(1)
				return ErrQueueFull
			}
			c := b.Cursor()
			for k, v := c.First(); k != nil && q.bytes+size > q.opts.MaxBytes; k, v = c.First() {
				if err := c.Delete(); err != nil {
					return err
				}
				q.items--
				q.bytes -= int64(len(v))
				q.dropped.Add(1)
			}
		}
		seq, err := b.NextSequence()
		if err != nil {
			return err
		}
		val := make([]byte, size)
		val[0] = byte(sig)
		binary.BigEndian.PutUint64(val[1:9], uint64(time.Now().UnixNano()))
		copy(val[headerLen:], payload)
		if err := b.Put(itob(seq), val); err != nil {
			return err
		}
		q.items++
		q.bytes += size
		return nil
	})
}

// Peek returns up to max of the oldest items without removing them. Items
// older than MaxAge are expired (dropped) on the way.
func (q *BoltQueue) Peek(_ context.Context, max int) ([]pipeline.QueueItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []pipeline.QueueItem
	var expired [][]byte
	var expiredBytes int64
	cutoff := time.Time{}
	if q.opts.MaxAge > 0 {
		cutoff = time.Now().Add(-q.opts.MaxAge)
	}
	err := q.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bucketItems).Cursor()
		for k, v := c.First(); k != nil && len(out) < max; k, v = c.Next() {
			if len(v) < headerLen {
				expired = append(expired, append([]byte(nil), k...))
				expiredBytes += int64(len(v))
				continue
			}
			created := time.Unix(0, int64(binary.BigEndian.Uint64(v[1:9])))
			if !cutoff.IsZero() && created.Before(cutoff) {
				expired = append(expired, append([]byte(nil), k...))
				expiredBytes += int64(len(v))
				continue
			}
			payload := make([]byte, len(v)-headerLen)
			copy(payload, v[headerLen:])
			out = append(out, pipeline.QueueItem{ID: binary.BigEndian.Uint64(k), Signal: pipeline.Signal(v[0]), Payload: payload, Created: created})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(expired) > 0 {
		err = q.db.Update(func(tx *bolt.Tx) error {
			b := tx.Bucket(bucketItems)
			for _, k := range expired {
				if err := b.Delete(k); err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil {
			q.items -= int64(len(expired))
			q.bytes -= expiredBytes
			q.dropped.Add(int64(len(expired)))
		}
	}
	return out, err
}

// Ack removes delivered items.
func (q *BoltQueue) Ack(ids ...uint64) error {
	if len(ids) == 0 {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketItems)
		for _, id := range ids {
			k := itob(id)
			v := b.Get(k)
			if v == nil {
				continue
			}
			size := int64(len(v))
			if err := b.Delete(k); err != nil {
				return err
			}
			q.items--
			q.bytes -= size
		}
		return nil
	})
}

// Stats implements pipeline.Queue.
func (q *BoltQueue) Stats() pipeline.QueueStats {
	q.mu.Lock()
	defer q.mu.Unlock()
	return pipeline.QueueStats{Items: q.items, Bytes: q.bytes, MaxBytes: q.opts.MaxBytes, Dropped: q.dropped.Load()}
}

// Close closes the underlying database.
func (q *BoltQueue) Close() error { return q.db.Close() }

func itob(v uint64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, v)
	return b
}

var _ pipeline.Queue = (*BoltQueue)(nil)
