package qbt_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"slynk/internal/fakes"
	"slynk/internal/qbt"
)

func TestLoginWorksOnBothQBittorrentGenerations(t *testing.T) {
	for _, newAPI := range []bool{true, false} {
		f := fakes.NewQBT("slynk", "pw")
		f.NewAPI = newAPI
		srv := httptest.NewServer(f)
		c := qbt.New(srv.URL, "slynk", "pw")
		if v, err := c.Version(context.Background()); err != nil || v == "" {
			t.Fatalf("newAPI=%v: version=%q err=%v", newAPI, v, err)
		}
		bad := qbt.New(srv.URL, "slynk", "wrong")
		_, err := bad.Version(context.Background())
		if err == nil || !strings.Contains(err.Error(), "rejected the username or password") {
			t.Fatalf("newAPI=%v: wrong password should be explained, got %v", newAPI, err)
		}
		srv.Close()
	}
}

func TestSimplifyStates(t *testing.T) {
	cases := []struct {
		state string
		p     float64
		want  qbt.Status
	}{
		{"downloading", .3, qbt.StatusDownloading}, {"forcedDL", .3, qbt.StatusDownloading}, {"metaDL", 0, qbt.StatusMetadata},
		{"stalledDL", .3, qbt.StatusStalled}, {"queuedDL", 0, qbt.StatusQueued}, {"pausedDL", .3, qbt.StatusPaused}, {"stoppedDL", .3, qbt.StatusPaused},
		{"stoppedUP", 1, qbt.StatusDone}, {"pausedUP", 1, qbt.StatusDone}, {"stalledUP", 1, qbt.StatusSeeding}, {"uploading", 1, qbt.StatusSeeding},
		{"checkingResumeData", .5, qbt.StatusChecking}, {"moving", 1, qbt.StatusChecking}, {"missingFiles", .5, qbt.StatusError}, {"error", 0, qbt.StatusError},
		{"somethingNew", 1, qbt.StatusDone}, {"somethingNew", .2, qbt.StatusStalled},
	}
	for _, c := range cases {
		if got := qbt.Simplify(c.state, c.p); got != c.want {
			t.Errorf("qbt.Simplify(%q, %v) = %s, want %s", c.state, c.p, got, c.want)
		}
	}
}

func TestPauseFallsBackToV4Endpoints(t *testing.T) {
	f := fakes.NewQBT("u", "p")
	f.NewAPI = false
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := qbt.New(srv.URL, "u", "p")
	f.Seed(qbt.Torrent{Hash: "aa", State: "downloading", Progress: .1, Size: 1})
	if err := c.Pause(context.Background(), "aa"); err != nil {
		t.Fatal(err)
	}
	if tt, _ := f.Get("aa"); tt.State != "pausedDL" {
		t.Fatalf("state %s", tt.State)
	}
	if err := c.Resume(context.Background(), "aa"); err != nil {
		t.Fatal(err)
	}
	if tt, _ := f.Get("aa"); tt.State != "downloading" {
		t.Fatalf("state %s", tt.State)
	}
}
