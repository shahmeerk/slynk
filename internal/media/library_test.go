package media

import (
	"os"
	"path/filepath"
	"testing"

	"slynk/internal/config"
)

var cats = []config.Category{{Name: "Movies", Dir: "Movies"}, {Name: "TV", Dir: "TV"}, {Name: "Other", Dir: "Other"}}

func setup(t *testing.T) (*Library, string) {
	t.Helper()
	dir := t.TempDir()
	l := New(dir, cats, config.DefaultBlockedExtensions)
	if err := l.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	return l, dir
}

func write(t *testing.T, p string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListScansFoldersAndFlagsRiskyFiles(t *testing.T) {
	l, dir := setup(t)
	write(t, filepath.Join(dir, "library/Movies/Big.Buck.Bunny.2008/bbb.mp4"), 1000)
	write(t, filepath.Join(dir, "library/Movies/Big.Buck.Bunny.2008/readme.txt"), 10)
	write(t, filepath.Join(dir, "library/Movies/Big.Buck.Bunny.2008/setup.exe"), 5)
	write(t, filepath.Join(dir, "library/Other/clip.mkv"), 300)
	write(t, filepath.Join(dir, "library/Other/.hidden"), 1)
	write(t, filepath.Join(dir, "library/Other/partial.mkv.!qB"), 1)

	list, err := l.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("want 2 entries, got %d (%v)", len(list), err)
	}
	var movie, clip Entry
	for _, e := range list {
		if e.Category == "Movies" {
			movie = e
		} else {
			clip = e
		}
	}
	if movie.Title != "Big Buck Bunny 2008" || movie.Size != 1015 || movie.FileCnt != 3 || !movie.IsDir {
		t.Fatalf("movie wrong: %+v", movie)
	}
	if len(movie.Videos) != 1 || movie.Videos[0].Path != "bbb.mp4" || !movie.Videos[0].Playable {
		t.Fatalf("videos wrong: %+v", movie.Videos)
	}
	if len(movie.Flagged) != 1 || movie.Flagged[0] != "setup.exe" {
		t.Fatalf("flagged wrong: %v", movie.Flagged)
	}
	if clip.Title != "clip" || clip.IsDir || clip.Size != 300 || len(clip.Videos) != 1 {
		t.Fatalf("single file wrong: %+v", clip)
	}
}

func TestDeleteRemovesFilesAndStaysInsideLibrary(t *testing.T) {
	l, dir := setup(t)
	outside := filepath.Join(dir, "downloads/complete/keep.txt")
	write(t, outside, 5)
	write(t, filepath.Join(dir, "library/TV/Show.S01/e01.mkv"), 10)
	list, _ := l.List()
	if len(list) != 1 {
		t.Fatal("expected one entry")
	}
	if _, err := l.Delete(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "library/TV/Show.S01")); !os.IsNotExist(err) {
		t.Fatal("folder not deleted")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("deleted something outside the library")
	}
	if list, _ = l.List(); len(list) != 0 {
		t.Fatal("cache not invalidated after delete")
	}
}

func TestUnsafeIDsAreRejected(t *testing.T) {
	l, dir := setup(t)
	secret := filepath.Join(dir, "secret.txt")
	write(t, secret, 5)
	write(t, filepath.Join(dir, "library/Other/ok.mp4"), 5)
	for _, id := range []string{
		"", "!!!", encodeID("Other", ".."), encodeID("Other", "../../secret.txt"), encodeID("Nope", "ok.mp4"),
		encodeID("Other", "nothere.mp4"), encodeID("../", "x"),
	} {
		if _, err := l.Delete(id); err == nil {
			t.Fatalf("delete accepted id %q", id)
		}
	}
	if _, err := os.Stat(secret); err != nil {
		t.Fatal("secret file touched")
	}
}

func TestSymlinksNeverEscape(t *testing.T) {
	l, dir := setup(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "private.mp4"), 99)
	if err := os.Symlink(outside, filepath.Join(dir, "library/Other/linkdir")); err != nil {
		t.Skip("symlinks unavailable")
	}
	write(t, filepath.Join(dir, "library/Movies/Real/movie.mp4"), 10)
	if err := os.Symlink(filepath.Join(outside, "private.mp4"), filepath.Join(dir, "library/Movies/Real/evil.mp4")); err != nil {
		t.Fatal(err)
	}
	list, _ := l.List()
	for _, e := range list {
		if e.Name == "linkdir" {
			t.Fatal("symlinked top-level entry listed")
		}
		if e.Name == "Real" && e.Size != 10 {
			t.Fatalf("symlinked file counted: size=%d", e.Size)
		}
	}
	id := encodeID("Movies", "Real")
	if f, _, err := l.OpenFile(id, "evil.mp4"); err == nil {
		_ = f.Close()
		t.Fatal("opened a file through an escaping symlink")
	}
	if f, _, err := l.OpenFile(id, "../../../private.mp4"); err == nil {
		_ = f.Close()
		t.Fatal("opened a file outside the entry")
	}
	if f, _, err := l.OpenFile(id, "movie.mp4"); err != nil {
		t.Fatal("couldn't open a legitimate file:", err)
	} else {
		_ = f.Close()
	}
	// deleting the entry must not delete what the symlink points to
	if _, err := l.Delete(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside, "private.mp4")); err != nil {
		t.Fatal("delete followed a symlink out of the library")
	}
}

func TestTitle(t *testing.T) {
	cases := map[string]string{
		"Big.Buck.Bunny.2008.1080p": "Big Buck Bunny 2008 1080p",
		"My_Film":                   "My Film",
		"Already Spaced":            "Already Spaced",
	}
	for in, want := range cases {
		if got := Title(in, true); got != want {
			t.Errorf("Title(%q)=%q want %q", in, got, want)
		}
	}
	if Title("clip.final.mkv", false) != "clip final" {
		t.Error("extension not trimmed")
	}
}
