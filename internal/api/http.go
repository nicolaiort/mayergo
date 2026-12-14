// Package api provides a sequential, rate-aware JSON client for one service.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

var ErrUnauthorized = errors.New("authorization failed")
var client = http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type Client struct {
	Header, Value string
	Spacing       time.Duration
	next          time.Time
}

func (c *Client) schedule(h http.Header, status int) {
	now := time.Now()
	c.next = now.Add(c.Spacing)
	if n, err := strconv.Atoi(h.Get("X-RateLimit-Limit")); err == nil && n > 0 {
		c.next = maxTime(c.next, now.Add(time.Minute/time.Duration(n)))
	}
	if status == 429 || h.Get("X-RateLimit-Remaining") == "0" {
		reset, _ := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
		until := time.Unix(reset, 0)
		retry := h.Get("Retry-After")
		if seconds, err := strconv.Atoi(retry); err == nil {
			until = maxTime(until, now.Add(time.Duration(seconds)*time.Second))
		} else if date, err := http.ParseTime(retry); err == nil {
			until = maxTime(until, date)
		}
		if until.Before(now) {
			until = now.Add(time.Minute)
		}
		c.next = maxTime(c.next, until)
	}
}
func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (c *Client) Do(ctx context.Context, url string, body []byte, write bool, out any) error {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	for attempt := 0; ; attempt++ {
		if delay := time.Until(c.next); delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
		if err != nil {
			return errors.New("invalid API request")
		}
		req.Header.Set(c.Header, c.Value)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err == nil {
			code := resp.StatusCode
			c.schedule(resp.Header, code)
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
			_ = resp.Body.Close()
			switch {
			case code == 401 || code == 403:
				return ErrUnauthorized
			case code == 200 && readErr == nil:
				if json.Unmarshal(data, out) != nil {
					return errors.New("invalid API response")
				}
				return nil
			case code != 429 && code != 408 && code < 500 && readErr == nil:
				return fmt.Errorf("HTTP %d", code)
			default:
				err = fmt.Errorf("HTTP %d or interrupted response", code)
			}
		} else {
			err = errors.New("API connection failed")
			c.next = time.Now().Add(c.Spacing)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if write || attempt >= 2 {
			return err
		}
		c.next = maxTime(c.next, time.Now().Add(250*time.Millisecond<<attempt))
	}
}
