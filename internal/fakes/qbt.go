package fakes

import (
	"crypto/sha1" //nolint:gosec // torrent hashes are SHA-1 by definition
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"

	"slynk/internal/qbt"
)

// QBT fakes the qBittorrent Web API.
type QBT struct {
	User, Pass string
	NewAPI     bool // answer stop/start and 204/401 logins (v5) instead of pause/resume and "Ok."/"Fails." (v4)
	OnDelete   func(contentPath string)

	mu       sync.Mutex
	torrents map[string]*qbt.Torrent
	order    []string
	Prefs    map[string]any
	Cats     map[string]string
	Calls    []string
	logins   int
}

// NewQBT returns an empty fake.
func NewQBT(user, pass string) *QBT {
	return &QBT{User: user, Pass: pass, NewAPI: true, torrents: map[string]*qbt.Torrent{}, Prefs: map[string]any{}, Cats: map[string]string{}}
}

// Seed adds or replaces a torrent.
func (q *QBT) Seed(t qbt.Torrent) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.torrents[t.Hash]; !ok {
		q.order = append(q.order, t.Hash)
	}
	c := t
	q.torrents[t.Hash] = &c
}

// Get returns a copy of a torrent.
func (q *QBT) Get(hash string) (qbt.Torrent, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	t, ok := q.torrents[hash]
	if !ok {
		return qbt.Torrent{}, false
	}
	return *t, true
}

// Count returns how many torrents exist.
func (q *QBT) Count() int { q.mu.Lock(); defer q.mu.Unlock(); return len(q.torrents) }

// Called reports whether an API path was called.
func (q *QBT) Called(path string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, c := range q.Calls {
		if c == path {
			return true
		}
	}
	return false
}

// Tick advances downloads by one second.
func (q *QBT) Tick() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, t := range q.torrents {
		if t.State != "downloading" || t.Size == 0 {
			continue
		}
		t.Downloaded += t.DLSpeed
		t.Uploaded += t.UPSpeed
		if t.Downloaded >= t.Size {
			t.Downloaded, t.Progress, t.State, t.DLSpeed, t.ETA, t.UPSpeed = t.Size, 1, "stalledUP", 0, 0, 0
			continue
		}
		t.Progress = float64(t.Downloaded) / float64(t.Size)
		if t.DLSpeed > 0 {
			t.ETA = (t.Size - t.Downloaded) / t.DLSpeed
		}
	}
}

func (q *QBT) stopped(t *qbt.Torrent) string {
	suffix := "DL"
	if t.Progress >= 1 {
		suffix = "UP"
	}
	if q.NewAPI {
		return "stopped" + suffix
	}
	return "paused" + suffix
}

func (q *QBT) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.Calls = append(q.Calls, r.URL.Path)
	if r.URL.Path == "/api/v2/auth/login" {
		_ = r.ParseForm()
		if r.Form.Get("username") != q.User || r.Form.Get("password") != q.Pass {
			if q.NewAPI {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
			} else {
				_, _ = w.Write([]byte("Fails."))
			}
			return
		}
		q.logins++
		if q.NewAPI { // real qBittorrent 5.x: 204, no cookie unless logged in
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "ok", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "ok", Path: "/"})
		_, _ = w.Write([]byte("Ok."))
		return
	}
	if c, err := r.Cookie("SID"); err != nil || c.Value != "ok" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/api/v2/app/version":
		_, _ = w.Write([]byte("v5.1.2"))
	case "/api/v2/torrents/info":
		out := []qbt.Torrent{}
		for _, h := range q.order {
			if t, ok := q.torrents[h]; ok {
				out = append(out, *t)
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	case "/api/v2/transfer/info":
		var dl, up int64
		for _, t := range q.torrents {
			dl += t.DLSpeed
			up += t.UPSpeed
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"dl_info_speed": dl, "up_info_speed": up, "connection_status": "connected"})
	case "/api/v2/app/preferences":
		_ = json.NewEncoder(w).Encode(q.Prefs)
	case "/api/v2/app/setPreferences":
		_ = r.ParseForm()
		var m map[string]any
		if json.Unmarshal([]byte(r.Form.Get("json")), &m) == nil {
			for k, v := range m {
				q.Prefs[k] = v
			}
		}
	case "/api/v2/torrents/createCategory", "/api/v2/torrents/editCategory":
		_ = r.ParseForm()
		name := r.Form.Get("category")
		if _, exists := q.Cats[name]; exists && strings.HasSuffix(r.URL.Path, "createCategory") {
			http.Error(w, "exists", http.StatusConflict)
			return
		}
		q.Cats[name] = r.Form.Get("savePath")
	case "/api/v2/torrents/add":
		q.add(w, r)
	case "/api/v2/torrents/stop", "/api/v2/torrents/pause":
		if (r.URL.Path == "/api/v2/torrents/stop") != q.NewAPI {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		for _, t := range q.pick(r.Form.Get("hashes")) {
			t.State, t.DLSpeed, t.UPSpeed = q.stopped(t), 0, 0
		}
	case "/api/v2/torrents/start", "/api/v2/torrents/resume":
		if (r.URL.Path == "/api/v2/torrents/start") != q.NewAPI {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		for _, t := range q.pick(r.Form.Get("hashes")) {
			if t.Progress >= 1 {
				t.State = "stalledUP"
			} else {
				t.State = "downloading"
			}
		}
	case "/api/v2/torrents/delete":
		_ = r.ParseForm()
		for _, t := range q.pick(r.Form.Get("hashes")) {
			if r.Form.Get("deleteFiles") == "true" {
				if q.OnDelete != nil {
					q.OnDelete(t.ContentPath)
				} else if t.ContentPath != "" {
					_ = os.RemoveAll(t.ContentPath)
				}
			}
			delete(q.torrents, t.Hash)
		}
		kept := q.order[:0]
		for _, h := range q.order {
			if _, ok := q.torrents[h]; ok {
				kept = append(kept, h)
			}
		}
		q.order = kept
	default:
		http.NotFound(w, r)
	}
}

func (q *QBT) pick(hashes string) []*qbt.Torrent {
	var out []*qbt.Torrent
	if hashes == "all" {
		for _, t := range q.torrents {
			out = append(out, t)
		}
		return out
	}
	for _, h := range strings.Split(hashes, "|") {
		if t, ok := q.torrents[h]; ok {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hash < out[j].Hash })
	return out
}

func (q *QBT) add(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	cat := r.FormValue("category")
	mk := func(seed, name string) {
		sum := sha1.Sum([]byte(seed)) //nolint:gosec
		h := hex.EncodeToString(sum[:])
		if _, dup := q.torrents[h]; dup {
			return
		}
		q.order = append(q.order, h)
		q.torrents[h] = &qbt.Torrent{Hash: h, Name: name, Category: cat, State: "metaDL", Size: 0, AddedOn: 1}
	}
	if urls := r.FormValue("urls"); urls != "" {
		for _, u := range strings.Split(urls, "\n") {
			name := u
			if pu, err := url.Parse(u); err == nil && pu.Query().Get("dn") != "" {
				name = pu.Query().Get("dn")
			}
			mk(u, name)
		}
	}
	if r.MultipartForm != nil {
		for _, fhs := range r.MultipartForm.File {
			for _, fh := range fhs {
				mk(fh.Filename, strings.TrimSuffix(fh.Filename, ".torrent"))
			}
		}
	}
	if len(q.torrents) == 0 {
		_, _ = w.Write([]byte("Fails."))
		return
	}
	_, _ = w.Write([]byte("Ok."))
}
