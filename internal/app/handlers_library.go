package app

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"slynk/internal/jellyfin"
	"slynk/internal/media"
	"slynk/internal/quality"
	"slynk/internal/scan"
)

// LibraryEntry is a library item plus what Jellyfin knows about it.
type LibraryEntry struct {
	media.Entry
	Poster      string          `json:"poster,omitempty"`
	InJellyfin  bool            `json:"inJellyfin"`
	JellyfinURL string          `json:"jellyfinUrl,omitempty"`
	Quality     *quality.Report `json:"quality,omitempty"`
	Scan        *ScanView       `json:"scan,omitempty"`
}

// ScanView is the virus-scan state of a download, as the library shows it.
type ScanView struct {
	State   string        `json:"state"` // queued, scanning, offline, clean, infected, error
	Scanned int           `json:"scanned,omitempty"`
	Skipped int           `json:"skipped,omitempty"`
	Threats []scan.Threat `json:"threats,omitempty"`
	Error   string        `json:"error,omitempty"`
}

func (a *App) scanView(id string) *ScanView {
	if a.scans == "" {
		return nil
	}
	st, res := a.scans.State(id)
	switch {
	case st == "":
		return nil
	case res != nil:
		return &ScanView{State: res.Status, Scanned: res.Scanned, Skipped: res.Skipped, Threats: res.Threats, Error: res.Error}
	case !a.scans.ScannerAlive():
		return &ScanView{State: "offline"}
	}
	return &ScanView{State: st}
}

var jfIDRe = regexp.MustCompile(`^[0-9a-fA-F-]{32,36}$`)

func (a *App) jellyfinItems(ctx context.Context) []jellyfin.Item {
	if !a.jf.Configured() {
		return nil
	}
	a.itemsMu.Lock()
	defer a.itemsMu.Unlock()
	if a.items != nil && time.Since(a.itemsAt) < 20*time.Second {
		return a.items
	}
	items, err := a.jf.Items(ctx)
	if err != nil {
		slog.Debug("jellyfin items", "err", err)
		return a.items // keep the last good list
	}
	a.items, a.itemsAt = items, time.Now()
	return items
}

func (a *App) handleLibrary(w http.ResponseWriter, r *http.Request) {
	list, err := a.lib.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Couldn't read the library folder. Check the media path.")
		return
	}
	items := a.jellyfinItems(r.Context())
	out := make([]LibraryEntry, 0, len(list))
	var ids []string
	itemOf := make([]string, len(list)) // Jellyfin id of each entry's movie or video, if any
	for i, e := range list {
		le := LibraryEntry{Entry: e, Scan: a.scanView(e.ID)}
		if it := jellyfin.MatchPath(items, e.AbsPath); it != nil {
			le.InJellyfin = true
			if it.Type != "Series" {
				ids = append(ids, it.ID)
				itemOf[i] = it.ID
			}
			if it.HasPoster {
				le.Poster = "/api/poster/" + it.ID
			}
			if a.cfg.JellyfinPublicURL != "" {
				le.JellyfinURL = a.cfg.JellyfinPublicURL + "/web/index.html#!/details?id=" + it.ID
			}
		}
		out = append(out, le)
	}
	if len(ids) > 0 {
		reports := a.qualityReports(r.Context(), ids)
		for i, id := range itemOf {
			if id != "" {
				out[i].Quality = reports[id]
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": out})
}

// qualityReports returns a playback report per Jellyfin item id. Reports are kept: a file's streams don't change
// (a replaced file gets a new item id). Missing ones are fetched in small batches.
func (a *App) qualityReports(ctx context.Context, ids []string) map[string]*quality.Report {
	a.qualityMu.Lock()
	defer a.qualityMu.Unlock()
	if a.quality == nil || len(a.quality) > 5000 {
		a.quality = map[string]*quality.Report{}
	}
	var missing []string
	for _, id := range ids {
		if _, ok := a.quality[id]; !ok {
			missing = append(missing, id)
		}
	}
	for start := 0; start < len(missing) && start < 200; start += 40 {
		batch := missing[start:min(start+40, len(missing))]
		streams, err := a.jf.Streams(ctx, batch)
		if err != nil {
			slog.Debug("jellyfin streams", "err", err)
			break
		}
		for _, id := range batch {
			if s, ok := streams[id]; ok && len(s) > 0 {
				a.quality[id] = quality.Assess(s, a.cfg.Player)
			}
		}
	}
	out := make(map[string]*quality.Report, len(ids))
	for _, id := range ids {
		out[id] = a.quality[id]
	}
	return out
}

func (a *App) handlePoster(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !jfIDRe.MatchString(id) || !a.jf.Configured() {
		http.NotFound(w, r)
		return
	}
	body, ctype, err := a.jf.Poster(r.Context(), id, 360)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = body.Close() }()
	if !strings.HasPrefix(ctype, "image/") || strings.Contains(ctype, "svg") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	_, _ = copyN(w, body, 8<<20)
}

var streamable = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
	".mkv": "video/x-matroska", ".ogv": "video/ogg",
}

func (a *App) handleStream(w http.ResponseWriter, r *http.Request) {
	f, st, err := a.lib.OpenFile(r.PathValue("id"), r.URL.Query().Get("file"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "That file isn't in the library any more.")
		return
	}
	defer func() { _ = f.Close() }()
	ctype, ok := streamable[strings.ToLower(path.Ext(st.Name()))]
	if !ok {
		writeErr(w, http.StatusUnsupportedMediaType, "Only video files can be previewed.")
		return
	}
	// Large files take longer than the server's normal write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": st.Name()}))
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

func (a *App) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("confirm") != "delete" {
		writeErr(w, http.StatusBadRequest, "Deleting needs confirmation.")
		return
	}
	e, err := a.lib.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "That item isn't in the library any more.")
		return
	}
	var warnings []string
	removed := 0

	// 1. Remove matching torrents (and their files) from qBittorrent.
	if tors, err := a.qb.Torrents(r.Context()); err != nil {
		warnings = append(warnings, "Couldn't reach qBittorrent, so its torrent entry may still be listed.")
	} else {
		var hashes []string
		for _, t := range tors {
			if e.Contains(t.ContentPath) {
				hashes = append(hashes, t.Hash)
			}
		}
		if len(hashes) > 0 {
			if err := a.qb.Delete(r.Context(), true, hashes...); err != nil {
				warnings = append(warnings, "Couldn't remove the torrent from qBittorrent.")
			} else {
				removed = len(hashes)
			}
		}
	}
	// 2. Delete whatever is still on disk.
	if _, err := a.lib.Delete(r.PathValue("id")); err != nil && !errors.Is(err, media.ErrNotFound) {
		slog.Error("delete failed", "err", err)
		writeErr(w, http.StatusInternalServerError, "Couldn't delete the files. Check that the media folder is writable.")
		return
	}
	a.lib.Invalidate()
	if a.scans != "" { // its scan result, and anything it had in quarantine, go too
		a.scans.Forget(e.ID)
		if root, err := os.OpenRoot(a.cfg.MediaDir); err == nil {
			_ = root.RemoveAll(path.Join("quarantine", scan.Key(e.ID)))
			_ = root.Close()
		}
	}
	// 3. Tell Jellyfin.
	if a.jf.Configured() {
		_ = a.jf.PathDeleted(r.Context(), e.AbsPath)
		if err := a.jf.Refresh(r.Context()); err != nil {
			warnings = append(warnings, "Deleted, but Jellyfin couldn't be told. It will catch up on its next scan.")
		}
		a.itemsMu.Lock()
		a.itemsAt = time.Time{}
		a.itemsMu.Unlock()
	}
	a.dropStateCache()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "torrentsRemoved": removed, "warnings": warnings})
}

func (a *App) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if err := a.jf.Refresh(r.Context()); err != nil {
		writeErr(w, http.StatusBadGateway, "Couldn't reach Jellyfin. Check the API key in your settings.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
