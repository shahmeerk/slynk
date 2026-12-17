// Package scan virus-scans finished downloads with ClamAV.
//
// The panel and the scanner run in separate containers and share one folder (the "scan dir"):
//
//	queue/<key>.json    a download waiting to be scanned (written by the panel)
//	working/<key>.json  the one being scanned now (moved there by the scanner)
//	results/<key>.json  the outcome (written by the scanner)
//	heartbeat           touched by the scanner every few seconds, so the panel knows it's running
//
// <key> is a hash of the library entry's id, so file names stay short and safe whatever the download is called.
package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Request asks for one library entry to be scanned.
type Request struct {
	ID   string    `json:"id"`   // library entry id
	Path string    `json:"path"` // folder or file inside the library, e.g. "Movies/Some.Film"
	Name string    `json:"name"` // what the user sees
	At   time.Time `json:"at"`
}

// Threat is one infected file.
type Threat struct {
	File      string `json:"file"` // relative to the download
	Signature string `json:"signature"`
}

// Result statuses.
const (
	Clean    = "clean"
	Infected = "infected"
	Failed   = "error"
)

// Result is the outcome of one scan.
type Result struct {
	ID         string    `json:"id"`
	Path       string    `json:"path"`
	Status     string    `json:"status"`
	Scanned    int       `json:"scanned"`           // files ClamAV checked
	Skipped    int       `json:"skipped"`           // genuine video files left out
	Threats    []Threat  `json:"threats,omitempty"` // moved to quarantine
	Quarantine string    `json:"quarantine,omitempty"`
	Error      string    `json:"error,omitempty"`
	At         time.Time `json:"at"`
}

// Dir is the shared scan folder.
type Dir string

// Key is the file name used for a library entry id.
func Key(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:16])
}

func (d Dir) file(sub, id string) string { return filepath.Join(string(d), sub, Key(id)+".json") }

// Init creates the folders.
func (d Dir) Init() error {
	for _, sub := range []string{"queue", "working", "results"} {
		if err := os.MkdirAll(filepath.Join(string(d), sub), 0o750); err != nil {
			return err
		}
	}
	return nil
}

// Enqueue asks for a scan unless one is waiting, running or done. It reports whether it queued one.
func (d Dir) Enqueue(r Request) (bool, error) {
	for _, sub := range []string{"queue", "working", "results"} {
		if _, err := os.Stat(d.file(sub, r.ID)); err == nil {
			return false, nil
		}
	}
	if r.At.IsZero() {
		r.At = time.Now().UTC()
	}
	return true, writeJSON(d.file("queue", r.ID), r)
}

// Forget drops everything known about an entry (after it is deleted).
func (d Dir) Forget(id string) {
	for _, sub := range []string{"queue", "working", "results"} {
		_ = os.Remove(d.file(sub, id))
	}
}

// States the panel shows.
const (
	StateQueued   = "queued"
	StateScanning = "scanning"
)

// State returns what is known about an entry: queued, scanning, or a finished Result (nil, "" if nothing).
func (d Dir) State(id string) (string, *Result) {
	var res Result
	if err := readJSON(d.file("results", id), &res); err == nil {
		return res.Status, &res
	}
	if _, err := os.Stat(d.file("working", id)); err == nil {
		return StateScanning, nil
	}
	if _, err := os.Stat(d.file("queue", id)); err == nil {
		return StateQueued, nil
	}
	return "", nil
}

// ScannerAlive reports whether the scanner has checked in recently.
func (d Dir) ScannerAlive() bool {
	st, err := os.Stat(filepath.Join(string(d), "heartbeat"))
	return err == nil && time.Since(st.ModTime()) < 2*time.Minute
}

// Beat marks the scanner as running.
func (d Dir) Beat() error {
	p := filepath.Join(string(d), "heartbeat")
	now := time.Now()
	if err := os.Chtimes(p, now, now); errors.Is(err, fs.ErrNotExist) {
		return os.WriteFile(p, nil, 0o600)
	} else {
		return err
	}
}

// Save stores a finished result (the scanner does this; the demo uses it to show examples).
func (d Dir) Save(r Result) error { return writeJSON(d.file("results", r.ID), r) }

// writeJSON writes atomically, so a reader never sees half a file.
func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}
