package app

import "testing"

func TestParseLinks(t *testing.T) {
	good := []string{
		"magnet:?xt=urn:btih:c12fe1c06bba254a9dc9f519b335aa7c1367a88a&dn=Big+Buck+Bunny",
		"https://example.org/files/linux.iso.torrent",
		"https://example.org/a.torrent\nmagnet:?xt=urn:btih:c12fe1c06bba254a9dc9f519b335aa7c1367a88a",
	}
	for _, g := range good {
		if _, err := ParseLinks(g); err != nil {
			t.Errorf("rejected %q: %v", g, err)
		}
	}
	bad := []string{
		"", "   ", "hello", "ftp://example.org/a.torrent", "file:///etc/passwd", "javascript:alert(1)",
		"magnet:?dn=nohash", "http://localhost/a.torrent", "http://127.0.0.1:8080/a.torrent",
		"http://192.168.1.1/a.torrent", "http://10.0.0.5/a", "http://169.254.169.254/latest", "http://printer.local/a",
		"http://jellyfin/a.torrent", "http://user:pw@example.org/a.torrent", "http://[::1]/a",
	}
	for _, b := range bad {
		if _, err := ParseLinks(b); err == nil {
			t.Errorf("accepted %q", b)
		}
	}
}

func TestLooksLikeTorrent(t *testing.T) {
	if !LooksLikeTorrent([]byte("d8:announce20:http://t.example/ann4:infod6:lengthi1e4:name1:aee")) {
		t.Fatal("real-looking torrent rejected")
	}
	for _, b := range []string{"", "MZ\x90\x00 not a torrent at all......", "<html>nope nope nope nope nope</html>"} {
		if LooksLikeTorrent([]byte(b)) {
			t.Fatalf("accepted %q", b)
		}
	}
}
