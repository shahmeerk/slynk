package scan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Runner runs a program and returns its output and exit code (tests replace it).
type Runner func(ctx context.Context, name string, args ...string) (out []byte, code int, err error)

// Worker takes requests from the scan dir and checks them with ClamAV.
type Worker struct {
	Dir         Dir
	MediaDir    string // holds library/ (scanned) and quarantine/ (where threats go)
	DBDir       string // ClamAV signature folder
	Poll        time.Duration
	UpdateEvery time.Duration
	Run         Runner

	lastTry time.Time
}

func (w *Worker) defaults() {
	if w.Poll == 0 {
		w.Poll = 10 * time.Second
	}
	if w.UpdateEvery == 0 {
		w.UpdateEvery = 24 * time.Hour
	}
	if w.Run == nil {
		w.Run = execRun
	}
}

// Loop runs until ctx ends.
func (w *Worker) Loop(ctx context.Context) error {
	w.defaults()
	if err := w.Dir.Init(); err != nil {
		return err
	}
	// A scan cut short by a restart goes back in the queue.
	if names, _ := filepath.Glob(filepath.Join(string(w.Dir), "working", "*.json")); len(names) > 0 {
		for _, n := range names {
			_ = os.Rename(n, filepath.Join(string(w.Dir), "queue", filepath.Base(n)))
		}
	}
	slog.Info("virus scanner ready", "library", filepath.Join(w.MediaDir, "library"))
	go func() { // the heartbeat runs on its own, so a long signature download doesn't look like a dead scanner
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			_ = w.Dir.Beat()
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	for {
		w.Once(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(w.Poll):
		}
	}
}

// Once updates signatures when due and scans everything queued.
func (w *Worker) Once(ctx context.Context) {
	w.defaults()
	reqs := w.queued()
	if len(reqs) == 0 && w.hasDB() {
		if time.Since(w.dbAge()) > w.UpdateEvery {
			w.update(ctx)
		}
		return
	}
	if !w.hasDB() || time.Since(w.dbAge()) > w.UpdateEvery {
		w.update(ctx)
	}
	for _, r := range reqs {
		if ctx.Err() != nil {
			return
		}
		w.process(ctx, r)
	}
}

func (w *Worker) queued() []Request {
	names, _ := filepath.Glob(filepath.Join(string(w.Dir), "queue", "*.json"))
	var reqs []Request
	for _, n := range names {
		var r Request
		if err := readJSON(n, &r); err != nil {
			slog.Warn("dropping an unreadable scan request", "file", filepath.Base(n), "err", err)
			_ = os.Remove(n)
			continue
		}
		reqs = append(reqs, r)
	}
	sort.Slice(reqs, func(i, j int) bool { return reqs[i].At.Before(reqs[j].At) })
	return reqs
}

func (w *Worker) process(ctx context.Context, r Request) {
	queued, working := w.Dir.file("queue", r.ID), w.Dir.file("working", r.ID)
	if !w.hasDB() {
		return // stays queued until signatures arrive
	}
	if err := os.Rename(queued, working); err != nil {
		return
	}
	start := time.Now()
	res := w.scan(ctx, r)
	res.ID, res.Path, res.At = r.ID, r.Path, time.Now().UTC()
	if ctx.Err() != nil {
		_ = os.Rename(working, queued) // interrupted: try again next time
		return
	}
	if err := w.Dir.Save(res); err != nil {
		slog.Error("couldn't save a scan result", "err", err)
		return
	}
	_ = os.Remove(working)
	slog.Info("scanned a download", "name", r.Name, "status", res.Status, "files", res.Scanned, "videosSkipped", res.Skipped,
		"threats", len(res.Threats), "took", time.Since(start).Round(time.Second))
}

func (w *Worker) scan(ctx context.Context, r Request) Result {
	rel := path.Clean(filepath.ToSlash(r.Path))
	if rel == "." || path.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") {
		return Result{Status: Failed, Error: "That isn't a library path."}
	}
	lib, err := os.OpenRoot(filepath.Join(w.MediaDir, "library"))
	if err != nil {
		return Result{Status: Failed, Error: "The library folder can't be opened."}
	}
	defer func() { _ = lib.Close() }()

	var files []string
	skipped := 0
	walkErr := fs.WalkDir(lib.FS(), rel, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() { // folders are walked; links and devices are never followed
			return nil
		}
		if isVideo(lib, p) {
			skipped++
			return nil
		}
		files = append(files, p)
		return nil
	})
	if errors.Is(walkErr, fs.ErrNotExist) {
		return Result{Status: Failed, Error: "It was removed before it could be scanned."}
	}
	if walkErr != nil {
		return Result{Status: Failed, Error: "Some files couldn't be read."}
	}
	res := Result{Status: Clean, Scanned: len(files), Skipped: skipped}
	if len(files) == 0 {
		return res // only videos: nothing for ClamAV to do
	}

	list, err := os.CreateTemp("", "slynk-scan-*.txt")
	if err != nil {
		return Result{Status: Failed, Error: "No room for a temporary file."}
	}
	defer func() { _ = os.Remove(list.Name()) }()
	abs := map[string]string{} // absolute path -> library-relative
	for _, f := range files {
		a := filepath.Join(w.MediaDir, "library", filepath.FromSlash(f))
		abs[a] = f
		_, _ = fmt.Fprintln(list, a)
	}
	_ = list.Close()

	cctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	out, code, err := w.Run(cctx, "clamscan", "--no-summary", "--infected", "--stdout", "--database="+w.DBDir,
		"--max-filesize=2000M", "--max-scansize=4000M", "--file-list="+list.Name())
	found := parseFound(out)
	switch {
	case len(found) > 0:
		// infected, whatever else went wrong
	case err != nil && code < 0:
		return Result{Status: Failed, Error: "ClamAV couldn't be started."}
	case code == 0:
		return res
	default:
		return Result{Status: Failed, Error: "ClamAV couldn't finish the scan: " + lastLine(out)}
	}

	mroot, err := os.OpenRoot(w.MediaDir)
	if err != nil {
		return Result{Status: Infected, Error: "Infected files couldn't be moved to quarantine. Delete this download."}
	}
	defer func() { _ = mroot.Close() }()
	res.Status, res.Quarantine = Infected, path.Join("quarantine", Key(r.ID))
	for file, sig := range found {
		lr, ok := abs[file]
		if !ok {
			continue
		}
		t := Threat{File: strings.TrimPrefix(strings.TrimPrefix(lr, rel), "/"), Signature: sig}
		if t.File == "" {
			t.File = path.Base(lr)
		}
		dest := path.Join(res.Quarantine, lr)
		moveErr := mroot.MkdirAll(path.Dir(dest), 0o700)
		if moveErr == nil {
			moveErr = mroot.Rename(path.Join("library", lr), dest)
		}
		if moveErr != nil {
			res.Error = "Some infected files couldn't be moved to quarantine. Delete this download."
		}
		res.Threats = append(res.Threats, t)
	}
	sort.Slice(res.Threats, func(i, j int) bool { return res.Threats[i].File < res.Threats[j].File })
	return res
}

// parseFound reads clamscan lines like "/media/library/x/y.zip: Eicar-Signature FOUND".
func parseFound(out []byte) map[string]string {
	found := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasSuffix(line, " FOUND") {
			continue
		}
		i := strings.LastIndex(line, ": ")
		if i <= 0 {
			continue
		}
		found[line[:i]] = strings.TrimSuffix(line[i+2:], " FOUND")
	}
	return found
}

func lastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	l := strings.TrimSpace(lines[len(lines)-1])
	if len(l) > 200 {
		l = l[:200]
	}
	if l == "" {
		return "no details"
	}
	return l
}

// Signatures

var dbFiles = []string{"main.cvd", "main.cld", "daily.cvd", "daily.cld"}

func (w *Worker) hasDB() bool {
	main, daily := false, false
	for _, f := range dbFiles {
		if _, err := os.Stat(filepath.Join(w.DBDir, f)); err == nil {
			main = main || strings.HasPrefix(f, "main")
			daily = daily || strings.HasPrefix(f, "daily")
		}
	}
	return main && daily
}

func (w *Worker) dbAge() time.Time {
	var newest time.Time
	for _, f := range dbFiles {
		if st, err := os.Stat(filepath.Join(w.DBDir, f)); err == nil && st.ModTime().After(newest) {
			newest = st.ModTime()
		}
	}
	return newest
}

// update downloads fresh signatures. Failed attempts are retried every 30 minutes at most (the
// signature servers block clients that ask too often).
func (w *Worker) update(ctx context.Context) {
	if time.Since(w.lastTry) < 30*time.Minute {
		return
	}
	w.lastTry = time.Now()
	conf := filepath.Join(os.TempDir(), "freshclam.conf")
	body := "DatabaseDirectory " + w.DBDir + "\nDatabaseMirror database.clamav.net\nForeground yes\nBytecode yes\n"
	if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
		slog.Error("couldn't write the signature updater's settings", "err", err)
		return
	}
	slog.Info("updating virus signatures")
	cctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	out, code, err := w.Run(cctx, "freshclam", "--stdout", "--config-file="+conf)
	if err != nil || code != 0 {
		slog.Warn("virus signatures couldn't be updated", "code", code, "detail", lastLine(out))
		return
	}
	// freshclam leaves files untouched when nothing changed; mark the check so it isn't repeated all day.
	now := time.Now()
	for _, f := range dbFiles {
		_ = os.Chtimes(filepath.Join(w.DBDir, f), now, now)
	}
	slog.Info("virus signatures are up to date")
}

func execRun(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	var buf bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // name is always "clamscan" or "freshclam", from this package

	cmd.Stdout, cmd.Stderr = &limited{w: &buf, n: 1 << 20}, &limited{w: &buf, n: 1 << 20}
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return buf.Bytes(), ee.ExitCode(), nil
	}
	if err != nil {
		return buf.Bytes(), -1, err
	}
	return buf.Bytes(), 0, nil
}

// limited keeps at most n bytes and drops the rest without failing the writer.
type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

// Video files are skipped: players read them as data and never run them, and scanning films is slow.
// The name alone is not trusted: the file must also start like a real video.
func isVideo(root *os.Root, rel string) bool {
	ext := strings.ToLower(path.Ext(rel))
	check, ok := videoMagic[ext]
	if !ok {
		return false
	}
	f, err := root.Open(rel)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	return check(head[:n])
}

func ebml(b []byte) bool { return bytes.HasPrefix(b, []byte{0x1A, 0x45, 0xDF, 0xA3}) }

func isoBMFF(b []byte) bool {
	if len(b) < 8 {
		return false
	}
	switch string(b[4:8]) {
	case "ftyp", "moov", "mdat", "free", "wide", "skip":
		return true
	}
	return false
}

func mpegTS(b []byte) bool { return (len(b) > 0 && b[0] == 0x47) || (len(b) > 4 && b[4] == 0x47) }

func mpegPS(b []byte) bool {
	return bytes.HasPrefix(b, []byte{0, 0, 1, 0xBA}) || bytes.HasPrefix(b, []byte{0, 0, 1, 0xB3})
}

var videoMagic = map[string]func([]byte) bool{
	".mkv": ebml, ".webm": ebml, ".mk3d": ebml,
	".mp4": isoBMFF, ".m4v": isoBMFF, ".mov": isoBMFF,
	".avi": func(b []byte) bool { return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "AVI " },
	".ts":  mpegTS, ".m2ts": mpegTS, ".mts": mpegTS,
	".mpg": mpegPS, ".mpeg": mpegPS, ".vob": mpegPS,
	".wmv": func(b []byte) bool { return bytes.HasPrefix(b, []byte{0x30, 0x26, 0xB2, 0x75}) },
	".ogv": func(b []byte) bool { return bytes.HasPrefix(b, []byte("OggS")) },
	".flv": func(b []byte) bool { return bytes.HasPrefix(b, []byte("FLV")) },
}
