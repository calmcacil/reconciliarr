// Package httpapi keeps credentials and retry rules at the transport boundary.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrNotFound = errors.New("HTTP 404")

type Client struct {
	base, header, credential string
	apply                    bool
	http                     http.Client
}

func client(base string) *Client {
	return &Client{base: strings.TrimRight(base, "/"), http: http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func Arr(base, key string) *Client {
	c := client(base)
	c.header, c.credential = "X-Api-Key", key
	return c
}

func Jellyfin(base, key string, apply bool) *Client {
	c := client(base)
	c.header = "Authorization"
	c.credential = `MediaBrowser Client="Reconciliarr", Device="CLI", DeviceId="reconciliarr", Version="1.0.0", Token="` + key + `"`
	c.apply = apply
	return c
}

func (c *Client) Get(ctx context.Context, path string, q url.Values, out any) error {
	for attempt := 0; ; attempt++ {
		retry, err := c.request(ctx, http.MethodGet, path, q, nil, out)
		if !retry || attempt == 2 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond << attempt):
		}
	}
}

func (c *Client) Post(ctx context.Context, path string, q url.Values, body, out any) error {
	search := path == "/Items/RemoteSearch/Series" || path == "/Items/RemoteSearch/Movie"
	if c.header != "Authorization" || (!c.apply && !search) {
		return errors.New("write disabled")
	}
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return errors.New("invalid request payload")
		}
	}
	_, err := c.request(ctx, http.MethodPost, path, q, data, out)
	return err
}

func (c *Client) request(ctx context.Context, method, path string, q url.Values, body []byte, out any) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") {
		return false, errors.New("invalid API path")
	}
	target := c.base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return false, errors.New("invalid API request")
	}
	req.Header.Set(c.header, c.credential)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		// A transport error can contain a complete URL including remote image tokens.
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return true, fmt.Errorf("%s timed out", method)
		}
		return true, fmt.Errorf("%s connection failed (check service address and TLS)", method)
	}
	defer resp.Body.Close()
	code := resp.StatusCode
	if code == 404 {
		return false, ErrNotFound
	}
	if code < 200 || code >= 300 {
		return code == 408 || code == 429 || code == 500 || code == 502 || code == 503 || code == 504, fmt.Errorf("%s HTTP %d", method, code)
	}
	const limit = 64 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return true, errors.New("incomplete API response")
	}
	if len(data) > limit {
		return false, errors.New("API response exceeds 64 MiB")
	}
	if out != nil && (bytes.Equal(bytes.TrimSpace(data), []byte("null")) || json.Unmarshal(data, out) != nil) {
		return false, errors.New("invalid or unexpected API response")
	}
	return false, nil
}
