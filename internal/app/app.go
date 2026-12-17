// Package app is the Slynk panel: HTTP API, background supervision and wiring.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"slynk/internal/auth"
	"slynk/internal/config"
	"slynk/internal/gluetun"
	"slynk/internal/jellyfin"
	"slynk/internal/media"
	"slynk/internal/qbt"
	"slynk/internal/quality"
	"slynk/internal/scan"
	"slynk/internal/vpn"
	"slynk/web"
)

// Version is set at build time.
var Version = "dev"

// App wires the panel together.
type App struct {
	cfg  *config.Config
	qb   *qbt.Client
	gl   *gluetun.Client
	jf   *jellyfin.Client
	vpn  *vpn.Controller
	lib  *media.Library
	sess *auth.Sessions
	lim  *auth.Limiter
	sc   stateCache

	diskPaused atomic.Int64

	itemsMu sync.Mutex
	items   []jellyfin.Item
	itemsAt time.Time

	qualityMu sync.Mutex
	quality   map[string]*quality.Report

	scans scan.Dir // "" when virus scanning is off

	static *web.Static
}

// New builds an App from configuration.
func New(cfg *config.Config) *App {
	a := &App{
		cfg:    cfg,
		qb:     qbt.New(cfg.QBTURL, cfg.QBTUser, cfg.QBTPassword),
		gl:     gluetun.New(cfg.GluetunURL, cfg.GluetunAPIKey),
		jf:     jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey),
		lib:    media.New(cfg.MediaDir, cfg.Categories, cfg.BlockedExtensions),
		sess:   auth.NewSessions(cfg.SessionSecret, cfg.SessionTTL, cfg.CookieSecure),
		lim:    auth.NewLimiter(5, 15*time.Minute),
		static: web.NewStatic(),
	}
	a.vpn = vpn.New(a.gl, a.qb, cfg.DataDir, cfg.VPNTimeout, a.rebind)
	if cfg.ScanEnabled {
		d := scan.Dir(cfg.ScanDir)
		if err := d.Init(); err != nil {
			slog.Error("virus scanning is off: the scan folder can't be used", "dir", cfg.ScanDir, "err", err)
		} else {
			a.scans = d
		}
	}
	return a
}

// Handler returns the HTTP handler for the whole panel.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /api/login", a.handleLogin)
	mux.HandleFunc("GET /api/session", a.handleSession)
	mux.HandleFunc("POST /api/logout", a.authed(a.handleLogout))

	mux.HandleFunc("GET /api/state", a.authed(a.handleState))
	mux.HandleFunc("POST /api/torrents", a.authed(a.handleAdd))
	mux.HandleFunc("POST /api/torrents/{hash}/pause", a.authed(a.handlePause))
	mux.HandleFunc("POST /api/torrents/{hash}/resume", a.authed(a.handleResume))
	mux.HandleFunc("DELETE /api/torrents/{hash}", a.authed(a.handleRemove))
	mux.HandleFunc("POST /api/vpn", a.authed(a.handleVPN))

	mux.HandleFunc("GET /api/library", a.authed(a.handleLibrary))
	mux.HandleFunc("DELETE /api/library/{id}", a.authed(a.handleDeleteEntry))
	mux.HandleFunc("GET /api/library/{id}/stream", a.authed(a.handleStream))
	mux.HandleFunc("GET /api/poster/{id}", a.authed(a.handlePoster))
	mux.HandleFunc("POST /api/jellyfin/refresh", a.authed(a.handleRefresh))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { writeErr(w, http.StatusNotFound, "Unknown API route.") })
	mux.Handle("/", a.static)
	return a.recoverer(a.logging(a.secure(mux)))
}

// Run starts background supervision until ctx ends.
func (a *App) Run(ctx context.Context) {
	go a.applyLoop(ctx)
	go a.superviseLoop(ctx)
}

// --- middleware ---

func (a *App) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; media-src 'self'; font-src 'self'; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(c int)           { s.code = c; s.ResponseWriter.WriteHeader(c) }
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (a *App) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		sw := &statusWriter{ResponseWriter: w, code: 200}
		start := time.Now()
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/state" || sw.code >= 500 {
			slog.Info("request", "method", r.Method, "path", r.URL.Path, "status", sw.code, "ms", time.Since(start).Milliseconds())
		}
	})
}

func (a *App) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				slog.Error("panic", "err", v, "stack", string(debug.Stack()))
				writeErr(w, http.StatusInternalServerError, "Something went wrong on our side.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// authed wraps a handler: it needs a valid session, and for changes a matching CSRF token and origin.
func (a *App) authed(h func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		csrf, ok := a.sess.Check(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !sameOrigin(r) || !auth.CSRFValid(csrf, r.Header.Get("X-CSRF-Token")) {
				writeErr(w, http.StatusForbidden, "That request was blocked for your safety. Reload the page and try again.")
				return
			}
		}
		h(w, r)
	}
}

// sameOrigin rejects cross-site browser requests. Requests without an Origin header (scripts, curl) pass here
// but still need the session cookie and CSRF token.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "That request wasn't understood.")
		return false
	}
	return true
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func friendlyQBT(err error) string {
	if errors.Is(err, qbt.ErrUnreachable) {
		return "Can't reach qBittorrent. Check that it is running."
	}
	return err.Error()
}
