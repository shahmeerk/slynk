package vpn

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"slynk/internal/fakes"
	"slynk/internal/gluetun"
	"slynk/internal/qbt"
)

type rig struct {
	gl   *fakes.Gluetun
	qb   *fakes.QBT
	ctl  *Controller
	dir  string
	srvs []*httptest.Server
}

func newRig(t *testing.T, dir string) *rig {
	t.Helper()
	r := &rig{gl: fakes.NewGluetun("key"), qb: fakes.NewQBT("u", "p"), dir: dir}
	gs, qs := httptest.NewServer(r.gl), httptest.NewServer(r.qb)
	t.Cleanup(func() { gs.Close(); qs.Close() })
	r.ctl = New(gluetun.New(gs.URL, "key"), qbt.New(qs.URL, "u", "p"), dir, 3*time.Second, nil)
	r.ctl.poll = 10 * time.Millisecond
	return r
}

func (r *rig) seed(hash, state string, progress float64) {
	r.qb.Seed(qbt.Torrent{Hash: hash, Name: hash, State: state, Progress: progress, Size: 100})
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func settled(r *rig) bool {
	r.ctl.mu.Lock()
	defer r.ctl.mu.Unlock()
	return r.ctl.busy == ""
}

func TestConnectedView(t *testing.T) {
	r := newRig(t, "")
	v := r.ctl.View(context.Background())
	if v.State != StateConnected || !v.Protected || v.IP != "185.213.154.68" || v.Country != "Netherlands" || v.Since == nil {
		t.Fatalf("unexpected view: %+v", v)
	}
}

func TestTurningOffPausesFirstThenStopsTunnel(t *testing.T) {
	r := newRig(t, "")
	r.seed("aaaa", "downloading", 0.4)
	r.seed("bbbb", "stoppedDL", 0.2) // already paused by the user
	r.seed("cccc", "stalledUP", 1)   // finished, seeding
	if err := r.ctl.Set(false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "switch to finish", func() bool { return settled(r) })

	if r.gl.Status() != "stopped" {
		t.Fatal("tunnel still running")
	}
	for _, h := range []string{"aaaa", "cccc"} {
		if tt, _ := r.qb.Get(h); qbt.Simplify(tt.State, tt.Progress) == qbt.StatusDownloading || tt.State == "stalledUP" {
			t.Fatalf("%s not paused: %s", h, tt.State)
		}
	}
	if v := r.ctl.View(context.Background()); v.State != StateOff || v.Protected || v.Desired != "off" || v.Since != nil {
		t.Fatalf("view after off: %+v", v)
	}
}

func TestTurningOnWaitsForHealthyTunnelThenResumesOnlyItsOwn(t *testing.T) {
	r := newRig(t, "")
	r.seed("aaaa", "downloading", 0.4)
	r.seed("bbbb", "stoppedDL", 0.2) // user-paused: must stay paused
	_ = r.ctl.Set(false)
	waitFor(t, "off", func() bool { return settled(r) })

	r.gl.ConnectDelay = 150 * time.Millisecond
	if err := r.ctl.Set(true); err != nil {
		t.Fatal(err)
	}
	if v := r.ctl.View(context.Background()); v.State != StateConnecting {
		t.Fatalf("want connecting, got %s", v.State)
	}
	if tt, _ := r.qb.Get("aaaa"); tt.State == "downloading" {
		t.Fatal("resumed before the tunnel was healthy")
	}
	waitFor(t, "on", func() bool { return settled(r) })

	if tt, _ := r.qb.Get("aaaa"); tt.State != "downloading" {
		t.Fatalf("aaaa not resumed: %s", tt.State)
	}
	if tt, _ := r.qb.Get("bbbb"); tt.State != "stoppedDL" {
		t.Fatalf("user-paused torrent was resumed: %s", tt.State)
	}
	if v := r.ctl.View(context.Background()); v.State != StateConnected {
		t.Fatalf("want connected, got %+v", v)
	}
}

func TestConnectTimeoutKeepsTorrentsPaused(t *testing.T) {
	r := newRig(t, "")
	r.seed("aaaa", "downloading", 0.4)
	_ = r.ctl.Set(false)
	waitFor(t, "off", func() bool { return settled(r) })
	r.gl.ConnectDelay = time.Hour
	r.ctl.timeout = 100 * time.Millisecond
	_ = r.ctl.Set(true)
	waitFor(t, "timeout", func() bool { return settled(r) })

	if tt, _ := r.qb.Get("aaaa"); tt.State == "downloading" {
		t.Fatal("torrents resumed although the VPN never connected")
	}
	if v := r.ctl.View(context.Background()); v.Protected || v.Error == "" {
		t.Fatalf("expected an explained failure: %+v", v)
	}
}

func TestSecondSwitchWhileBusyIsRefused(t *testing.T) {
	r := newRig(t, "")
	r.gl.ConnectDelay = 300 * time.Millisecond
	_ = r.ctl.Set(false)
	waitFor(t, "off", func() bool { return settled(r) })
	_ = r.ctl.Set(true)
	if err := r.ctl.Set(false); err != ErrBusy {
		t.Fatalf("want ErrBusy, got %v", err)
	}
	waitFor(t, "settle", func() bool { return settled(r) })
}

func TestChoiceSurvivesRestartAndIsEnforced(t *testing.T) {
	dir := t.TempDir()
	r := newRig(t, dir)
	r.seed("aaaa", "downloading", 0.4)
	_ = r.ctl.Set(false)
	waitFor(t, "off", func() bool { return settled(r) })

	// Simulate a reboot: gluetun comes back with the tunnel running and qBittorrent resumes everything.
	r2 := newRig(t, dir)
	r2.seed("aaaa", "downloading", 0.4)
	if r2.ctl.Desired() != "off" {
		t.Fatal("desired state lost across restart")
	}
	r2.ctl.Reconcile(context.Background())
	waitFor(t, "enforced off", func() bool { return settled(r2) && r2.gl.Status() == "stopped" })
	if tt, _ := r2.qb.Get("aaaa"); tt.State == "downloading" {
		t.Fatal("torrent still running although the VPN is meant to be off")
	}
}

func TestReconcileRestartsTunnelWhenMeantToBeOn(t *testing.T) {
	r := newRig(t, "")
	r.gl.Drop()
	r.ctl.Reconcile(context.Background())
	waitFor(t, "tunnel back", func() bool { return settled(r) && r.gl.Status() == "running" })
}

func TestControlServerDownIsExplained(t *testing.T) {
	ctl := New(gluetun.New("http://127.0.0.1:1", "k"), qbt.New("http://127.0.0.1:1", "u", "p"), "", time.Second, nil)
	v := ctl.View(context.Background())
	if v.State != StateError || v.Protected || v.Error == "" {
		t.Fatalf("unexpected: %+v", v)
	}
}
