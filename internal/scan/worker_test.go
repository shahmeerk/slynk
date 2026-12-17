package scan

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClam pretends to be ClamAV: freshclam writes signature files, clamscan flags files containing "EVIL".
type fakeClam struct {
	dbDir  string
	scans  int
	listed []string
}

func (f *fakeClam) run(_ context.Context, name string, args ...string) ([]byte, int, error) {
	switch name {
	case "freshclam":
		for _, n := range []string{"main.cvd", "daily.cvd"} {
			_ = os.WriteFile(filepath.Join(f.dbDir, n), []byte("sig"), 0o644)
		}
		return []byte("Database updated"), 0, nil
	case "clamscan":
		f.scans++
		var list string
		for _, a := range args {
			if strings.HasPrefix(a, "--file-list=") {
				list = strings.TrimPrefix(a, "--file-list=")
			}
		}
		b, _ := os.ReadFile(list)
		var out bytes.Buffer
		code := 0
		for _, p := range strings.Fields(string(b)) {
			f.listed = append(f.listed, filepath.Base(p))
			if data, _ := os.ReadFile(p); bytes.Contains(data, []byte("EVIL")) {
				out.WriteString(p + ": Test.Evil-Signature FOUND\n")
				code = 1
			}
		}
		return out.Bytes(), code, nil
	}
	return nil, -1, os.ErrNotExist
}

func setup(t *testing.T) (*Worker, *fakeClam, string) {
	t.Helper()
	root := t.TempDir()
	media, db := filepath.Join(root, "media"), filepath.Join(root, "db")
	for _, d := range []string{filepath.Join(media, "library", "Movies"), db} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fc := &fakeClam{dbDir: db}
	w := &Worker{Dir: Dir(filepath.Join(root, "scan")), MediaDir: media, DBDir: db, Run: fc.run}
	if err := w.Dir.Init(); err != nil {
		t.Fatal(err)
	}
	return w, fc, media
}

func write(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

var realMKV = append([]byte{0x1A, 0x45, 0xDF, 0xA3}, []byte("matroska EVIL-looking bytes are fine inside a real video")...)

func TestInfectedFilesGoToQuarantineAndVideosAreSkipped(t *testing.T) {
	w, fc, media := setup(t)
	film := filepath.Join(media, "library", "Movies", "Some.Film")
	write(t, filepath.Join(film, "film.mkv"), realMKV)
	write(t, filepath.Join(film, "notes.txt"), []byte("hello"))
	write(t, filepath.Join(film, "extras", "player.zip"), []byte("EVIL payload"))
	write(t, filepath.Join(film, "sample.mkv"), []byte("MZ EVIL pretending to be a video"))

	r := Request{ID: "id-1", Path: "Movies/Some.Film", Name: "Some Film"}
	if ok, err := w.Dir.Enqueue(r); !ok || err != nil {
		t.Fatalf("enqueue: %v %v", ok, err)
	}
	if st, _ := w.Dir.State(r.ID); st != StateQueued {
		t.Fatalf("state = %q, want queued", st)
	}
	if ok, _ := w.Dir.Enqueue(r); ok {
		t.Fatal("queued twice")
	}

	w.Once(context.Background())

	st, res := w.Dir.State(r.ID)
	if st != Infected || res == nil {
		t.Fatalf("state = %q %+v, want infected", st, res)
	}
	if res.Scanned != 3 || res.Skipped != 1 {
		t.Errorf("scanned %d, skipped %d; want 3 and 1 (the real video is skipped, the fake one is not)", res.Scanned, res.Skipped)
	}
	if strings.Contains(strings.Join(fc.listed, " "), "film.mkv") {
		t.Error("the genuine video was sent to ClamAV")
	}
	var got []string
	for _, th := range res.Threats {
		got = append(got, th.File+"="+th.Signature)
	}
	if strings.Join(got, ",") != "extras/player.zip=Test.Evil-Signature,sample.mkv=Test.Evil-Signature" {
		t.Errorf("threats = %v", got)
	}
	for _, f := range []string{"extras/player.zip", "sample.mkv"} {
		if _, err := os.Stat(filepath.Join(film, f)); !os.IsNotExist(err) {
			t.Errorf("%s is still in the library", f)
		}
		if _, err := os.Stat(filepath.Join(media, res.Quarantine, "Movies", "Some.Film", f)); err != nil {
			t.Errorf("%s isn't in quarantine: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(film, "notes.txt")); err != nil {
		t.Error("a clean file was moved")
	}
	if ok, _ := w.Dir.Enqueue(r); ok {
		t.Error("a scanned download was queued again")
	}
}

func TestOnlyVideosNeedNoClamAV(t *testing.T) {
	w, fc, media := setup(t)
	write(t, filepath.Join(media, "library", "Movies", "Film.mkv"), realMKV)
	_, _ = w.Dir.Enqueue(Request{ID: "v", Path: "Movies/Film.mkv"})
	w.Once(context.Background())
	if st, res := w.Dir.State("v"); st != Clean || res.Skipped != 1 || res.Scanned != 0 {
		t.Fatalf("got %q %+v", st, res)
	}
	if fc.scans != 0 {
		t.Error("ClamAV was started for a video-only download")
	}
}

func TestBadAndMissingPaths(t *testing.T) {
	w, _, media := setup(t)
	write(t, filepath.Join(media, "secret.txt"), []byte("outside the library"))
	for id, p := range map[string]string{"up": "../secret.txt", "abs": "/etc/passwd", "gone": "Movies/Deleted.Film"} {
		_, _ = w.Dir.Enqueue(Request{ID: id, Path: p})
	}
	w.Once(context.Background())
	for _, id := range []string{"up", "abs", "gone"} {
		if st, res := w.Dir.State(id); st != Failed || res.Error == "" {
			t.Errorf("%s: got %q %+v, want an error", id, st, res)
		}
	}
}

func TestWaitsForSignaturesAndForget(t *testing.T) {
	w, fc, media := setup(t)
	w.Run = func(ctx context.Context, name string, args ...string) ([]byte, int, error) {
		if name == "freshclam" {
			return []byte("can't reach the server"), 1, nil
		}
		return fc.run(ctx, name, args...)
	}
	write(t, filepath.Join(media, "library", "Movies", "a.txt"), []byte("x"))
	_, _ = w.Dir.Enqueue(Request{ID: "a", Path: "Movies/a.txt"})
	w.Once(context.Background())
	if st, _ := w.Dir.State("a"); st != StateQueued {
		t.Fatalf("without signatures the request should wait, got %q", st)
	}
	w.Run, w.lastTry = fc.run, time.Time{}
	w.Once(context.Background())
	if st, _ := w.Dir.State("a"); st != Clean {
		t.Fatalf("got %q after signatures arrived", st)
	}
	w.Dir.Forget("a")
	if st, _ := w.Dir.State("a"); st != "" {
		t.Fatalf("forget left %q", st)
	}
}

func TestHeartbeat(t *testing.T) {
	d := Dir(t.TempDir())
	if d.ScannerAlive() {
		t.Fatal("alive before any beat")
	}
	_ = d.Beat()
	if !d.ScannerAlive() {
		t.Fatal("not alive after a beat")
	}
}

func TestParseFound(t *testing.T) {
	got := parseFound([]byte("/m/a: b/c.zip: Eicar-Signature FOUND\n/m/ok.txt: OK\nLibClamAV Warning: something\n"))
	if len(got) != 1 || got["/m/a: b/c.zip"] != "Eicar-Signature" {
		t.Fatalf("got %v", got)
	}
}
