package app

import (
	"context"
	"io"
	"log/slog"
	"time"

	"slynk/internal/qbt"
)

func copyN(dst io.Writer, src io.Reader, n int64) (int64, error) {
	return io.Copy(dst, io.LimitReader(src, n))
}

// applyLoop pushes preferences to qBittorrent until it answers, then refreshes them now and then.
func (a *App) applyLoop(ctx context.Context) {
	wait := 3 * time.Second
	for {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := a.applyQBT(cctx)
		cancel()
		if err != nil {
			slog.Warn("waiting for qBittorrent to accept settings", "err", err)
			wait = min(wait*2, time.Minute)
		} else {
			slog.Info("qBittorrent settings applied")
			wait = 10 * time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// superviseLoop enforces the VPN choice, guards disk space and tells Jellyfin about finished downloads.
func (a *App) superviseLoop(ctx context.Context) {
	seen := map[string]bool{}
	first := true
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		a.vpn.Reconcile(cctx)
		if tors, err := a.qb.Torrents(cctx); err == nil {
			a.guardDisk(cctx, tors)
			a.watchCompletions(cctx, tors, seen, first)
			first = false
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// guardDisk pauses running downloads when free space drops under the minimum.
func (a *App) guardDisk(ctx context.Context, tors []qbt.Torrent) {
	d := a.diskView()
	if d.Total == 0 || int64(d.Free) >= a.cfg.DiskMinBytes {
		return
	}
	var hashes []string
	for _, t := range tors {
		switch qbt.Simplify(t.State, t.Progress) {
		case qbt.StatusDownloading, qbt.StatusStalled, qbt.StatusQueued, qbt.StatusMetadata:
			hashes = append(hashes, t.Hash)
		}
	}
	if len(hashes) == 0 {
		return
	}
	if err := a.qb.Pause(ctx, hashes...); err == nil {
		a.diskPaused.Add(int64(len(hashes)))
		slog.Warn("disk almost full: downloads paused", "count", len(hashes), "freeGB", d.Free>>30)
	}
}

// watchCompletions asks Jellyfin to rescan when a download finishes. Torrents already complete at
// start-up are ignored so a restart doesn't trigger a scan.
func (a *App) watchCompletions(ctx context.Context, tors []qbt.Torrent, seen map[string]bool, first bool) {
	fresh := false
	for _, t := range tors {
		if t.Progress >= 1 && !seen[t.Hash] {
			seen[t.Hash] = true
			fresh = fresh || !first
		}
	}
	if fresh {
		a.lib.Invalidate()
		if a.jf.Configured() {
			if err := a.jf.Refresh(ctx); err != nil {
				slog.Warn("couldn't ask Jellyfin to rescan", "err", err)
			}
		}
	}
}
