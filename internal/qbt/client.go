// Package qbt is a small client for the qBittorrent Web API (v2).
package qbt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client talks to one qBittorrent instance and logs in on demand.
type Client struct {
	base, user, pass string
	hc               *http.Client

	mu     sync.Mutex
	newAPI *bool // true when the instance uses stop/start instead of pause/resume
}

// New returns a client for baseURL (no trailing slash).
func New(baseURL, user, pass string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{base: baseURL, user: user, pass: pass, hc: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

// ErrUnreachable wraps connection problems so callers can show a friendly message.
var ErrUnreachable = errors.New("qBittorrent is not reachable")

func (c *Client) login(ctx context.Context) error {
	form := url.Values{"username": {c.user}, "password": {c.pass}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	switch {
	case resp.StatusCode == http.StatusForbidden:
		return errors.New("qBittorrent refused the login (too many failed attempts?)")
	case resp.StatusCode == http.StatusNoContent: // qBittorrent 5.x: success has no body
	case resp.StatusCode == http.StatusOK && strings.TrimSpace(string(body)) == "Ok.": // qBittorrent 4.x
	default: // 401 on 5.x, or 200 "Fails." on 4.x
		return errors.New("qBittorrent rejected the username or password")
	}
	return nil
}

// do performs a request, logging in first or again when needed.
func (c *Client) do(ctx context.Context, method, path string, body []byte, ctype string) ([]byte, int, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
		if err != nil {
			return nil, 0, err
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		resp, err := c.hc.Do(req)
		if err != nil {
			return nil, 0, fmt.Errorf("%w: %v", ErrUnreachable, err)
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden && attempt == 0 {
			if err := c.login(ctx); err != nil {
				return nil, 0, err
			}
			continue
		}
		return data, resp.StatusCode, nil
	}
}

func (c *Client) form(ctx context.Context, path string, v url.Values) ([]byte, error) {
	data, code, err := c.do(ctx, http.MethodPost, path, []byte(v.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return data, fmt.Errorf("qBittorrent answered %d for %s", code, path)
	}
	return data, nil
}

// Torrent is the subset of qBittorrent's torrent info that Slynk uses.
type Torrent struct {
	Hash        string  `json:"hash"`
	Name        string  `json:"name"`
	Category    string  `json:"category"`
	State       string  `json:"state"`
	Progress    float64 `json:"progress"`
	Size        int64   `json:"size"`
	TotalSize   int64   `json:"total_size"`
	Downloaded  int64   `json:"downloaded"`
	Uploaded    int64   `json:"uploaded"`
	DLSpeed     int64   `json:"dlspeed"`
	UPSpeed     int64   `json:"upspeed"`
	ETA         int64   `json:"eta"`
	NumSeeds    int     `json:"num_seeds"`
	NumLeechs   int     `json:"num_leechs"`
	NumComplete int     `json:"num_complete"`
	NumIncompl  int     `json:"num_incomplete"`
	Ratio       float64 `json:"ratio"`
	AddedOn     int64   `json:"added_on"`
	CompletedOn int64   `json:"completion_on"`
	SavePath    string  `json:"save_path"`
	ContentPath string  `json:"content_path"`
}

// Torrents lists every torrent.
func (c *Client) Torrents(ctx context.Context) ([]Torrent, error) {
	data, code, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/info", nil, "")
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent answered %d listing torrents", code)
	}
	var out []Torrent
	return out, json.Unmarshal(data, &out)
}

// Transfer is qBittorrent's global transfer state.
type Transfer struct {
	DLSpeed          int64  `json:"dl_info_speed"`
	UPSpeed          int64  `json:"up_info_speed"`
	ConnectionStatus string `json:"connection_status"`
}

// TransferInfo returns global speeds and connection status.
func (c *Client) TransferInfo(ctx context.Context) (Transfer, error) {
	var t Transfer
	data, code, err := c.do(ctx, http.MethodGet, "/api/v2/transfer/info", nil, "")
	if err != nil {
		return t, err
	}
	if code != http.StatusOK {
		return t, fmt.Errorf("qBittorrent answered %d", code)
	}
	return t, json.Unmarshal(data, &t)
}

// Version returns the application version, e.g. "v5.1.0".
func (c *Client) Version(ctx context.Context) (string, error) {
	data, code, err := c.do(ctx, http.MethodGet, "/api/v2/app/version", nil, "")
	if err != nil {
		return "", err
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("qBittorrent answered %d", code)
	}
	return strings.TrimSpace(string(data)), nil
}

// AddURLs adds magnet links or .torrent URLs.
func (c *Client) AddURLs(ctx context.Context, urls []string, category string) error {
	return c.add(ctx, func(w *multipart.Writer) error {
		return w.WriteField("urls", strings.Join(urls, "\n"))
	}, category)
}

// AddFile adds the contents of a .torrent file.
func (c *Client) AddFile(ctx context.Context, name string, data []byte, category string) error {
	return c.add(ctx, func(w *multipart.Writer) error {
		part, err := w.CreateFormFile("torrents", name)
		if err != nil {
			return err
		}
		_, err = part.Write(data)
		return err
	}, category)
}

func (c *Client) add(ctx context.Context, fill func(*multipart.Writer) error, category string) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := fill(w); err != nil {
		return err
	}
	for k, v := range map[string]string{"category": category, "autoTMM": "true", "sequentialDownload": "false"} {
		if v != "" {
			if err := w.WriteField(k, v); err != nil {
				return err
			}
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	data, code, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/add", buf.Bytes(), w.FormDataContentType())
	if err != nil {
		return err
	}
	if code != http.StatusOK || strings.Contains(string(data), "Fails") {
		return errors.New("qBittorrent could not add it (already added, or not a valid torrent)")
	}
	return nil
}

func hashes(h []string) url.Values { return url.Values{"hashes": {strings.Join(h, "|")}} }

// Pause stops the given torrents ("all" is accepted).
func (c *Client) Pause(ctx context.Context, h ...string) error {
	return c.flip(ctx, "stop", "pause", h)
}

// Resume starts the given torrents ("all" is accepted).
func (c *Client) Resume(ctx context.Context, h ...string) error {
	return c.flip(ctx, "start", "resume", h)
}

// flip calls the v5 endpoint (stop/start) and falls back to the v4 one (pause/resume).
func (c *Client) flip(ctx context.Context, newName, oldName string, h []string) error {
	if len(h) == 0 {
		return nil
	}
	c.mu.Lock()
	known := c.newAPI
	c.mu.Unlock()
	try := func(name string) (int, error) {
		_, code, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/"+name, []byte(hashes(h).Encode()), "application/x-www-form-urlencoded")
		return code, err
	}
	order := []string{newName, oldName}
	if known != nil && !*known {
		order = []string{oldName, newName}
	}
	for i, name := range order {
		code, err := try(name)
		if err != nil {
			return err
		}
		if code == http.StatusOK {
			isNew := name == newName
			c.mu.Lock()
			c.newAPI = &isNew
			c.mu.Unlock()
			return nil
		}
		if code != http.StatusNotFound || i == 1 {
			return fmt.Errorf("qBittorrent answered %d for %s", code, name)
		}
	}
	return nil
}

// Delete removes torrents, optionally deleting their files.
func (c *Client) Delete(ctx context.Context, deleteFiles bool, h ...string) error {
	if len(h) == 0 {
		return nil
	}
	v := hashes(h)
	v.Set("deleteFiles", strconv.FormatBool(deleteFiles))
	_, err := c.form(ctx, "/api/v2/torrents/delete", v)
	return err
}

// SetPreferences applies a partial preferences object.
func (c *Client) SetPreferences(ctx context.Context, prefs map[string]any) error {
	b, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	_, err = c.form(ctx, "/api/v2/app/setPreferences", url.Values{"json": {string(b)}})
	return err
}

// Preferences returns the current preferences.
func (c *Client) Preferences(ctx context.Context) (map[string]any, error) {
	data, code, err := c.do(ctx, http.MethodGet, "/api/v2/app/preferences", nil, "")
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent answered %d", code)
	}
	var m map[string]any
	return m, json.Unmarshal(data, &m)
}

// EnsureCategory creates a category with a save path, or updates its path.
func (c *Client) EnsureCategory(ctx context.Context, name, savePath string) error {
	v := url.Values{"category": {name}, "savePath": {savePath}}
	data, code, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/createCategory", []byte(v.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return err
	}
	if code == http.StatusConflict { // already exists
		_, err = c.form(ctx, "/api/v2/torrents/editCategory", v)
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("qBittorrent answered %d creating category: %s", code, strings.TrimSpace(string(data)))
	}
	return nil
}

// Status is Slynk's simplified view of a qBittorrent state.
type Status string

// Simplified statuses shown in the UI.
const (
	StatusDownloading Status = "downloading"
	StatusMetadata    Status = "metadata"
	StatusStalled     Status = "stalled"
	StatusQueued      Status = "queued"
	StatusPaused      Status = "paused"
	StatusDone        Status = "done"
	StatusSeeding     Status = "seeding"
	StatusChecking    Status = "checking"
	StatusError       Status = "error"
)

// Simplify maps a raw qBittorrent state to a Status.
func Simplify(state string, progress float64) Status {
	complete := progress >= 1
	switch state {
	case "downloading", "forcedDL":
		return StatusDownloading
	case "metaDL", "forcedMetaDL":
		return StatusMetadata
	case "stalledDL":
		return StatusStalled
	case "queuedDL", "queuedUP":
		return StatusQueued
	case "pausedDL", "stoppedDL":
		return StatusPaused
	case "pausedUP", "stoppedUP":
		if complete {
			return StatusDone
		}
		return StatusPaused
	case "uploading", "stalledUP", "forcedUP":
		return StatusSeeding
	case "checkingDL", "checkingUP", "checkingResumeData", "allocating", "moving":
		return StatusChecking
	case "error", "missingFiles":
		return StatusError
	}
	if complete {
		return StatusDone
	}
	return StatusStalled
}
