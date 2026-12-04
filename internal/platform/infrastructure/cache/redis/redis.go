// Package redis implements short-lived state on Redis: agent presence,
// ingest rate limiting, distributed locks for HA background jobs and the
// pub/sub bus for control-plane notifications (AGENTS.md §2.2 D).
package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
)

const busChannel = "observepilot:agent-commands"

// Client wraps go-redis.
type Client struct {
	rdb      *goredis.Client
	instance string
}

// New connects to Redis using a redis:// URL.
func New(ctx context.Context, url string) (*Client, error) {
	opts, err := goredis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	rdb := goredis.NewClient(opts)
	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}
	host, _ := os.Hostname()
	return &Client{rdb: rdb, instance: host + "-" + strconv.Itoa(os.Getpid())}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.rdb.Close() }

// Ping checks connectivity.
func (c *Client) Ping(ctx context.Context) error { return c.rdb.Ping(ctx).Err() }

// Touch implements port.Presence.
func (c *Client) Touch(ctx context.Context, agentID string, at time.Time) error {
	return c.rdb.Set(ctx, "presence:"+agentID, at.Unix(), 10*time.Minute).Err()
}

// LastSeen implements port.Presence.
func (c *Client) LastSeen(ctx context.Context, agentID string) (time.Time, bool, error) {
	v, err := c.rdb.Get(ctx, "presence:"+agentID).Int64()
	if err == goredis.Nil {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return time.Unix(v, 0), true, nil
}

// Allow implements port.RateLimiter with a fixed one-second window.
func (c *Client) Allow(ctx context.Context, key string, perSecond int) (bool, error) {
	k := fmt.Sprintf("rl:%s:%d", key, time.Now().Unix())
	pipe := c.rdb.TxPipeline()
	incr := pipe.Incr(ctx, k)
	pipe.Expire(ctx, k, 2*time.Second)
	if _, err := pipe.Exec(ctx); err != nil {
		return true, err // fail open: telemetry must not be dropped on cache errors
	}
	return incr.Val() <= int64(perSecond), nil
}

// TryLock implements port.Locker (SET NX with TTL, renewed by the holder).
func (c *Client) TryLock(ctx context.Context, name string, ttl time.Duration) (bool, error) {
	key := "lock:" + name
	ok, err := c.rdb.SetNX(ctx, key, c.instance, ttl).Result()
	if err != nil || ok {
		return ok, err
	}
	holder, err := c.rdb.Get(ctx, key).Result()
	if err != nil {
		return false, nil
	}
	if holder == c.instance {
		return true, c.rdb.Expire(ctx, key, ttl).Err()
	}
	return false, nil
}

// Unlock implements port.Locker.
func (c *Client) Unlock(ctx context.Context, name string) error {
	key := "lock:" + name
	if holder, _ := c.rdb.Get(ctx, key).Result(); holder == c.instance {
		return c.rdb.Del(ctx, key).Err()
	}
	return nil
}

// Publish implements port.Bus (fan-out to every API replica).
func (c *Client) Publish(ctx context.Context, msg port.AgentCommand) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return c.rdb.Publish(ctx, busChannel, b).Err()
}

// Subscribe implements port.Bus.
func (c *Client) Subscribe(ctx context.Context) (<-chan port.AgentCommand, error) {
	sub := c.rdb.Subscribe(ctx, busChannel)
	if _, err := sub.Receive(ctx); err != nil {
		return nil, err
	}
	out := make(chan port.AgentCommand, 64)
	go func() {
		defer close(out)
		defer sub.Close()
		ch := sub.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case m, ok := <-ch:
				if !ok {
					return
				}
				var cmd port.AgentCommand
				if json.Unmarshal([]byte(m.Payload), &cmd) == nil {
					select {
					case out <- cmd:
					default: // slow consumer; agents still poll as fallback
					}
				}
			}
		}
	}()
	return out, nil
}
