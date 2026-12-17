package app

import (
	"bytes"
	"errors"
	"net"
	"net/url"
	"strings"
)

const maxLinks = 20

// ParseLinks splits pasted text into valid magnet / .torrent URLs or explains what is wrong.
func ParseLinks(raw string) ([]string, error) {
	var out []string
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == '\r' || r == ' ' || r == '\t' }) {
		if len(line) > 4096 {
			return nil, errors.New("that link is too long to be a magnet or torrent link")
		}
		if err := validLink(line); err != nil {
			return nil, err
		}
		out = append(out, line)
		if len(out) > maxLinks {
			return nil, errors.New("please add up to 20 links at a time")
		}
	}
	if len(out) == 0 {
		return nil, errors.New("paste a magnet link or a link to a .torrent file")
	}
	return out, nil
}

func validLink(s string) error {
	u, err := url.Parse(s)
	if err != nil {
		return errors.New("that doesn't look like a magnet or torrent link")
	}
	switch strings.ToLower(u.Scheme) {
	case "magnet":
		xt := u.Query()["xt"]
		for _, v := range xt {
			if strings.HasPrefix(strings.ToLower(v), "urn:btih:") || strings.HasPrefix(strings.ToLower(v), "urn:btmh:") {
				return nil
			}
		}
		return errors.New("that magnet link has no torrent hash (xt=urn:btih:…)")
	case "http", "https":
		host := strings.ToLower(u.Hostname())
		if host == "" || u.User != nil {
			return errors.New("that doesn't look like a link to a .torrent file")
		}
		if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") && net.ParseIP(host) == nil {
			return errors.New("links to this machine or local network aren't allowed")
		}
		if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsLinkLocalMulticast()) {
			return errors.New("links to this machine or local network aren't allowed")
		}
		return nil
	}
	return errors.New("use a magnet link or an http(s) link to a .torrent file")
}

// LooksLikeTorrent checks that data is a bencoded dictionary with an info section.
func LooksLikeTorrent(data []byte) bool {
	return len(data) > 20 && data[0] == 'd' && bytes.Contains(data[:min(len(data), 1<<20)], []byte("4:info"))
}
