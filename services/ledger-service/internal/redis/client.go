// Package redis is a dependency-free Upstash Redis REST client. It speaks the
// Upstash HTTP command protocol (and the serverless-redis-http compatible
// facade) so serverless functions never hold a TCP pool. When no REST URL is
// configured it degrades to an in-process TTL map, which keeps local demos and
// unit tests working without any external dependency.
package redis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type Client struct {
	url   string
	token string
	http  *http.Client
	mem   *memoryStore
}

type entry struct {
	value     string
	expiresAt time.Time
}

type memoryStore struct {
	mu sync.Mutex
	m  map[string]entry
}

func New(restURL, token string) *Client {
	c := &Client{
		url:   restURL,
		token: token,
		http:  &http.Client{Timeout: 4 * time.Second},
	}
	if restURL == "" {
		c.mem = &memoryStore{m: make(map[string]entry)}
	}
	return c
}

func (c *Client) Mode() string {
	if c.mem != nil {
		return "memory"
	}
	return "upstash-rest"
}

type restResponse struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

func (c *Client) command(ctx context.Context, args ...any) (json.RawMessage, error) {
	if c.mem != nil {
		return c.memoryCommand(args...)
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("redis rest: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("redis rest status %d: %s", resp.StatusCode, string(body))
	}
	var out restResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("redis rest decode: %w", err)
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Result, nil
}

func (c *Client) memoryCommand(args ...any) (json.RawMessage, error) {
	if len(args) < 2 {
		return nil, errors.New("redis: command requires at least 2 arguments")
	}
	cmd := fmt.Sprint(args[0])
	key := fmt.Sprint(args[1])
	c.mem.mu.Lock()
	defer c.mem.mu.Unlock()
	now := time.Now()

	get := func() (entry, bool) {
		e, ok := c.mem.m[key]
		if !ok {
			return entry{}, false
		}
		if !e.expiresAt.IsZero() && now.After(e.expiresAt) {
			delete(c.mem.m, key)
			return entry{}, false
		}
		return e, true
	}

	switch cmd {
	case "PING":
		return json.RawMessage(`"PONG"`), nil
	case "GET":
		e, ok := get()
		if !ok {
			return json.RawMessage("null"), nil
		}
		b, _ := json.Marshal(e.value)
		return b, nil
	case "SET":
		e := entry{value: fmt.Sprint(args[2])}
		nx := false
		for i := 3; i < len(args); i++ {
			switch fmt.Sprint(args[i]) {
			case "NX":
				nx = true
			case "EX":
				if i+1 < len(args) {
					secs, _ := strconv.Atoi(fmt.Sprint(args[i+1]))
					e.expiresAt = now.Add(time.Duration(secs) * time.Second)
					i++
				}
			}
		}
		if nx {
			if _, ok := get(); ok {
				return json.RawMessage("null"), nil
			}
		}
		c.mem.m[key] = e
		return json.RawMessage(`"OK"`), nil
	case "DEL":
		delete(c.mem.m, key)
		return json.RawMessage("1"), nil
	case "EXISTS":
		_, ok := get()
		if ok {
			return json.RawMessage("1"), nil
		}
		return json.RawMessage("0"), nil
	default:
		return nil, fmt.Errorf("redis: unsupported memory command %s", cmd)
	}
}

func (c *Client) Ping(ctx context.Context) error {
	_, err := c.command(ctx, "PING")
	return err
}

func (c *Client) Get(ctx context.Context, key string) (string, bool, error) {
	raw, err := c.command(ctx, "GET", key)
	if err != nil {
		return "", false, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return "", false, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false, err
	}
	return s, true, nil
}

func (c *Client) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	args := []any{"SET", key, value}
	if ttl > 0 {
		args = append(args, "EX", int(ttl.Seconds()))
	}
	_, err := c.command(ctx, args...)
	return err
}

// SetNX returns true only when the key did not exist.
func (c *Client) SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	args := []any{"SET", key, value, "NX"}
	if ttl > 0 {
		args = append(args, "EX", int(ttl.Seconds()))
	}
	raw, err := c.command(ctx, args...)
	if err != nil {
		return false, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return false, nil
	}
	return true, nil
}

func (c *Client) Del(ctx context.Context, key string) error {
	_, err := c.command(ctx, "DEL", key)
	return err
}
