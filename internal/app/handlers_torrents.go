package app

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"slynk/internal/vpn"
)

var hashRe = regexp.MustCompile(`^[0-9a-fA-F]{40}$|^[0-9a-fA-F]{64}$`)

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.State(r.Context()))
}

const (
	maxTorrentFile = 4 << 20
	maxFiles       = 5
	gib            = float64(1 << 30)
)

// preflight checks the rules for starting anything new: the VPN must be up and there must be space.
func (a *App) preflight(r *http.Request) (int, string) {
	if v := a.vpn.View(r.Context()); v.State != vpn.StateConnected {
		return http.StatusConflict, "Turn the VPN on first. Slynk never downloads outside it."
	}
	if d := a.diskView(); d.Total > 0 && int64(d.Free) < a.cfg.DiskMinBytes {
		return http.StatusInsufficientStorage, fmt.Sprintf("Only %.0f GB is free and Slynk needs at least %.0f GB. Delete something from the library first.", float64(d.Free)/gib, float64(a.cfg.DiskMinBytes)/gib)
	}
	return 0, ""
}

func (a *App) handleAdd(w http.ResponseWriter, r *http.Request) {
	var (
		category string
		links    []string
		files    = map[string][]byte{}
	)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxFiles*maxTorrentFile+(1<<20))
		if err := r.ParseMultipartForm(maxFiles * maxTorrentFile); err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "That file is too big to be a .torrent file.")
			return
		}
		category = r.FormValue("category")
		if raw := strings.TrimSpace(r.FormValue("url")); raw != "" {
			var err error
			if links, err = ParseLinks(raw); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		fhs := r.MultipartForm.File["file"]
		if len(fhs) > maxFiles {
			writeErr(w, http.StatusBadRequest, "Please add up to 5 files at a time.")
			return
		}
		for _, fh := range fhs {
			f, err := fh.Open()
			if err != nil {
				writeErr(w, http.StatusBadRequest, "Couldn't read that file.")
				return
			}
			data, err := io.ReadAll(io.LimitReader(f, maxTorrentFile+1))
			_ = f.Close()
			if err != nil || len(data) > maxTorrentFile || !LooksLikeTorrent(data) {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("%q doesn't look like a .torrent file.", fh.Filename))
				return
			}
			files[fh.Filename] = data
		}
	} else {
		var body struct{ URL, Category string }
		if !decode(w, r, &body) {
			return
		}
		category = body.Category
		var err error
		if links, err = ParseLinks(body.URL); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if len(links) == 0 && len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "Paste a link or choose a .torrent file.")
		return
	}
	cat := a.category(category)
	if cat == "" {
		writeErr(w, http.StatusBadRequest, "Choose Movies, TV or Other.")
		return
	}
	if code, msg := a.preflight(r); code != 0 {
		writeErr(w, code, msg)
		return
	}
	if len(links) > 0 {
		if err := a.qb.AddURLs(r.Context(), links, cat); err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	for name, data := range files {
		if err := a.qb.AddFile(r.Context(), name, data, cat); err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	a.dropStateCache()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "added": len(links) + len(files)})
}

// category returns the canonical category name, or "" if unknown. An empty request means "Other".
func (a *App) category(name string) string {
	if strings.TrimSpace(name) == "" {
		name = "Other"
	}
	for _, c := range a.cfg.Categories {
		if strings.EqualFold(c.Name, name) {
			return c.Name
		}
	}
	return ""
}

func (a *App) hashParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	h := strings.ToLower(r.PathValue("hash"))
	if !hashRe.MatchString(h) {
		writeErr(w, http.StatusBadRequest, "That isn't a valid torrent id.")
		return "", false
	}
	return h, true
}

func (a *App) handlePause(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hashParam(w, r)
	if !ok {
		return
	}
	if err := a.qb.Pause(r.Context(), h); err != nil {
		writeErr(w, http.StatusBadGateway, friendlyQBT(err))
		return
	}
	a.dropStateCache()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handleResume(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hashParam(w, r)
	if !ok {
		return
	}
	if code, msg := a.preflight(r); code != 0 {
		writeErr(w, code, msg)
		return
	}
	if err := a.qb.Resume(r.Context(), h); err != nil {
		writeErr(w, http.StatusBadGateway, friendlyQBT(err))
		return
	}
	a.dropStateCache()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handleRemove(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hashParam(w, r)
	if !ok {
		return
	}
	withFiles := r.URL.Query().Get("files") == "1"
	if err := a.qb.Delete(r.Context(), withFiles, h); err != nil {
		writeErr(w, http.StatusBadGateway, friendlyQBT(err))
		return
	}
	a.lib.Invalidate()
	a.dropStateCache()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handleVPN(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On *bool `json:"on"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.On == nil {
		writeErr(w, http.StatusBadRequest, "Say whether the VPN should be on or off.")
		return
	}
	if err := a.vpn.Set(*body.On); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	a.dropStateCache()
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (a *App) dropStateCache() {
	a.sc.mu.Lock()
	a.sc.at = time.Time{}
	a.sc.mu.Unlock()
}
