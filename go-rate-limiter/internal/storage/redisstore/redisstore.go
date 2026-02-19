package redisstore

import (
	"context"
	"fmt"
	"time"
)

type Store struct {
	c *client
}

func New(addr, _password string, _db int) (*Store, error) {
	// For this challenge we implement a minimal Redis client over RESP.
	// (AUTH/SELECT are omitted for simplicity; keep REDIS_PASSWORD empty and DB=0)
	c := newClient(addr)
	// Ping
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := cDo(ctx, c, "PING")
	if err != nil {
		return nil, err
	}
	return &Store{c: c}, nil
}

func (s *Store) Close() error { return s.c.close() }

func (s *Store) IsBlocked(ctx context.Context, key string) (time.Duration, error) {
	// TTL returns:
	//  -2 if key doesn't exist
	//  -1 if key exists but has no expire
	//  >=0 TTL in seconds
	rep, err := cDo(ctx, s.c, "TTL", key)
	if err != nil {
		return 0, err
	}
	sec := rep.(int64)
	if sec <= 0 {
		return 0, nil
	}
	return time.Duration(sec) * time.Second, nil
}

func (s *Store) IncFixedWindow(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	// Use Lua for atomic INCR + PEXPIRE on first write
	script := `
local v = redis.call("INCR", KEYS[1])
if v == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return v
`
	ms := ttl.Milliseconds()
	if ms <= 0 {
		ms = 1000
	}
	rep, err := cDo(ctx, s.c, "EVAL", script, "1", key, fmt.Sprintf("%d", ms))
	if err != nil {
		return 0, err
	}
	return rep.(int64), nil
}

func (s *Store) Block(ctx context.Context, key string, ttl time.Duration) error {
	// SET key 1 EX <seconds>
	sec := int64(ttl.Seconds())
	if sec <= 0 {
		sec = 1
	}
	_, err := cDo(ctx, s.c, "SET", key, "1", "EX", fmt.Sprintf("%d", sec))
	return err
}

func cDo(ctx context.Context, c *client, cmd ...string) (any, error) {
	// crude context support: set deadline per call
	deadline, ok := ctx.Deadline()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureConn(); err != nil {
		return nil, err
	}
	if ok {
		_ = c.conn.SetDeadline(deadline)
	} else {
		_ = c.conn.SetDeadline(time.Now().Add(5 * time.Second))
	}

	if err := writeArray(c.w, cmd); err != nil {
		_ = c.conn.Close()
		c.conn = nil
		return nil, err
	}
	if err := c.w.Flush(); err != nil {
		_ = c.conn.Close()
		c.conn = nil
		return nil, err
	}
	rep, err := readReply(c.r)
	if err != nil {
		_ = c.conn.Close()
		c.conn = nil
		return nil, err
	}
	// reset deadline
	_ = c.conn.SetDeadline(time.Time{})
	return rep, nil
}
