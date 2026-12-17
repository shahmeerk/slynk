// Package config loads Slynk's settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds every setting the panel needs. Secrets come only from the environment.
type Config struct {
	Listen        string
	PasswordHash  string
	SessionSecret string
	CookieSecure  bool
	SessionTTL    time.Duration

	MediaDir   string
	DataDir    string
	Categories []Category

	QBTURL      string
	QBTUser     string
	QBTPassword string

	GluetunURL    string
	GluetunAPIKey string
	VPNInterface  string
	VPNTimeout    time.Duration

	JellyfinURL       string
	JellyfinAPIKey    string
	JellyfinPublicURL string
	Player            string // what the owner watches on, for playback advice: see quality.Players

	ScanEnabled bool   // queue finished downloads for the virus scanner
	ScanDir     string // folder shared with the scanner container

	DiskWarnBytes int64
	DiskMinBytes  int64

	MaxConnections     int
	DownloadLimitKiB   int
	UploadLimitKiB     int
	MaxActiveDownloads int
	BlockedExtensions  []string

	LogLevel string
}

// Category is a user-facing download category and the library folder it maps to.
type Category struct {
	Name string // e.g. "Movies"
	Dir  string // folder under <media>/library, e.g. "Movies"
}

// DefaultBlockedExtensions are skipped by qBittorrent and flagged in the library.
var DefaultBlockedExtensions = []string{
	"exe", "bat", "cmd", "scr", "msi", "js", "vbs", "lnk", "ps1", "sh", "apk", "dmg", "jar", "com", "pif", "hta", "reg",
}

const gib = int64(1) << 30

// Load reads configuration from the process environment.
func Load() (*Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom reads configuration from get (useful in tests).
func LoadFrom(get func(string) string) (*Config, error) {
	str := func(key, def string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return def
	}
	var errs []error
	num := func(key string, def int) int {
		v := strings.TrimSpace(get(key))
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Errorf("%s must be a non-negative whole number", key))
			return def
		}
		return n
	}
	boolean := func(key string, def bool) bool {
		v := strings.ToLower(strings.TrimSpace(get(key)))
		switch v {
		case "":
			return def
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
		errs = append(errs, fmt.Errorf("%s must be true or false", key))
		return def
	}

	c := &Config{
		Listen:        str("SLYNK_LISTEN", ":8443"),
		PasswordHash:  str("SLYNK_PASSWORD_HASH", ""),
		SessionSecret: str("SLYNK_SESSION_SECRET", ""),
		CookieSecure:  boolean("SLYNK_COOKIE_SECURE", false),
		SessionTTL:    time.Duration(num("SLYNK_SESSION_HOURS", 24*7)) * time.Hour,

		MediaDir: str("SLYNK_MEDIA_DIR", "/media"),
		DataDir:  str("SLYNK_DATA_DIR", "/data"),
		Categories: []Category{
			{Name: "Movies", Dir: "Movies"},
			{Name: "TV", Dir: "TV"},
			{Name: "Other", Dir: "Other"},
		},

		QBTURL:      strings.TrimRight(str("SLYNK_QBT_URL", "http://gluetun:8080"), "/"),
		QBTUser:     str("SLYNK_QBT_USER", "slynk"),
		QBTPassword: str("SLYNK_QBT_PASSWORD", ""),

		GluetunURL:    strings.TrimRight(str("SLYNK_GLUETUN_URL", "http://gluetun:8000"), "/"),
		GluetunAPIKey: str("SLYNK_GLUETUN_API_KEY", ""),
		VPNInterface:  str("SLYNK_VPN_INTERFACE", "tun0"),
		VPNTimeout:    time.Duration(num("SLYNK_VPN_TIMEOUT_SECONDS", 90)) * time.Second,

		JellyfinURL:       strings.TrimRight(str("SLYNK_JELLYFIN_URL", "http://jellyfin:8096"), "/"),
		JellyfinAPIKey:    str("SLYNK_JELLYFIN_API_KEY", ""),
		JellyfinPublicURL: strings.TrimRight(str("SLYNK_JELLYFIN_PUBLIC_URL", ""), "/"),
		Player:            strings.ToLower(str("SLYNK_PLAYER", "generic")),

		ScanEnabled: boolean("SLYNK_SCAN", false),
		ScanDir:     str("SLYNK_SCAN_DIR", "/scan"),

		DiskWarnBytes: int64(num("SLYNK_DISK_WARN_GB", 30)) * gib,
		DiskMinBytes:  int64(num("SLYNK_DISK_MIN_GB", 15)) * gib,

		MaxConnections:     num("SLYNK_MAX_CONNECTIONS", 100),
		DownloadLimitKiB:   num("SLYNK_DOWNLOAD_LIMIT_KIB", 0),
		UploadLimitKiB:     num("SLYNK_UPLOAD_LIMIT_KIB", 0),
		MaxActiveDownloads: num("SLYNK_MAX_ACTIVE_DOWNLOADS", 3),
		BlockedExtensions:  DefaultBlockedExtensions,
		LogLevel:           str("SLYNK_LOG_LEVEL", "info"),
	}
	if v := strings.TrimSpace(get("SLYNK_BLOCKED_EXTENSIONS")); v != "" {
		c.BlockedExtensions = nil
		for _, e := range strings.Split(v, ",") {
			if e = strings.ToLower(strings.TrimLeft(strings.TrimSpace(e), ".*")); e != "" {
				c.BlockedExtensions = append(c.BlockedExtensions, e)
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return c, c.Validate()
}

// Validate checks that the settings the panel cannot run without are present.
func (c *Config) Validate() error {
	var errs []error
	if c.PasswordHash == "" {
		errs = append(errs, errors.New("SLYNK_PASSWORD_HASH is not set (create one with: slynk hashpw)"))
	}
	if c.QBTPassword == "" {
		errs = append(errs, errors.New("SLYNK_QBT_PASSWORD is not set"))
	}
	if c.GluetunAPIKey == "" {
		errs = append(errs, errors.New("SLYNK_GLUETUN_API_KEY is not set"))
	}
	if c.Player != "generic" && c.Player != "firetv" {
		errs = append(errs, errors.New("SLYNK_PLAYER must be generic or firetv"))
	}
	if c.DiskMinBytes > c.DiskWarnBytes {
		errs = append(errs, errors.New("SLYNK_DISK_MIN_GB must not be larger than SLYNK_DISK_WARN_GB"))
	}
	return errors.Join(errs...)
}
