package fakes

import (
	"encoding/json"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"sync"
)

// JItem is a fake library item. Streams are returned when asked for MediaStreams.
type JItem struct {
	ID, Name, Type, Path string
	Streams              []map[string]any
}

// Jellyfin fakes the few Jellyfin endpoints Slynk uses.
type Jellyfin struct {
	APIKey string

	mu        sync.Mutex
	Items     []JItem
	Refreshes int
	Deleted   []string
}

// NewJellyfin returns an empty fake.
func NewJellyfin(apiKey string) *Jellyfin { return &Jellyfin{APIKey: apiKey} }

// SetItems replaces the items.
func (j *Jellyfin) SetItems(items []JItem) { j.mu.Lock(); j.Items = items; j.mu.Unlock() }

// RefreshCount returns how many rescans were requested.
func (j *Jellyfin) RefreshCount() int { j.mu.Lock(); defer j.mu.Unlock(); return j.Refreshes }

func (j *Jellyfin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/health" {
		_, _ = w.Write([]byte("Healthy"))
		return
	}
	if !strings.Contains(r.Header.Get("Authorization"), `Token="`+j.APIKey+`"`) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case r.URL.Path == "/Library/Refresh":
		j.Refreshes++
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/Library/Media/Updated":
		var b struct {
			Updates []struct{ Path, UpdateType string }
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		for _, u := range b.Updates {
			j.Deleted = append(j.Deleted, u.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/Items":
		q := r.URL.Query()
		want := map[string]bool{}
		for _, id := range strings.Split(q.Get("Ids"), ",") {
			if id != "" {
				want[id] = true
			}
		}
		out := []map[string]any{}
		for _, it := range j.Items {
			if len(want) > 0 && !want[it.ID] {
				continue
			}
			m := map[string]any{"Id": it.ID, "Name": it.Name, "Type": it.Type, "Path": it.Path, "ImageTags": map[string]string{"Primary": "x"}}
			if strings.Contains(q.Get("Fields"), "MediaStreams") {
				m["MediaStreams"] = it.Streams
			}
			out = append(out, m)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": out})
	case strings.HasPrefix(r.URL.Path, "/Items/") && strings.HasSuffix(r.URL.Path, "/Images/Primary"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/Items/"), "/Images/Primary")
		w.Header().Set("Content-Type", "image/png")
		_ = png.Encode(w, poster(id))
	default:
		http.NotFound(w, r)
	}
}

// poster draws a calm gradient so demos have artwork without shipping any film posters.
func poster(seed string) image.Image {
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	s := h.Sum32()
	pal := [][2]color.RGBA{
		{{124, 92, 255, 255}, {46, 230, 197, 255}},
		{{255, 92, 122, 255}, {124, 92, 255, 255}},
		{{46, 230, 197, 255}, {20, 60, 120, 255}},
		{{255, 181, 71, 255}, {255, 92, 122, 255}},
		{{30, 36, 48, 255}, {124, 92, 255, 255}},
	}[s%5]
	const w, hgt = 200, 300
	img := image.NewRGBA(image.Rect(0, 0, w, hgt))
	for y := 0; y < hgt; y++ {
		for x := 0; x < w; x++ {
			t := (float64(x)/w + float64(y)/hgt) / 2
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(float64(pal[0].R)*(1-t) + float64(pal[1].R)*t),
				G: uint8(float64(pal[0].G)*(1-t) + float64(pal[1].G)*t),
				B: uint8(float64(pal[0].B)*(1-t) + float64(pal[1].B)*t), A: 255,
			})
		}
	}
	return img
}
