package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sessions are stateless: a signed cookie holding an expiry and a random id.
// The CSRF token is derived from the same id, so it needs no storage either.
type Sessions struct {
	secret []byte
	ttl    time.Duration
	secure bool
	now    func() time.Time

	mu      sync.Mutex
	revoked map[string]time.Time // id -> expiry, filled on logout
}

// CookieName is the session cookie's name.
const CookieName = "slynk_session"

// NewSessions creates a manager. An empty secret generates a random one (sessions then end on restart).
func NewSessions(secret string, ttl time.Duration, secure bool) *Sessions {
	key := []byte(secret)
	if len(key) < 16 {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
	}
	return &Sessions{secret: key, ttl: ttl, secure: secure, now: time.Now, revoked: map[string]time.Time{}}
}

func (s *Sessions) mac(kind, data string) string {
	h := hmac.New(sha256.New, s.secret)
	h.Write([]byte(kind + "|" + data))
	return b64.EncodeToString(h.Sum(nil))
}

// Start issues a new session cookie and returns the CSRF token that goes with it.
func (s *Sessions) Start(w http.ResponseWriter) string {
	idb := make([]byte, 18)
	_, _ = rand.Read(idb)
	id := b64.EncodeToString(idb)
	exp := s.now().Add(s.ttl)
	payload := strconv.FormatInt(exp.Unix(), 10) + "." + id
	http.SetCookie(w, s.cookie(payload+"."+s.mac("s", payload), exp))
	return s.mac("c", id)
}

// Check validates the request's session cookie. It returns the CSRF token for that session.
func (s *Sessions) Check(r *http.Request) (csrf string, ok bool) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return "", false
	}
	id, ok := s.parse(c.Value)
	if !ok {
		return "", false
	}
	return s.mac("c", id), true
}

func (s *Sessions) parse(v string) (id string, ok bool) {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return "", false
	}
	payload := parts[0] + "." + parts[1]
	if subtle.ConstantTimeCompare([]byte(parts[2]), []byte(s.mac("s", payload))) != 1 {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || s.now().Unix() > exp {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, gone := s.revoked[parts[1]]; gone {
		return "", false
	}
	return parts[1], true
}

// CSRFValid compares a presented token with the session's expected one.
func CSRFValid(expected, got string) bool {
	return expected != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(got)) == 1
}

// End clears the cookie and revokes the session id until it would have expired anyway.
func (s *Sessions) End(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		if id, ok := s.parse(c.Value); ok {
			s.mu.Lock()
			now := s.now()
			for k, exp := range s.revoked {
				if exp.Before(now) {
					delete(s.revoked, k)
				}
			}
			s.revoked[id] = now.Add(s.ttl)
			s.mu.Unlock()
		}
	}
	http.SetCookie(w, s.cookie("", time.Unix(0, 0)))
}

func (s *Sessions) cookie(value string, exp time.Time) *http.Cookie {
	c := &http.Cookie{Name: CookieName, Value: value, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode, Expires: exp}
	if value == "" {
		c.MaxAge = -1
	}
	return c
}
