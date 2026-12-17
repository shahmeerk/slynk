package app

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // test hashes
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"slynk/internal/auth"
	"slynk/internal/config"
	"slynk/internal/fakes"
	"slynk/internal/qbt"
	"slynk/internal/scan"
)

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	os.Exit(m.Run())
}

const testPassword = "open sesame 123"

type env struct {
	t     *testing.T
	app   *App
	srv   *httptest.Server
	gl    *fakes.Gluetun
	qb    *fakes.QBT
	jf    *fakes.Jellyfin
	media string
	hc    *http.Client
	csrf  string
}

func newEnv(t *testing.T, tweak func(*config.Config)) *env {
	t.Helper()
	e := &env{t: t, media: t.TempDir()}
	e.gl, e.qb, e.jf = fakes.NewGluetun("gkey"), fakes.NewQBT("slynk", "qpass"), fakes.NewJellyfin("jkey")
	gs, qs, js := httptest.NewServer(e.gl), httptest.NewServer(e.qb), httptest.NewServer(e.jf)
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadFrom(func(k string) string {
		return map[string]string{
			"SLYNK_PASSWORD_HASH": hash, "SLYNK_QBT_PASSWORD": "qpass", "SLYNK_GLUETUN_API_KEY": "gkey",
			"SLYNK_MEDIA_DIR": e.media, "SLYNK_DATA_DIR": t.TempDir(), "SLYNK_QBT_URL": qs.URL, "SLYNK_GLUETUN_URL": gs.URL,
			"SLYNK_JELLYFIN_URL": js.URL, "SLYNK_JELLYFIN_API_KEY": "jkey", "SLYNK_JELLYFIN_PUBLIC_URL": "http://tv.example:8096",
			"SLYNK_DISK_WARN_GB": "0", "SLYNK_DISK_MIN_GB": "0", "SLYNK_VPN_TIMEOUT_SECONDS": "3",
		}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	if tweak != nil {
		tweak(cfg)
	}
	e.app = New(cfg)
	e.srv = httptest.NewServer(e.app.Handler())
	t.Cleanup(func() { e.srv.Close(); gs.Close(); qs.Close(); js.Close() })
	jar, _ := cookiejar.New(nil)
	e.hc = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	e.qb.OnDelete = func(p string) { _ = os.RemoveAll(p) }
	return e
}

// call sends a request; body may be nil, a map (JSON) or a ready *http.Request body with ctype.
func (e *env) call(method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	code, raw := e.raw(method, path, body, "")
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return code, out
}

func (e *env) raw(method, path string, body any, ctype string) (int, []byte) {
	e.t.Helper()
	var rdr io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rdr = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rdr = bytes.NewReader(j)
		ctype = "application/json"
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rdr)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if e.csrf != "" {
		req.Header.Set("X-CSRF-Token", e.csrf)
	}
	resp, err := e.hc.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func (e *env) login() {
	e.t.Helper()
	code, out := e.call("POST", "/api/login", map[string]string{"password": testPassword})
	if code != 200 {
		e.t.Fatalf("login failed: %d %v", code, out)
	}
	e.csrf, _ = out["csrf"].(string)
}

func (e *env) seedDone(cat, name string, files map[string]int) qbt.Torrent {
	e.t.Helper()
	dir := filepath.Join(e.media, "library", cat)
	_ = os.MkdirAll(dir, 0o755)
	for f, n := range files {
		p := filepath.Join(dir, name, f)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), n), 0o644); err != nil {
			e.t.Fatal(err)
		}
	}
	sum := sha1.Sum([]byte(name))
	tt := qbt.Torrent{Hash: hex.EncodeToString(sum[:]), Name: name, Category: cat, State: "stalledUP", Progress: 1, Size: 100,
		ContentPath: filepath.Join(dir, name), SavePath: dir}
	e.qb.Seed(tt)
	return tt
}

func TestAuthRequiredEverywhere(t *testing.T) {
	e := newEnv(t, nil)
	for _, c := range [][2]string{{"GET", "/api/state"}, {"GET", "/api/library"}, {"POST", "/api/torrents"}, {"POST", "/api/vpn"},
		{"DELETE", "/api/library/abc?confirm=delete"}, {"GET", "/api/library/abc/stream"}, {"GET", "/api/poster/" + strings.Repeat("a", 32)}} {
		if code, _ := e.call(c[0], c[1], nil); code != 401 {
			t.Errorf("%s %s without login = %d, want 401", c[0], c[1], code)
		}
	}
	if code, _ := e.raw("GET", "/healthz", nil, ""); code != 200 {
		t.Error("healthz must be public")
	}
	_, out := e.call("GET", "/api/session", nil)
	if out["authenticated"] != false {
		t.Error("session should be unauthenticated")
	}
}

func TestLoginWrongThenRightAndLogout(t *testing.T) {
	e := newEnv(t, nil)
	if code, _ := e.call("POST", "/api/login", map[string]string{"password": "nope nope"}); code != 401 {
		t.Fatalf("wrong password = %d", code)
	}
	e.login()
	if code, _ := e.call("GET", "/api/state", nil); code != 200 {
		t.Fatalf("state after login = %d", code)
	}
	if code, _ := e.call("POST", "/api/logout", nil); code != 200 {
		t.Fatal("logout failed")
	}
	if code, _ := e.call("GET", "/api/state", nil); code != 401 {
		t.Fatal("still signed in after logout")
	}
}

func TestLoginIsRateLimited(t *testing.T) {
	e := newEnv(t, nil)
	var last int
	for i := 0; i < 6; i++ {
		last, _ = e.call("POST", "/api/login", map[string]string{"password": "wrong wrong"})
	}
	if last != 429 {
		t.Fatalf("6th bad login = %d, want 429", last)
	}
	// even the right password is refused while locked
	if code, _ := e.call("POST", "/api/login", map[string]string{"password": testPassword}); code != 429 {
		t.Fatalf("locked login = %d", code)
	}
}

func TestCSRFAndOriginProtection(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	good := e.csrf

	e.csrf = ""
	if code, _ := e.call("POST", "/api/vpn", map[string]bool{"on": true}); code != 403 {
		t.Fatalf("missing CSRF token = %d, want 403", code)
	}
	e.csrf = "forged"
	if code, _ := e.call("POST", "/api/vpn", map[string]bool{"on": true}); code != 403 {
		t.Fatalf("wrong CSRF token = %d, want 403", code)
	}
	e.csrf = good
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/vpn", strings.NewReader(`{"on":true}`))
	req.Header.Set("X-CSRF-Token", good)
	req.Header.Set("Origin", "https://evil.example")
	resp, _ := e.hc.Do(req)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 403 {
		t.Fatalf("cross-origin request = %d, want 403", resp.StatusCode)
	}
	if code, _ := e.call("POST", "/api/vpn", map[string]bool{"on": true}); code != 202 {
		t.Fatalf("valid request = %d", code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t, nil)
	resp, _ := http.Get(e.srv.URL + "/")
	defer func() { _ = resp.Body.Close() }()
	for h, want := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer"} {
		if resp.Header.Get(h) != want {
			t.Errorf("%s = %q", h, resp.Header.Get(h))
		}
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "unsafe-") {
		t.Errorf("weak CSP: %s", csp)
	}
}

func TestStateAggregates(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	e.qb.Seed(qbt.Torrent{Hash: strings.Repeat("cd", 20), Name: "Linux ISO", Category: "Other", State: "downloading", Progress: 0.5, Size: 1000, Downloaded: 500, DLSpeed: 100, ETA: 5, NumSeeds: 3, NumLeechs: 1})
	code, out := e.call("GET", "/api/state", nil)
	if code != 200 {
		t.Fatal(code)
	}
	vpnv := out["vpn"].(map[string]any)
	if vpnv["state"] != "connected" || vpnv["protected"] != true || vpnv["ip"] != "185.213.154.68" {
		t.Fatalf("vpn: %v", vpnv)
	}
	tors := out["torrents"].([]any)
	if len(tors) != 1 {
		t.Fatalf("torrents: %v", tors)
	}
	tv := tors[0].(map[string]any)
	if tv["status"] != "downloading" || tv["peers"].(float64) != 4 || tv["progress"].(float64) != 0.5 {
		t.Fatalf("torrent view: %v", tv)
	}
	if out["qbittorrent"].(map[string]any)["ok"] != true || out["jellyfin"].(map[string]any)["ok"] != true {
		t.Fatalf("services: %v", out)
	}
}

func TestAddMagnetFileAndRules(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	magnet := "magnet:?xt=urn:btih:c12fe1c06bba254a9dc9f519b335aa7c1367a88a&dn=Big+Buck+Bunny"
	if code, out := e.call("POST", "/api/torrents", map[string]string{"url": magnet, "category": "Movies"}); code != 200 {
		t.Fatalf("add magnet = %d %v", code, out)
	}
	if e.qb.Count() != 1 {
		t.Fatal("torrent not added in qBittorrent")
	}

	// .torrent upload
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "debian.torrent")
	_, _ = fw.Write([]byte("d8:announce20:http://t.example/ann4:infod6:lengthi1e4:name1:aee"))
	_ = mw.WriteField("category", "TV")
	_ = mw.Close()
	if code, raw := e.raw("POST", "/api/torrents", buf.Bytes(), mw.FormDataContentType()); code != 200 {
		t.Fatalf("upload = %d %s", code, raw)
	}
	if e.qb.Count() != 2 {
		t.Fatal("uploaded torrent missing")
	}

	// a non-torrent file is refused before it reaches qBittorrent
	buf.Reset()
	mw = multipart.NewWriter(&buf)
	fw, _ = mw.CreateFormFile("file", "evil.torrent")
	_, _ = fw.Write([]byte("MZ this is a windows program, not a torrent"))
	_ = mw.Close()
	if code, _ := e.raw("POST", "/api/torrents", buf.Bytes(), mw.FormDataContentType()); code != 400 {
		t.Fatalf("fake torrent = %d, want 400", code)
	}

	for _, bad := range []map[string]string{
		{"url": "hello", "category": "Movies"},
		{"url": "http://192.168.1.1/x.torrent", "category": "Movies"},
		{"url": magnet, "category": "Warez"},
		{"url": "", "category": "Movies"},
	} {
		if code, _ := e.call("POST", "/api/torrents", bad); code != 400 {
			t.Errorf("accepted %v (%d)", bad, code)
		}
	}
	if e.qb.Count() != 2 {
		t.Fatal("a rejected request still reached qBittorrent")
	}
}

func TestNothingStartsWhileVPNIsOff(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	hash := strings.Repeat("ef", 20)
	e.qb.Seed(qbt.Torrent{Hash: hash, Name: "x", State: "stoppedDL", Progress: 0.1, Size: 10})
	e.gl.Drop()
	_ = e.app.vpn.Set(false)
	time.Sleep(50 * time.Millisecond)

	magnet := "magnet:?xt=urn:btih:c12fe1c06bba254a9dc9f519b335aa7c1367a88a"
	if code, out := e.call("POST", "/api/torrents", map[string]string{"url": magnet, "category": "Movies"}); code != 409 {
		t.Fatalf("add while off = %d %v, want 409", code, out)
	}
	if code, _ := e.call("POST", "/api/torrents/"+hash+"/resume", nil); code != 409 {
		t.Fatalf("resume while off = %d, want 409", code)
	}
	if tt, _ := e.qb.Get(hash); tt.State == "downloading" {
		t.Fatal("torrent resumed while the VPN was off")
	}
}

func TestDiskGuardRefusesNewTorrents(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.DiskMinBytes, c.DiskWarnBytes = 1<<60, 1<<61 })
	e.login()
	code, out := e.call("POST", "/api/torrents", map[string]string{"url": "magnet:?xt=urn:btih:c12fe1c06bba254a9dc9f519b335aa7c1367a88a", "category": "Movies"})
	if code != 507 || !strings.Contains(out["error"].(string), "free") {
		t.Fatalf("low disk add = %d %v", code, out)
	}
	_, st := e.call("GET", "/api/state", nil)
	if st["disk"].(map[string]any)["level"] != "critical" {
		t.Fatalf("disk level: %v", st["disk"])
	}
}

func TestDiskGuardPausesRunningDownloads(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.DiskMinBytes, c.DiskWarnBytes = 1<<60, 1<<61 })
	e.qb.Seed(qbt.Torrent{Hash: strings.Repeat("11", 20), State: "downloading", Progress: 0.3, Size: 10})
	e.qb.Seed(qbt.Torrent{Hash: strings.Repeat("22", 20), State: "stalledUP", Progress: 1, Size: 10})
	tors, _ := e.app.qb.Torrents(t.Context())
	e.app.guardDisk(t.Context(), tors)
	if a, _ := e.qb.Get(strings.Repeat("11", 20)); a.State != "stoppedDL" {
		t.Fatalf("download not paused: %s", a.State)
	}
	if b, _ := e.qb.Get(strings.Repeat("22", 20)); b.State != "stalledUP" {
		t.Fatalf("finished torrent touched: %s", b.State)
	}
}

func TestPauseResumeRemoveValidateHash(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	hash := strings.Repeat("ab", 20)
	e.qb.Seed(qbt.Torrent{Hash: hash, State: "downloading", Progress: 0.2, Size: 10})
	if code, _ := e.call("POST", "/api/torrents/"+hash+"/pause", nil); code != 200 {
		t.Fatal("pause failed")
	}
	if tt, _ := e.qb.Get(hash); tt.State != "stoppedDL" {
		t.Fatalf("state %s", tt.State)
	}
	if code, _ := e.call("POST", "/api/torrents/"+hash+"/resume", nil); code != 200 {
		t.Fatal("resume failed")
	}
	if tt, _ := e.qb.Get(hash); tt.State != "downloading" {
		t.Fatalf("state %s", tt.State)
	}
	if code, _ := e.call("POST", "/api/torrents/not-a-hash/pause", nil); code != 400 {
		t.Fatal("junk hash accepted")
	}
	if code, _ := e.call("DELETE", "/api/torrents/"+hash+"?files=1", nil); code != 200 || e.qb.Count() != 0 {
		t.Fatal("remove failed")
	}
}

func TestQBittorrentV4EndpointsStillWork(t *testing.T) {
	e := newEnv(t, nil)
	e.qb.NewAPI = false
	e.login()
	hash := strings.Repeat("ab", 20)
	e.qb.Seed(qbt.Torrent{Hash: hash, State: "downloading", Progress: 0.2, Size: 10})
	if code, _ := e.call("POST", "/api/torrents/"+hash+"/pause", nil); code != 200 {
		t.Fatal("pause failed on v4")
	}
	if tt, _ := e.qb.Get(hash); tt.State != "pausedDL" {
		t.Fatalf("state %s", tt.State)
	}
}

func TestVPNToggleOverAPI(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	hash := strings.Repeat("ab", 20)
	e.qb.Seed(qbt.Torrent{Hash: hash, State: "downloading", Progress: 0.2, Size: 10})
	if code, _ := e.call("POST", "/api/vpn", map[string]string{"nope": "x"}); code != 400 {
		t.Fatal("bad body accepted")
	}
	if code, _ := e.call("POST", "/api/vpn", map[string]bool{"on": false}); code != 202 {
		t.Fatal("off rejected")
	}
	waitState(t, e, "off")
	if tt, _ := e.qb.Get(hash); tt.State == "downloading" {
		t.Fatal("not paused")
	}
	_, st := e.call("GET", "/api/state", nil)
	if v := st["vpn"].(map[string]any); v["protected"] != false || v["desired"] != "off" {
		t.Fatalf("vpn view: %v", v)
	}
	e.call("POST", "/api/vpn", map[string]bool{"on": true})
	waitState(t, e, "connected")
	time.Sleep(100 * time.Millisecond)
	if tt, _ := e.qb.Get(hash); tt.State != "downloading" {
		t.Fatalf("not resumed: %s", tt.State)
	}
}

func waitState(t *testing.T, e *env, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		e.app.dropStateCache()
		_, st := e.call("GET", "/api/state", nil)
		if st["vpn"].(map[string]any)["state"] == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("VPN never reached %q", want)
}

func TestLibraryListingWithPosters(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	tt := e.seedDone("Movies", "Big.Buck.Bunny.2008", map[string]int{"bbb.mp4": 500, "run.exe": 3})
	e.jf.SetItems([]fakes.JItem{{ID: strings.Repeat("a1", 16), Name: "Big Buck Bunny", Type: "Movie", Path: filepath.Join(tt.ContentPath, "bbb.mp4")}})
	code, out := e.call("GET", "/api/library", nil)
	if code != 200 {
		t.Fatal(code)
	}
	entries := out["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("entries: %v", entries)
	}
	en := entries[0].(map[string]any)
	if en["title"] != "Big Buck Bunny 2008" || en["inJellyfin"] != true || en["poster"] != "/api/poster/"+strings.Repeat("a1", 16) {
		t.Fatalf("entry: %v", en)
	}
	if fl := en["flagged"].([]any); len(fl) != 1 || fl[0] != "run.exe" {
		t.Fatalf("flagged: %v", fl)
	}
	if !strings.HasPrefix(en["jellyfinUrl"].(string), "http://tv.example:8096/web/index.html#!/details?id=") {
		t.Fatalf("watch url: %v", en["jellyfinUrl"])
	}
	// poster proxy returns a real image and never exposes the key
	resp, err := e.hc.Get(e.srv.URL + "/api/poster/" + strings.Repeat("a1", 16))
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("poster: %v %v", resp, err)
	}
	if code, _ := e.raw("GET", "/api/poster/..%2f..%2fetc", nil, ""); code != 404 {
		t.Fatal("poster id not validated")
	}
}

func TestDeleteRemovesFilesTorrentAndTellsJellyfin(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	tt := e.seedDone("Movies", "Big.Buck.Bunny.2008", map[string]int{"bbb.mp4": 500})
	keep := e.seedDone("TV", "Keep.Me", map[string]int{"e01.mkv": 5})

	_, out := e.call("GET", "/api/library", nil)
	var id string
	for _, x := range out["entries"].([]any) {
		if x.(map[string]any)["name"] == "Big.Buck.Bunny.2008" {
			id = x.(map[string]any)["id"].(string)
		}
	}
	if id == "" {
		t.Fatal("entry not listed")
	}
	if code, _ := e.call("DELETE", "/api/library/"+id, nil); code != 400 {
		t.Fatal("delete without confirmation allowed")
	}
	before := e.jf.RefreshCount()
	code, res := e.call("DELETE", "/api/library/"+id+"?confirm=delete", nil)
	if code != 200 || res["torrentsRemoved"].(float64) != 1 {
		t.Fatalf("delete = %d %v", code, res)
	}
	if _, err := os.Stat(tt.ContentPath); !os.IsNotExist(err) {
		t.Fatal("files still on disk")
	}
	if _, ok := e.qb.Get(tt.Hash); ok {
		t.Fatal("torrent still in qBittorrent")
	}
	if _, ok := e.qb.Get(keep.Hash); !ok {
		t.Fatal("another torrent was removed")
	}
	if e.jf.RefreshCount() != before+1 || len(e.jf.Deleted) != 1 || e.jf.Deleted[0] != tt.ContentPath {
		t.Fatalf("jellyfin not told: refreshes=%d deleted=%v", e.jf.RefreshCount(), e.jf.Deleted)
	}
	if code, _ := e.call("DELETE", "/api/library/"+id+"?confirm=delete", nil); code != 404 {
		t.Fatalf("second delete = %d", code)
	}
	_, out = e.call("GET", "/api/library", nil)
	if len(out["entries"].([]any)) != 1 {
		t.Fatal("deleted entry still listed")
	}
}

func TestDeleteWorksWhenQBittorrentIsDown(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	tt := e.seedDone("Other", "clip", map[string]int{"clip.mp4": 5})
	_ = tt
	e.app.qb = qbt.New("http://127.0.0.1:1", "u", "p")
	_, out := e.call("GET", "/api/library", nil)
	id := out["entries"].([]any)[0].(map[string]any)["id"].(string)
	code, res := e.call("DELETE", "/api/library/"+id+"?confirm=delete", nil)
	if code != 200 || len(res["warnings"].([]any)) == 0 {
		t.Fatalf("expected success with a warning: %d %v", code, res)
	}
}

func TestStreamSupportsRangesAndRefusesOtherFiles(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	e.seedDone("Movies", "Film", map[string]int{"film.mp4": 1000, "notes.txt": 5})
	_, out := e.call("GET", "/api/library", nil)
	id := out["entries"].([]any)[0].(map[string]any)["id"].(string)

	req, _ := http.NewRequest("GET", e.srv.URL+"/api/library/"+id+"/stream?file=film.mp4", nil)
	req.Header.Set("Range", "bytes=10-19")
	resp, err := e.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 206 || len(body) != 10 || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("range: %d len=%d type=%s", resp.StatusCode, len(body), resp.Header.Get("Content-Type"))
	}
	for _, f := range []string{"notes.txt", "../Film/film.mp4/../../x", "missing.mp4", ""} {
		code, _ := e.raw("GET", "/api/library/"+id+"/stream?file="+url.QueryEscape(f), nil, "")
		if code == 200 || code == 206 {
			t.Errorf("streamed %q", f)
		}
	}
}

func TestStaticAppShell(t *testing.T) {
	e := newEnv(t, nil)
	resp, err := http.Get(e.srv.URL + "/some/deep/link")
	if err != nil || resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("app shell: %v %v", resp, err)
	}
	if r2, _ := http.Get(e.srv.URL + "/missing.js"); r2.StatusCode != 404 {
		t.Fatal("missing asset should 404")
	}
	if r3, _ := http.Get(e.srv.URL + "/api/nothing"); r3.StatusCode != 404 {
		t.Fatal("unknown api route should 404")
	}
}

func TestApplyQBTPushesSecuritySettings(t *testing.T) {
	e := newEnv(t, nil)
	if err := e.app.applyQBT(t.Context()); err != nil {
		t.Fatal(err)
	}
	p := e.qb.Prefs
	if p["autorun_enabled"] != false || p["current_network_interface"] != "tun0" || p["upnp"] != false {
		t.Fatalf("prefs: %v", p)
	}
	if p["max_ratio_enabled"] != true || p["max_ratio"] != float64(0) || p["max_seeding_time_enabled"] != true ||
		p["max_seeding_time"] != float64(0) || p["max_ratio_act"] != float64(0) {
		t.Fatalf("seeding isn't switched off: ratio=%v/%v time=%v/%v act=%v", p["max_ratio_enabled"], p["max_ratio"],
			p["max_seeding_time_enabled"], p["max_seeding_time"], p["max_ratio_act"])
	}
	if ex, _ := p["excluded_file_names"].(string); !strings.Contains(ex, "*.exe") || !strings.Contains(ex, "*.sh") {
		t.Fatalf("blocked extensions not pushed: %q", ex)
	}
	for _, c := range []string{"Movies", "TV", "Other"} {
		if !strings.HasSuffix(e.qb.Cats[c], "library/"+c) {
			t.Fatalf("category %s: %q", c, e.qb.Cats[c])
		}
	}
}

func TestFinishedDownloadsAreVirusScanned(t *testing.T) {
	scanDir := t.TempDir()
	e := newEnv(t, func(c *config.Config) { c.ScanEnabled, c.ScanDir = true, scanDir })
	e.login()
	e.seedDone("Movies", "A.Film", map[string]int{"film.mkv": 10, "readme.txt": 5})
	evil := filepath.Join(e.media, "library", "Movies", "A.Film", "codec.zip")
	if err := os.WriteFile(evil, []byte("EVIL"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.seedDone("Other", "Not.Downloaded.By.Slynk", nil) // a torrent with no files yet: nothing to queue
	_ = os.RemoveAll(filepath.Join(e.media, "library", "Other", "Not.Downloaded.By.Slynk"))

	scanOf := func() map[string]any {
		_, out := e.call("GET", "/api/library", nil)
		for _, x := range out["entries"].([]any) {
			if m := x.(map[string]any); m["name"] == "A.Film" {
				s, _ := m["scan"].(map[string]any)
				return s
			}
		}
		t.Fatal("entry not listed")
		return nil
	}
	if s := scanOf(); s != nil {
		t.Fatalf("scan state before anything was queued: %v", s)
	}

	done := map[string]bool{}
	tors, _ := e.app.qb.Torrents(t.Context())
	e.app.queueScans(tors, done)
	if s := scanOf(); s["state"] != "offline" {
		t.Fatalf("queued with no scanner running should say offline, got %v", s)
	}
	queued, _ := filepath.Glob(filepath.Join(scanDir, "queue", "*.json"))
	if len(queued) != 1 {
		t.Fatalf("queue = %v, want exactly one request", queued)
	}
	e.app.queueScans(tors, done)
	if again, _ := filepath.Glob(filepath.Join(scanDir, "queue", "*.json")); len(again) != 1 {
		t.Fatal("the same download was queued twice")
	}

	// Run the real scanner with a stand-in for ClamAV that flags files containing "EVIL".
	db := t.TempDir()
	w := &scan.Worker{Dir: scan.Dir(scanDir), MediaDir: e.media, DBDir: db,
		Run: func(_ context.Context, name string, args ...string) ([]byte, int, error) {
			if name == "freshclam" {
				_ = os.WriteFile(filepath.Join(db, "main.cvd"), nil, 0o644)
				_ = os.WriteFile(filepath.Join(db, "daily.cvd"), nil, 0o644)
				return nil, 0, nil
			}
			list, _ := os.ReadFile(strings.TrimPrefix(args[len(args)-1], "--file-list="))
			var out string
			for _, p := range strings.Fields(string(list)) {
				if b, _ := os.ReadFile(p); string(b) == "EVIL" {
					out += p + ": Eicar-Test-Signature FOUND\n"
				}
			}
			if out != "" {
				return []byte(out), 1, nil
			}
			return nil, 0, nil
		}}
	w.Once(t.Context())

	s := scanOf()
	threats, _ := s["threats"].([]any)
	if s["state"] != "infected" || len(threats) != 1 || threats[0].(map[string]any)["file"] != "codec.zip" {
		t.Fatalf("scan = %v", s)
	}
	if _, err := os.Stat(evil); !os.IsNotExist(err) {
		t.Fatal("the infected file is still in the library")
	}

	// Deleting the download also removes its result and its quarantine folder.
	_, out := e.call("GET", "/api/library", nil)
	id := out["entries"].([]any)[0].(map[string]any)["id"].(string)
	if code, _ := e.call("DELETE", "/api/library/"+id+"?confirm=delete", nil); code != 200 {
		t.Fatalf("delete = %d", code)
	}
	if st, _ := scan.Dir(scanDir).State(id); st != "" {
		t.Fatalf("scan result kept after delete: %q", st)
	}
	if q, _ := os.ReadDir(filepath.Join(e.media, "quarantine")); len(q) != 0 {
		t.Fatalf("quarantine not emptied: %v", q)
	}
}

func TestFinishedTorrentsNeverSeed(t *testing.T) {
	e := newEnv(t, nil)
	for i, st := range []string{"uploading", "stalledUP", "forcedUP", "queuedUP"} {
		e.qb.Seed(qbt.Torrent{Hash: strings.Repeat(string(rune('a'+i)), 40), State: st, Progress: 1, Size: 10})
	}
	e.qb.Seed(qbt.Torrent{Hash: strings.Repeat("9", 40), State: "downloading", Progress: 0.4, Size: 10})
	tors, _ := e.app.qb.Torrents(t.Context())
	e.app.stopFinished(t.Context(), tors)
	for i := range 4 {
		if tt, _ := e.qb.Get(strings.Repeat(string(rune('a'+i)), 40)); !strings.HasPrefix(tt.State, "stopped") && !strings.HasPrefix(tt.State, "paused") {
			t.Errorf("finished torrent still sharing: %s", tt.State)
		}
	}
	if tt, _ := e.qb.Get(strings.Repeat("9", 40)); tt.State != "downloading" {
		t.Errorf("a running download was stopped: %s", tt.State)
	}
}
