// Package logging implements log collectors: Docker container logs, file
// tailing (Kubernetes pod logs, arbitrary log files) and journald.
package logging

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Checkpoints persists read positions so logs are not duplicated or lost
// across agent restarts.
type Checkpoints struct {
	path string

	mu    sync.Mutex
	data  map[string]string
	dirty bool
}

// OpenCheckpoints loads checkpoints from path.
func OpenCheckpoints(path string) *Checkpoints {
	c := &Checkpoints{path: path, data: map[string]string{}}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &c.data)
	}
	return c
}

// Get returns the checkpoint value for key.
func (c *Checkpoints) Get(key string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.data[key]
}

// Set updates a checkpoint in memory.
func (c *Checkpoints) Set(key, value string) {
	c.mu.Lock()
	if c.data[key] != value {
		c.data[key] = value
		c.dirty = true
	}
	c.mu.Unlock()
}

// Delete removes a checkpoint.
func (c *Checkpoints) Delete(key string) {
	c.mu.Lock()
	if _, ok := c.data[key]; ok {
		delete(c.data, key)
		c.dirty = true
	}
	c.mu.Unlock()
}

// Flush writes checkpoints to disk if changed.
func (c *Checkpoints) Flush() error {
	c.mu.Lock()
	if !c.dirty {
		c.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(c.data)
	c.dirty = false
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o750); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// RunFlusher flushes periodically until stop is closed.
func (c *Checkpoints) RunFlusher(stop <-chan struct{}, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			_ = c.Flush()
			return
		case <-t.C:
			_ = c.Flush()
		}
	}
}
