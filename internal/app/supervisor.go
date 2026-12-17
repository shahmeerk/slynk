package app

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"time"

	"slynk/internal/qbt"
	"slynk/internal/scan"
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
	scanned := map[string]bool{} // torrents already handed to the virus scanner (or found scanned) this run
	first := true
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		a.vpn.Reconcile(cctx)
		if tors, err := a.qb.Torrents(cctx); err == nil {
			a.guardDisk(cctx, tors)
			a.stopFinished(cctx, tors)
			a.watchCompletions(cctx, tors, seen, first)
			a.queueScans(tors, scanned)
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

// queueScans hands each finished download to the virus scanner once. Downloads finished before Slynk
// started are included: anything without a result gets scanned. Only downloads are scanned, never the
// rest of the library.
func (a *App) queueScans(tors []qbt.Torrent, done map[string]bool) {
	if a.scans == "" {
		return
	}
	var waiting []qbt.Torrent
	for _, t := range tors {
		if t.Progress >= 1 && !done[t.Hash] {
			waiting = append(waiting, t)
		}
	}
	if len(waiting) == 0 {
		return
	}
	entries, err := a.lib.List()
	if err != nil {
		return
	}
	for _, t := range waiting {
		for _, e := range entries {
			if !e.Contains(t.ContentPath) {
				continue
			}
			rel, err := filepath.Rel(a.lib.LibraryDir(), e.AbsPath)
			if err != nil {
				break
			}
			queued, err := a.scans.Enqueue(scan.Request{ID: e.ID, Path: filepath.ToSlash(rel), Name: e.Title})
			if err != nil {
				slog.Warn("couldn't queue a virus scan", "name", e.Title, "err", err)
				break
			}
			if queued {
				slog.Info("queued a virus scan", "name", e.Title)
			}
			done[t.Hash] = true
			break
		}
		// Not in the library yet (still being moved out of the incomplete folder): try again next round.
	}
}

// stopFinished stops any finished torrent that is still sharing, so nothing is uploaded once a download is
// complete. qBittorrent's limits (ratio 0, seeding time 0) normally do this first; this catches torrents
// added before those limits, torrents with their own limits, and finished ones resumed by hand.
func (a *App) stopFinished(ctx context.Context, tors []qbt.Torrent) {
	var hashes []string
	for _, t := range tors {
		if t.Progress < 1 {
			continue
		}
		switch t.State {
		case "uploading", "stalledUP", "forcedUP", "queuedUP":
			hashes = append(hashes, t.Hash)
		}
	}
	if len(hashes) == 0 {
		return
	}
	if err := a.qb.Pause(ctx, hashes...); err != nil {
		slog.Warn("couldn't stop finished torrents from seeding", "err", err)
		return
	}
	slog.Info("stopped finished torrents so they don't seed", "count", len(hashes))
}
