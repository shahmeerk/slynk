// Package jellyfin is a small Jellyfin API client: health, library refresh, posters and stream info.
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"slynk/internal/quality"
)

// Client talks to Jellyfin with an API key.
type Client struct {
	base, key string
	hc        *http.Client
}

// New returns a client for baseURL.
func New(baseURL, apiKey string) *Client {
	return &Client{base: baseURL, key: apiKey, hc: &http.Client{Timeout: 15 * time.Second}}
}

// Configured reports whether an API key is set.
func (c *Client) Configured() bool { return c.key != "" }

func (c *Client) req(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return nil, err
	}
	if c.key != "" {
		req.Header.Set("Authorization", fmt.Sprintf("MediaBrowser Token=%q", c.key))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.hc.Do(req)
}

// Health reports whether Jellyfin answers its health check.
func (c *Client) Health(ctx context.Context) error {
	resp, err := c.req(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jellyfin answered %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) post(ctx context.Context, path string, body any) error {
	if !c.Configured() {
		return errors.New("no Jellyfin API key set")
	}
	resp, err := c.req(ctx, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("jellyfin answered %d for %s", resp.StatusCode, path)
	}
	return nil
}

// Refresh asks Jellyfin to rescan its libraries.
func (c *Client) Refresh(ctx context.Context) error { return c.post(ctx, "/Library/Refresh", nil) }

// PathDeleted tells Jellyfin that a path is gone so it can drop the entry quickly.
func (c *Client) PathDeleted(ctx context.Context, path string) error {
	return c.post(ctx, "/Library/Media/Updated", map[string]any{
		"Updates": []map[string]string{{"Path": path, "UpdateType": "Deleted"}},
	})
}

// Item is a library entry that can have a poster.
type Item struct {
	ID        string `json:"Id"`
	Name      string `json:"Name"`
	Type      string `json:"Type"`
	Path      string `json:"Path"`
	HasPoster bool   `json:"-"`
	Tags      struct {
		Primary string `json:"Primary"`
	} `json:"ImageTags"`
}

// Items returns movies, series and loose videos with their paths.
func (c *Client) Items(ctx context.Context) ([]Item, error) {
	if !c.Configured() {
		return nil, errors.New("no Jellyfin API key set")
	}
	q := url.Values{
		"Recursive": {"true"}, "IncludeItemTypes": {"Movie,Series,Video"}, "Fields": {"Path"},
		"EnableImages": {"true"}, "ImageTypeLimit": {"1"}, "EnableTotalRecordCount": {"false"}, "EnableUserData": {"false"},
	}
	resp, err := c.req(ctx, http.MethodGet, "/Items?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jellyfin answered %d listing items", resp.StatusCode)
	}
	var out struct{ Items []Item }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&out); err != nil {
		return nil, err
	}
	for i := range out.Items {
		out.Items[i].HasPoster = out.Items[i].Tags.Primary != ""
	}
	return out.Items, nil
}

// Streams returns the audio, video and subtitle streams Jellyfin found for each of ids (movies and videos).
// Ask for a few dozen at a time: the answer for a big library is large.
func (c *Client) Streams(ctx context.Context, ids []string) (map[string][]quality.Stream, error) {
	if !c.Configured() {
		return nil, errors.New("no Jellyfin API key set")
	}
	q := url.Values{
		"Ids": {strings.Join(ids, ",")}, "Fields": {"MediaStreams"},
		"EnableImages": {"false"}, "EnableTotalRecordCount": {"false"}, "EnableUserData": {"false"},
	}
	resp, err := c.req(ctx, http.MethodGet, "/Items?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jellyfin answered %d listing streams", resp.StatusCode)
	}
	var out struct {
		Items []struct {
			ID           string           `json:"Id"`
			MediaStreams []quality.Stream `json:"MediaStreams"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&out); err != nil {
		return nil, err
	}
	m := make(map[string][]quality.Stream, len(out.Items))
	for _, it := range out.Items {
		m[it.ID] = it.MediaStreams
	}
	return m, nil
}

// Poster streams an item's primary image into w. The caller must validate id.
func (c *Client) Poster(ctx context.Context, id string, maxWidth int) (body io.ReadCloser, contentType string, err error) {
	path := "/Items/" + url.PathEscape(id) + "/Images/Primary?maxWidth=" + strconv.Itoa(maxWidth) + "&quality=80"
	resp, err := c.req(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, "", fmt.Errorf("jellyfin answered %d", resp.StatusCode)
	}
	return resp.Body, resp.Header.Get("Content-Type"), nil
}

// MatchPath finds the best item for a library path: an exact match, or one inside that folder.
func MatchPath(items []Item, path string) *Item {
	var best *Item
	for i := range items {
		it := &items[i]
		if it.Path == path {
			return it
		}
		if strings.HasPrefix(it.Path, path+"/") && (best == nil || (it.Type == "Series" && best.Type != "Series")) {
			best = it
		}
	}
	return best
}
