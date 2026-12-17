// Package vpn runs Slynk's on/off logic for the tunnel and keeps torrents paused while it is down.
package vpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"slynk/internal/gluetun"
	"slynk/internal/qbt"
)

// Tunnel is the part of the gluetun client the controller needs.
type Tunnel interface {
	Status(ctx context.Context) (string, error)
	SetRunning(ctx context.Context, running bool) error
	PublicIP(ctx context.Context) (gluetun.PublicIP, error)
}

// Torrents is the part of the qBittorrent client the controller needs.
type Torrents interface {
	Torrents(ctx context.Context) ([]qbt.Torrent, error)
	Pause(ctx context.Context, hashes ...string) error
	Resume(ctx context.Context, hashes ...string) error
}

// States shown in the UI.
const (
	StateConnected     = "connected"
	StateConnecting    = "connecting"
	StateDisconnecting = "disconnecting"
	StateOff           = "off"
	StateError         = "error"
)

// View is a snapshot of the VPN for the UI.
type View struct {
	State     string     `json:"state"`
	Protected bool       `json:"protected"`
	Desired   string     `json:"desired"` // "on" or "off"
	IP        string     `json:"ip,omitempty"`
	Country   string     `json:"country,omitempty"`
	Region    string     `json:"region,omitempty"`
	City      string     `json:"city,omitempty"`
	Provider  string     `json:"provider,omitempty"`
	Since     *time.Time `json:"since,omitempty"`
	Error     string     `json:"error,omitempty"`
}

type persisted struct {
	Desired     string     `json:"desired"`
	PausedByVPN []string   `json:"pausedByVpn"`
	Since       *time.Time `json:"since,omitempty"`
}

// Controller owns the VPN state.
type Controller struct {
	tun       Tunnel
	qb        Torrents
	timeout   time.Duration
	statePath string
	onUp      func(context.Context)
	poll      time.Duration
	now       func() time.Time

	mu      sync.Mutex
	st      persisted
	busy    string // StateConnecting / StateDisconnecting while a switch runs
	lastErr string
}

// ErrBusy is returned when a switch is already running.
var ErrBusy = errors.New("the VPN is already switching, give it a moment")

// New creates a controller. dataDir may be empty to keep state in memory only.
// onUp runs after the tunnel connects and before torrents resume (used to rebind qBittorrent).
func New(tun Tunnel, qb Torrents, dataDir string, timeout time.Duration, onUp func(context.Context)) *Controller {
	c := &Controller{tun: tun, qb: qb, timeout: timeout, onUp: onUp, poll: time.Second, now: time.Now, st: persisted{Desired: "on"}}
	if dataDir != "" {
		c.statePath = filepath.Join(dataDir, "state.json")
		if b, err := os.ReadFile(c.statePath); err == nil {
			var p persisted
			if json.Unmarshal(b, &p) == nil && (p.Desired == "on" || p.Desired == "off") {
				c.st = p
			}
		}
	}
	return c
}

func (c *Controller) save() {
	if c.statePath == "" {
		return
	}
	b, _ := json.Marshal(c.st)
	tmp := c.statePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		slog.Warn("could not save VPN state", "err", err)
		return
	}
	if err := os.Rename(tmp, c.statePath); err != nil {
		slog.Warn("could not save VPN state", "err", err)
	}
}

// Desired returns "on" or "off".
func (c *Controller) Desired() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st.Desired
}

// View reads the tunnel and returns the current state.
func (c *Controller) View(ctx context.Context) View {
	c.mu.Lock()
	busy, desired, lastErr := c.busy, c.st.Desired, c.lastErr
	c.mu.Unlock()
	v := View{Desired: desired}

	status, err := c.tun.Status(ctx)
	if err != nil {
		v.State, v.Error = StateError, friendly(err)
		return v
	}
	var ip gluetun.PublicIP
	if status == "running" {
		ip, _ = c.tun.PublicIP(ctx)
	}
	switch {
	case busy != "":
		v.State = busy
	case status == "running" && ip.IP != "":
		v.State = StateConnected
	case status == "running", status == "starting":
		v.State = StateConnecting
	case status == "stopping":
		v.State = StateDisconnecting
	default:
		v.State = StateOff
	}
	if v.State == StateConnected {
		v.Protected = true
		v.IP, v.Country, v.Region, v.City, v.Provider = ip.IP, ip.Country, ip.Region, ip.City, ip.Org
	}
	if lastErr != "" && v.State != StateConnected {
		v.Error = lastErr
	}
	v.Since = c.track(v.State == StateConnected)
	return v
}

// track records when the tunnel came up and returns it while connected.
func (c *Controller) track(connected bool) *time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case connected && c.st.Since == nil:
		t := c.now()
		c.st.Since = &t
		c.save()
	case !connected && c.st.Since != nil && c.busy == "":
		c.st.Since = nil
		c.save()
	}
	if !connected {
		return nil
	}
	t := *c.st.Since
	return &t
}

// Set switches the VPN on or off. It returns at once; the switch runs in the background.
func (c *Controller) Set(on bool) error {
	c.mu.Lock()
	if c.busy != "" {
		c.mu.Unlock()
		return ErrBusy
	}
	c.st.Desired, c.lastErr = "off", ""
	c.busy = StateDisconnecting
	if on {
		c.st.Desired, c.busy = "on", StateConnecting
	}
	c.save()
	c.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), c.timeout+30*time.Second)
		defer cancel()
		var err error
		if on {
			err = c.up(ctx)
		} else {
			err = c.down(ctx)
		}
		c.mu.Lock()
		c.busy = ""
		if err != nil {
			c.lastErr = friendly(err)
			slog.Warn("VPN switch failed", "on", on, "err", err)
		}
		c.mu.Unlock()
	}()
	return nil
}

func (c *Controller) down(ctx context.Context) error {
	if err := c.pauseActive(ctx); err != nil {
		return fmt.Errorf("couldn't pause torrents, so the VPN was left on: %w", err)
	}
	if err := c.tun.SetRunning(ctx, false); err != nil {
		return err
	}
	return c.waitFor(ctx, 30*time.Second, func() (bool, error) {
		s, err := c.tun.Status(ctx)
		return s == "stopped", err
	}, "the VPN did not stop")
}

func (c *Controller) up(ctx context.Context) error {
	if err := c.tun.SetRunning(ctx, true); err != nil {
		return err
	}
	err := c.waitFor(ctx, c.timeout, func() (bool, error) {
		s, err := c.tun.Status(ctx)
		if err != nil || s != "running" {
			return false, err
		}
		ip, err := c.tun.PublicIP(ctx)
		return err == nil && ip.IP != "", nil
	}, "the VPN did not connect in time; torrents stay paused")
	if err != nil {
		return err
	}
	if c.onUp != nil {
		c.onUp(ctx)
	}
	return c.resumePaused(ctx)
}

func (c *Controller) waitFor(ctx context.Context, d time.Duration, ok func() (bool, error), msg string) error {
	deadline := time.NewTimer(d)
	defer deadline.Stop()
	tick := time.NewTicker(c.poll)
	defer tick.Stop()
	for {
		if done, _ := ok(); done {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New(msg)
		case <-tick.C:
		}
	}
}

// pauseActive pauses every torrent that is running and remembers which ones, so they can resume later.
func (c *Controller) pauseActive(ctx context.Context) error {
	list, err := c.qb.Torrents(ctx)
	if err != nil {
		return err
	}
	var hashes []string
	for _, t := range list {
		switch qbt.Simplify(t.State, t.Progress) {
		case qbt.StatusPaused, qbt.StatusDone, qbt.StatusError:
		default:
			hashes = append(hashes, t.Hash)
		}
	}
	if len(hashes) == 0 {
		return nil
	}
	if err := c.qb.Pause(ctx, hashes...); err != nil {
		return err
	}
	c.mu.Lock()
	c.st.PausedByVPN = dedupe(append(c.st.PausedByVPN, hashes...))
	c.save()
	c.mu.Unlock()
	return nil
}

func (c *Controller) resumePaused(ctx context.Context) error {
	c.mu.Lock()
	want := append([]string(nil), c.st.PausedByVPN...)
	c.mu.Unlock()
	if len(want) > 0 {
		if err := c.qb.Resume(ctx, want...); err != nil {
			return fmt.Errorf("connected, but couldn't resume torrents: %w", err)
		}
	}
	c.mu.Lock()
	c.st.PausedByVPN = nil
	c.save()
	c.mu.Unlock()
	return nil
}

// Reconcile enforces the saved choice. It is called regularly and after start-up:
// when the VPN is meant to be off, torrents stay paused and the tunnel stays down;
// when it is meant to be on, a stopped tunnel is started again.
func (c *Controller) Reconcile(ctx context.Context) {
	c.mu.Lock()
	busy, desired := c.busy, c.st.Desired
	c.mu.Unlock()
	if busy != "" {
		return
	}
	status, err := c.tun.Status(ctx)
	if err != nil {
		return
	}
	switch {
	case desired == "off" && status != "stopped":
		slog.Info("VPN is meant to be off; stopping it")
		_ = c.Set(false)
	case desired == "off":
		// Tunnel is down. Make sure nothing is left running in qBittorrent either.
		if err := c.pauseActive(ctx); err != nil {
			slog.Debug("reconcile: pause failed", "err", err)
		}
	case desired == "on" && status == "stopped":
		slog.Info("VPN is meant to be on; starting it")
		_ = c.Set(true)
	}
}

func friendly(err error) string {
	switch {
	case errors.Is(err, gluetun.ErrUnreachable):
		return "Can't reach the VPN container. Check that gluetun is running."
	case errors.Is(err, qbt.ErrUnreachable):
		return "Can't reach qBittorrent. Check that it is running."
	case errors.Is(err, context.DeadlineExceeded):
		return "The VPN took too long to answer."
	}
	return err.Error()
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := in[:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
