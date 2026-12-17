package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaultsAndRequired(t *testing.T) {
	_, err := LoadFrom(env(nil))
	if err == nil || !strings.Contains(err.Error(), "SLYNK_PASSWORD_HASH") || !strings.Contains(err.Error(), "SLYNK_QBT_PASSWORD") {
		t.Fatalf("expected missing-secret errors, got %v", err)
	}
	c, err := LoadFrom(env(map[string]string{"SLYNK_PASSWORD_HASH": "h", "SLYNK_QBT_PASSWORD": "q", "SLYNK_GLUETUN_API_KEY": "g"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.DiskWarnBytes != 30<<30 || c.DiskMinBytes != 15<<30 || c.MaxConnections != 100 || c.Listen != ":8443" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if len(c.Categories) != 3 || c.Categories[0].Name != "Movies" {
		t.Fatalf("categories: %+v", c.Categories)
	}
}

func TestOverridesAndBadValues(t *testing.T) {
	base := map[string]string{"SLYNK_PASSWORD_HASH": "h", "SLYNK_QBT_PASSWORD": "q", "SLYNK_GLUETUN_API_KEY": "g"}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range base {
			m[a] = b
		}
		m[k] = v
		return m
	}
	c, err := LoadFrom(env(with("SLYNK_BLOCKED_EXTENSIONS", ".EXE, *.bat ,, sh")))
	if err != nil || strings.Join(c.BlockedExtensions, ",") != "exe,bat,sh" {
		t.Fatalf("blocked ext: %v %v", c.BlockedExtensions, err)
	}
	if _, err := LoadFrom(env(with("SLYNK_MAX_CONNECTIONS", "lots"))); err == nil {
		t.Fatal("bad number accepted")
	}
	if _, err := LoadFrom(env(with("SLYNK_COOKIE_SECURE", "maybe"))); err == nil {
		t.Fatal("bad bool accepted")
	}
	if c, err := LoadFrom(env(with("SLYNK_PLAYER", "FireTV"))); err != nil || c.Player != "firetv" {
		t.Fatalf("player: %v %v", c, err)
	}
	if _, err := LoadFrom(env(with("SLYNK_PLAYER", "roku"))); err == nil {
		t.Fatal("unknown player accepted")
	}
	m := with("SLYNK_DISK_MIN_GB", "50")
	if _, err := LoadFrom(env(m)); err == nil {
		t.Fatal("min > warn accepted")
	}
}
