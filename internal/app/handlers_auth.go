package app

import (
	"fmt"
	"net/http"
	"time"

	"slynk/internal/auth"
)

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "That request was blocked for your safety.")
		return
	}
	ip := clientIP(r)
	if ok, wait := a.lim.Allow(ip); !ok {
		w.Header().Set("Retry-After", fmt.Sprint(int(wait.Seconds())+1))
		writeErr(w, http.StatusTooManyRequests, fmt.Sprintf("Too many tries. Wait %d minutes and try again.", int(wait.Minutes())+1))
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &body) {
		return
	}
	if !auth.VerifyPassword(a.cfg.PasswordHash, body.Password) {
		a.lim.Fail(ip)
		time.Sleep(300 * time.Millisecond) // blunt guessing a little more
		writeErr(w, http.StatusUnauthorized, "That password isn't right.")
		return
	}
	a.lim.Reset(ip)
	csrf := a.sess.Start(w)
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "csrf": csrf, "version": Version})
}

func (a *App) handleSession(w http.ResponseWriter, r *http.Request) {
	csrf, ok := a.sess.Check(r)
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": ok, "csrf": csrf, "version": Version})
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	a.sess.End(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
