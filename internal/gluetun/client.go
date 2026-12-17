// Package gluetun is a client for gluetun's HTTP control server.
package gluetun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client talks to gluetun's control server using an API key.
type Client struct {
	base, key string
	hc        *http.Client
}

// New returns a client for baseURL.
func New(baseURL, apiKey string) *Client {
	return &Client{base: baseURL, key: apiKey, hc: &http.Client{Timeout: 10 * time.Second}}
}

// ErrUnreachable is returned when the control server cannot be contacted.
var ErrUnreachable = errors.New("gluetun is not reachable")

func (c *Client) call(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return errors.New("gluetun refused the API key")
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("gluetun answered %d for %s", resp.StatusCode, path)
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// Status returns the tunnel state: "running", "stopped", "starting" or "stopping".
func (c *Client) Status(ctx context.Context) (string, error) {
	var out struct {
		Outcome string `json:"outcome"`
		Status  string `json:"status"`
	}
	if err := c.call(ctx, http.MethodGet, "/v1/vpn/status", nil, &out); err != nil {
		return "", err
	}
	if out.Status == "" {
		return out.Outcome, nil
	}
	return out.Status, nil
}

// SetRunning starts or stops the tunnel.
func (c *Client) SetRunning(ctx context.Context, running bool) error {
	s := "stopped"
	if running {
		s = "running"
	}
	return c.call(ctx, http.MethodPut, "/v1/vpn/status", map[string]string{"status": s}, nil)
}

// PublicIP describes where the tunnel exits.
type PublicIP struct {
	IP      string `json:"public_ip"`
	Country string `json:"country"`
	Region  string `json:"region"`
	City    string `json:"city"`
	Org     string `json:"organization"`
}

// PublicIP returns the tunnel's exit address. The IP is empty while the tunnel is down.
func (c *Client) PublicIP(ctx context.Context) (PublicIP, error) {
	var p PublicIP
	err := c.call(ctx, http.MethodGet, "/v1/publicip/ip", nil, &p)
	return p, err
}
