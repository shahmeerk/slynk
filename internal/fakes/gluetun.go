// Package fakes holds in-memory stand-ins for gluetun, qBittorrent and Jellyfin.
// They back the unit tests, the no-Docker demo and the fast browser tests.
package fakes

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// Gluetun fakes gluetun's control server.
type Gluetun struct {
	APIKey       string
	ConnectDelay time.Duration // how long "starting" lasts
	IP           string
	Country      string
	City         string

	mu     sync.Mutex
	status string
	upAt   time.Time
	Calls  []string
}

// NewGluetun returns a fake with the tunnel running.
func NewGluetun(apiKey string) *Gluetun {
	return &Gluetun{APIKey: apiKey, status: "running", IP: "185.213.154.68", Country: "Netherlands", City: "Amsterdam"}
}

// Status returns the raw tunnel state.
func (g *Gluetun) Status() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.statusLocked()
}

func (g *Gluetun) statusLocked() string {
	if g.status == "starting" && time.Now().After(g.upAt) {
		g.status = "running"
	}
	return g.status
}

// Drop simulates the tunnel dying without being asked.
func (g *Gluetun) Drop() { g.mu.Lock(); g.status = "stopped"; g.mu.Unlock() }

func (g *Gluetun) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") != g.APIKey {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.Calls = append(g.Calls, r.Method+" "+r.URL.Path)
	switch {
	case r.URL.Path == "/v1/vpn/status" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]string{"status": g.statusLocked()})
	case r.URL.Path == "/v1/vpn/status" && r.Method == http.MethodPut:
		var b struct{ Status string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b.Status == "running" {
			if g.statusLocked() == "stopped" { // asking a running tunnel to start is a no-op, like the real thing
				g.status, g.upAt = "starting", time.Now().Add(g.ConnectDelay)
				if g.ConnectDelay == 0 {
					g.status = "running"
				}
			}
		} else {
			g.status = "stopped"
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"outcome": "ok"})
	case r.URL.Path == "/v1/publicip/ip":
		if g.statusLocked() != "running" {
			_ = json.NewEncoder(w).Encode(map[string]string{"public_ip": ""})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"public_ip": g.IP, "country": g.Country, "city": g.City, "organization": "Fake VPN"})
	default:
		http.NotFound(w, r)
	}
}
