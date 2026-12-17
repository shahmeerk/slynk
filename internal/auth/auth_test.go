package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPasswordRoundTrip(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(h, "$ ") {
		t.Fatalf("hash must be safe for .env files, got %q", h)
	}
	if !ValidHash(h) || !VerifyPassword(h, "correct horse") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(h, "wrong horse") || VerifyPassword(h, "") {
		t.Fatal("wrong password accepted")
	}
}

func TestPasswordRules(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	for _, bad := range []string{"", "abc", "argon2id.1.1.1.x.y", "argon2id.99999999999.2.1.AAAAAAAAAAAAAAAA.AAAAAAAAAAAAAAAAAAAAAAAA"} {
		if ValidHash(bad) || VerifyPassword(bad, "x") {
			t.Fatalf("malformed hash %q accepted", bad)
		}
	}
}

func sessionRequest(t *testing.T, s *Sessions) (*http.Request, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	csrf := s.Start(rec)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	return req, csrf
}

func TestSessionLifecycle(t *testing.T) {
	s := NewSessions("0123456789abcdef-secret", time.Hour, false)
	req, csrf := sessionRequest(t, s)
	got, ok := s.Check(req)
	if !ok || got != csrf || csrf == "" {
		t.Fatalf("session not accepted: ok=%v csrf match=%v", ok, got == csrf)
	}
	if !CSRFValid(got, csrf) || CSRFValid(got, "nope") || CSRFValid("", "") {
		t.Fatal("csrf comparison wrong")
	}

	// logout revokes
	rec := httptest.NewRecorder()
	s.End(rec, req)
	if _, ok := s.Check(req); ok {
		t.Fatal("revoked session still valid")
	}
}

func TestSessionTamperingAndExpiry(t *testing.T) {
	s := NewSessions("0123456789abcdef-secret", time.Hour, true)
	req, _ := sessionRequest(t, s)
	c, _ := req.Cookie(CookieName)

	bad := httptest.NewRequest(http.MethodGet, "/", nil)
	bad.AddCookie(&http.Cookie{Name: CookieName, Value: c.Value + "x"})
	if _, ok := s.Check(bad); ok {
		t.Fatal("tampered cookie accepted")
	}
	other := NewSessions("a-completely-different-secret", time.Hour, true)
	if _, ok := other.Check(req); ok {
		t.Fatal("cookie from another secret accepted")
	}
	s.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, ok := s.Check(req); ok {
		t.Fatal("expired session accepted")
	}
	if _, ok := s.Check(httptest.NewRequest(http.MethodGet, "/", nil)); ok {
		t.Fatal("no cookie accepted")
	}
}

func TestCookieFlags(t *testing.T) {
	rec := httptest.NewRecorder()
	NewSessions("", time.Hour, true).Start(rec)
	c := rec.Result().Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie flags weak: %+v", c)
	}
}

func TestLimiter(t *testing.T) {
	now := time.Now()
	l := NewLimiter(3, time.Minute)
	l.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("blocked too early at %d", i)
		}
		l.Fail("a")
	}
	if ok, wait := l.Allow("a"); ok || wait <= 0 {
		t.Fatal("not blocked after limit")
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("other key blocked")
	}
	now = now.Add(2 * time.Minute)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("still blocked after window")
	}
	l.Fail("a")
	l.Reset("a")
	if len(l.fails) != 0 {
		t.Fatal("reset left state behind")
	}
}
