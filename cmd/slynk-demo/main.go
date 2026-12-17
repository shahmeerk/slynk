// Command slynk-demo runs the real Slynk panel against in-memory fakes with sample data,
// so you can look around (and run browser tests) without Docker, a VPN or any downloads.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"time"

	"slynk/internal/app"
	"slynk/internal/auth"
	"slynk/internal/config"
	"slynk/internal/fakes"
	"slynk/internal/qbt"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8443", "address for the panel")
	dir := flag.String("dir", "", "media folder (default: a temporary folder)")
	pass := flag.String("password", "slynk-demo-pass", "panel password")
	fast := flag.Bool("fast", false, "make the fake VPN connect instantly")
	empty := flag.Bool("empty", false, "start with no sample data")
	lowDisk := flag.String("disk", "ok", "pretend the disk is: ok | low | critical")
	flag.Parse()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))

	media := *dir
	if media == "" {
		d, err := os.MkdirTemp("", "slynk-demo-")
		must(err)
		defer func() { _ = os.RemoveAll(d) }()
		media = d
	}
	data, err := os.MkdirTemp("", "slynk-demo-data-")
	must(err)
	defer func() { _ = os.RemoveAll(data) }()

	gl := fakes.NewGluetun("demo-gluetun-key")
	if !*fast {
		gl.ConnectDelay = 3 * time.Second
	}
	qb := fakes.NewQBT("slynk", "demo-qbt-pass")
	jf := fakes.NewJellyfin("demo-jellyfin-key")
	gs, qs, js := httptest.NewServer(gl), httptest.NewServer(qb), httptest.NewServer(jf)
	defer gs.Close()
	defer qs.Close()
	defer js.Close()

	if !*empty {
		seed(media, qb, jf)
	} else {
		must(os.MkdirAll(filepath.Join(media, "library"), 0o755))
	}

	hash, err := auth.HashPassword(*pass)
	must(err)
	cfg, err := config.LoadFrom(func(k string) string {
		return map[string]string{
			"SLYNK_LISTEN": *listen, "SLYNK_PASSWORD_HASH": hash, "SLYNK_QBT_PASSWORD": "demo-qbt-pass", "SLYNK_GLUETUN_API_KEY": "demo-gluetun-key",
			"SLYNK_MEDIA_DIR": media, "SLYNK_DATA_DIR": data, "SLYNK_QBT_URL": qs.URL, "SLYNK_GLUETUN_URL": gs.URL,
			"SLYNK_JELLYFIN_URL": js.URL, "SLYNK_JELLYFIN_API_KEY": "demo-jellyfin-key", "SLYNK_JELLYFIN_PUBLIC_URL": "http://jellyfin.example:8096",
			"SLYNK_DISK_MIN_GB": "0", "SLYNK_DISK_WARN_GB": "0", "SLYNK_PLAYER": "firetv",
		}[k]
	})
	must(err)
	switch *lowDisk { // pretend the disk is nearly full (thresholds far above any real disk)
	case "low":
		cfg.DiskWarnBytes = 1 << 62
	case "critical":
		cfg.DiskWarnBytes, cfg.DiskMinBytes = 1<<62, 1<<62
	}

	a := app.New(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	a.Run(ctx)
	go func() { // animate downloads
		for range time.Tick(time.Second) {
			qb.Tick()
			jitter(qb)
		}
	}()

	ln, err := net.Listen("tcp", *listen)
	must(err)
	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	fmt.Printf("Slynk demo is running\n  open      http://%s\n  password  %s\n  media     %s\n", *listen, *pass, media)
	_ = srv.Serve(ln)
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "slynk-demo:", err)
		os.Exit(1)
	}
}

// jitter makes speeds wobble a little so the UI feels alive.
func jitter(qb *fakes.QBT) {
	for _, h := range []string{demoHash("ubuntu"), demoHash("elephants")} {
		if t, ok := qb.Get(h); ok && t.State == "downloading" {
			t.DLSpeed = int64(float64(t.DLSpeed)*(0.9+rand.Float64()*0.2)) + 1
			qb.Seed(t)
		}
	}
}

func demoHash(s string) string {
	h := fmt.Sprintf("%x", s)
	for len(h) < 40 {
		h += "0"
	}
	return h[:40]
}

type film struct {
	cat, folder, file string
	streams           []map[string]any
}

// Stream info as Jellyfin reports it, so the library can show quality badges and playback notes.
func video(w, h int, rangeType string) map[string]any {
	return map[string]any{"Type": "Video", "Codec": "hevc", "Width": w, "Height": h, "VideoRangeType": rangeType, "BitRate": 30_000_000}
}

func audio(codec, profile string, channels int, def bool) map[string]any {
	return map[string]any{"Type": "Audio", "Codec": codec, "Profile": profile, "Channels": channels, "IsDefault": def}
}

func seed(media string, qb *fakes.QBT, jf *fakes.Jellyfin) {
	films := []film{
		{"Movies", "Big.Buck.Bunny.2008.1080p", "Big.Buck.Bunny.2008.1080p.mp4", []map[string]any{
			video(1920, 1080, "SDR"), audio("ac3", "", 6, true)}},
		{"Movies", "Sintel.2010.720p", "Sintel.2010.720p.mp4", []map[string]any{
			video(1280, 720, "SDR"), audio("dts", "DTS-HD MA", 6, true), audio("ac3", "", 6, false)}},
		{"Movies", "Tears.of.Steel.2012", "Tears.of.Steel.2012.mp4", []map[string]any{
			video(3840, 2160, "DOVIWithHDR10"), audio("eac3", "Dolby Digital Plus + Dolby Atmos", 6, true)}},
		{"Movies", "Cosmos.Laundromat.2015", "Cosmos.Laundromat.2015.mp4", nil},
		{"TV", "Night.Sky.Documentary.S01", "Night.Sky.S01E01.mp4", nil},
	}
	clip := makeClip(media)
	var items []fakes.JItem
	for i, f := range films {
		dir := filepath.Join(media, "library", f.cat, f.folder)
		must(os.MkdirAll(dir, 0o755))
		if clip != "" {
			must(copyFile(clip, filepath.Join(dir, f.file)))
		} else {
			must(os.WriteFile(filepath.Join(dir, f.file), make([]byte, 200_000), 0o644))
		}
		past := time.Now().Add(-time.Duration(i*20+5) * time.Hour)
		_ = os.Chtimes(filepath.Join(dir, f.file), past, past)
		_ = os.Chtimes(dir, past, past)
		typ := "Movie"
		p := filepath.Join(dir, f.file)
		if f.cat == "TV" {
			typ, p = "Series", dir
		}
		if i != 3 { // leave one unscanned to show the "Jellyfin is scanning" tag
			items = append(items, fakes.JItem{ID: fmt.Sprintf("%032x", i+1), Name: f.folder, Type: typ, Path: p, Streams: f.streams})
		}
		qb.Seed(qbt.Torrent{Hash: fmt.Sprintf("%040x", i+1), Name: f.folder, Category: f.cat, State: "stalledUP", Progress: 1,
			Size: 800 << 20, Downloaded: 800 << 20, ContentPath: dir, AddedOn: past.Unix(), NumSeeds: 0})
	}
	// a risky file inside a download, to show the flag
	risky := filepath.Join(media, "library", "Movies", "Tears.of.Steel.2012", "install-codec.exe")
	_ = os.WriteFile(risky, []byte("x"), 0o644)
	_ = os.Chtimes(risky, time.Now().Add(-45*time.Hour), time.Now().Add(-45*time.Hour))
	jf.SetItems(items)
	now := time.Now().Unix()
	qb.Seed(qbt.Torrent{Hash: demoHash("ubuntu"), Name: "ubuntu-24.04.1-desktop-amd64.iso", Category: "Other", State: "downloading", Progress: 0.42, Size: 6_200 << 20, Downloaded: 2_604 << 20, DLSpeed: 8_400_000, ETA: 450, NumSeeds: 38, NumLeechs: 6, AddedOn: now - 600})
	qb.Seed(qbt.Torrent{Hash: demoHash("elephants"), Name: "Elephants.Dream.2006.1080p.BluRay", Category: "Movies", State: "downloading", Progress: 0.07, Size: 1_800 << 20, Downloaded: 126 << 20, DLSpeed: 2_100_000, ETA: 800, NumSeeds: 11, NumLeechs: 2, AddedOn: now - 120})
	qb.Seed(qbt.Torrent{Hash: demoHash("public"), Name: "Public.Domain.Film.Collection.1920-1950", Category: "Movies", State: "stoppedDL", Progress: 0.61, Size: 14_000 << 20, Downloaded: 8_540 << 20, AddedOn: now - 4000})
	qb.Seed(qbt.Torrent{Hash: demoHash("metropolis"), Name: "Metropolis.1927.Restored", Category: "Movies", State: "stalledDL", Progress: 0.18, Size: 3_100 << 20, Downloaded: 558 << 20, NumSeeds: 0, AddedOn: now - 2500})
}

// makeClip renders a short test video with ffmpeg if it is installed, so Preview has something to play.
func makeClip(media string) string {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		return ""
	}
	out := filepath.Join(os.TempDir(), "slynk-demo-clip.mp4")
	if st, err := os.Stat(out); err == nil && st.Size() > 1000 {
		return out
	}
	cmd := exec.Command(ff, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24:duration=6", "-f", "lavfi", "-i", "sine=frequency=330:duration=6",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "veryfast", "-crf", "30", "-c:a", "aac", "-b:a", "48k", "-movflags", "+faststart", "-shortest", out)
	if cmd.Run() != nil {
		return ""
	}
	return out
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}
