// Package media scans, previews and deletes files in the library folder.
// Every file operation goes through os.Root, so a path can never escape the media directory
// (including through symlinks).
package media

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"slynk/internal/config"
)

// Library is the folder Jellyfin reads and Slynk manages.
type Library struct {
	mediaDir string
	cats     []config.Category
	blocked  map[string]bool

	mu     sync.Mutex
	cache  []Entry
	cached time.Time
}

// File is one file inside an entry.
type File struct {
	Path     string `json:"path"` // relative to the entry
	Size     int64  `json:"size"`
	Playable bool   `json:"playable"`
	Flagged  bool   `json:"flagged"`
}

// Entry is one top-level item in a category folder: a single file or a torrent's folder.
type Entry struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Title    string    `json:"title"`
	Category string    `json:"category"`
	Size     int64     `json:"size"`
	Added    time.Time `json:"added"`
	IsDir    bool      `json:"isDir"`
	Videos   []File    `json:"videos"`
	Flagged  []string  `json:"flagged"`
	FileCnt  int       `json:"fileCount"`
	AbsPath  string    `json:"-"`
}

const cacheTTL = 15 * time.Second

// ErrNotFound is returned for unknown or unsafe ids.
var ErrNotFound = errors.New("not found")

var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true, ".webm": true, ".ts": true, ".wmv": true, ".mpg": true, ".mpeg": true}
var playableExt = map[string]bool{".mp4": true, ".m4v": true, ".webm": true, ".mov": true, ".mkv": true}

// New creates a library rooted at <mediaDir>/library.
func New(mediaDir string, cats []config.Category, blockedExt []string) *Library {
	b := map[string]bool{}
	for _, e := range blockedExt {
		b["."+strings.ToLower(e)] = true
	}
	return &Library{mediaDir: mediaDir, cats: cats, blocked: b}
}

// LibraryDir is the absolute library folder.
func (l *Library) LibraryDir() string { return filepath.Join(l.mediaDir, "library") }

// CategoryDir is the absolute folder for a category name, or "" if unknown.
func (l *Library) CategoryDir(name string) string {
	for _, c := range l.cats {
		if strings.EqualFold(c.Name, name) {
			return filepath.Join(l.LibraryDir(), c.Dir)
		}
	}
	return ""
}

// EnsureDirs creates the folder layout if it does not exist yet.
func (l *Library) EnsureDirs() error {
	dirs := []string{filepath.Join(l.mediaDir, "downloads", "incomplete"), filepath.Join(l.mediaDir, "downloads", "complete")}
	for _, c := range l.cats {
		dirs = append(dirs, filepath.Join(l.LibraryDir(), c.Dir))
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o775); err != nil {
			return err
		}
	}
	return nil
}

// Invalidate drops the scan cache.
func (l *Library) Invalidate() {
	l.mu.Lock()
	l.cached = time.Time{}
	l.mu.Unlock()
}

// List returns every entry, newest first. Results are cached briefly.
func (l *Library) List() ([]Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cache != nil && time.Since(l.cached) < cacheTTL {
		return append([]Entry(nil), l.cache...), nil
	}
	root, err := os.OpenRoot(l.mediaDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	out := []Entry{}
	for _, c := range l.cats {
		dir := path.Join("library", c.Dir)
		des, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			continue // category folder missing: treat as empty
		}
		for _, de := range des {
			name := de.Name()
			if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".!qB") || de.Type()&fs.ModeSymlink != 0 {
				continue
			}
			e := l.scan(root, c.Name, dir, de)
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Added.After(out[j].Added) })
	l.cache, l.cached = out, time.Now()
	return append([]Entry(nil), out...), nil
}

func (l *Library) scan(root *os.Root, cat, dir string, de fs.DirEntry) Entry {
	rel := path.Join(dir, de.Name())
	info, _ := de.Info()
	e := Entry{
		ID: encodeID(cat, de.Name()), Name: de.Name(), Title: Title(de.Name(), de.IsDir()), Category: cat,
		IsDir: de.IsDir(), Videos: []File{}, Flagged: []string{}, AbsPath: filepath.Join(l.mediaDir, filepath.FromSlash(rel)),
	}
	if info != nil {
		e.Added = info.ModTime()
	}
	add := func(p, relToEntry string, size int64) {
		e.Size += size
		e.FileCnt++
		ext := strings.ToLower(path.Ext(p))
		switch {
		case l.blocked[ext]:
			e.Flagged = append(e.Flagged, relToEntry)
		case videoExt[ext] && len(e.Videos) < 200:
			e.Videos = append(e.Videos, File{Path: relToEntry, Size: size, Playable: playableExt[ext]})
		}
	}
	if !de.IsDir() {
		if info != nil {
			add(de.Name(), de.Name(), info.Size())
		}
		return e
	}
	_ = fs.WalkDir(root.FS(), rel, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil //nolint:nilerr // unreadable entries and symlinks are skipped, not fatal
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil //nolint:nilerr // same: skip what we can't read
		}
		add(p, strings.TrimPrefix(p, rel+"/"), fi.Size())
		if fi.ModTime().After(e.Added) {
			e.Added = fi.ModTime()
		}
		return nil
	})
	sort.Slice(e.Videos, func(i, j int) bool { return e.Videos[i].Path < e.Videos[j].Path })
	return e
}

// Get finds one entry by id.
func (l *Library) Get(id string) (Entry, error) {
	cat, name, err := decodeID(id)
	if err != nil || l.CategoryDir(cat) == "" {
		return Entry{}, ErrNotFound
	}
	list, err := l.List()
	if err != nil {
		return Entry{}, err
	}
	for _, e := range list {
		if e.Category == cat && e.Name == name {
			return e, nil
		}
	}
	return Entry{}, ErrNotFound
}

// Delete removes an entry's files for good.
func (l *Library) Delete(id string) (Entry, error) {
	e, err := l.Get(id)
	if err != nil {
		return Entry{}, err
	}
	root, err := os.OpenRoot(l.mediaDir)
	if err != nil {
		return Entry{}, err
	}
	defer func() { _ = root.Close() }()
	if err := root.RemoveAll(path.Join("library", l.catDirName(e.Category), e.Name)); err != nil {
		return Entry{}, err
	}
	l.Invalidate()
	return e, nil
}

// OpenFile opens a file inside an entry for streaming. file is relative to the entry
// (empty for single-file entries).
func (l *Library) OpenFile(id, file string) (*os.File, os.FileInfo, error) {
	e, err := l.Get(id)
	if err != nil {
		return nil, nil, err
	}
	rel := path.Join("library", l.catDirName(e.Category), e.Name)
	if e.IsDir {
		clean := path.Clean("/" + file)[1:]
		if clean == "" || clean == "." {
			return nil, nil, ErrNotFound
		}
		rel = path.Join(rel, clean)
	}
	root, err := os.OpenRoot(l.mediaDir)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(rel)
	if err != nil {
		return nil, nil, ErrNotFound
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, ErrNotFound
	}
	return f, st, nil
}

func (l *Library) catDirName(cat string) string {
	for _, c := range l.cats {
		if c.Name == cat {
			return c.Dir
		}
	}
	return ""
}

// Contains reports whether p (an absolute path, e.g. a torrent's content path) lies at or inside the entry.
func (e Entry) Contains(p string) bool {
	p = filepath.Clean(p)
	return p == e.AbsPath || strings.HasPrefix(p, e.AbsPath+string(filepath.Separator))
}

// EntryID is the id of the library entry for name in category cat.
func EntryID(cat, name string) string { return encodeID(cat, name) }

func encodeID(cat, name string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cat + "/" + name))
}

func decodeID(id string) (cat, name string, err error) {
	b, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", "", ErrNotFound
	}
	cat, name, ok := strings.Cut(string(b), "/")
	if !ok || name == "" || strings.ContainsAny(name, "/\\\x00") || name == "." || name == ".." {
		return "", "", ErrNotFound
	}
	return cat, name, nil
}

// Title turns a release name like "Big.Buck.Bunny.2008.1080p.mp4" into something readable.
func Title(name string, isDir bool) string {
	if !isDir {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	if !strings.Contains(name, " ") {
		name = strings.NewReplacer(".", " ", "_", " ").Replace(name)
	}
	return strings.TrimSpace(name)
}
