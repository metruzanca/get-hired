package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"
)

//go:embed login.html
var loginHTML string

var loginTemplate = template.Must(template.New("login").Parse(loginHTML))

const (
	sessionCookieName = "gh_session"
	sessionDuration   = 30 * 24 * time.Hour
)

type loginPageData struct {
	StyleHref string
	Error     string
}

type authGate struct {
	username  string
	password  string
	secret    []byte
	styleHref string
}

func newAuthGate(username, password, styleHref string) *authGate {
	sum := sha256.Sum256([]byte("get-hired-session\x00" + username + "\x00" + password))
	return &authGate{
		username:  username,
		password:  password,
		secret:    sum[:],
		styleHref: styleHref,
	}
}

func (a *authGate) sign(payload string) string {
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *authGate) newSession(now time.Time) string {
	payload := a.username + "|" + strconv.FormatInt(now.Unix(), 10)
	encoded := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return encoded + "." + a.sign(payload)
}

func (a *authGate) validSession(value string, now time.Time) bool {
	encoded, sig, ok := strings.Cut(value, ".")
	if !ok || encoded == "" || sig == "" {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, a.secret)
	mac.Write(payload)
	if !hmac.Equal(gotSig, mac.Sum(nil)) {
		return false
	}
	user, ts, ok := strings.Cut(string(payload), "|")
	if !ok || user != a.username {
		return false
	}
	issued, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	age := now.Sub(time.Unix(issued, 0))
	return age >= 0 && age <= sessionDuration
}

func (a *authGate) authenticated(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return false
	}
	return a.validSession(cookie.Value, time.Now())
}

func (a *authGate) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		switch path {
		case "/login":
			if r.Method == http.MethodPost {
				a.login(w, r)
				return
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		case "/logout":
			a.clearSession(w, r)
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}

		if path == "/mcp" {
			// The MCP endpoint authenticates every request with its own bearer
			// token. Browser session cookies must not authorize it.
			next.ServeHTTP(w, r)
			return
		}
		if publicAsset(path) {
			next.ServeHTTP(w, r)
			return
		}
		if a.authenticated(r) {
			next.ServeHTTP(w, r)
			return
		}

		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && path == "/" {
			a.renderLogin(w, http.StatusOK, "")
			return
		}
		if strings.HasPrefix(path, "/_gothic/rpc/") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
}

func (a *authGate) login(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		a.renderLogin(w, http.StatusBadRequest, "Could not read the form.")
		return
	}
	userOK := subtle.ConstantTimeCompare([]byte(r.PostForm.Get("username")), []byte(a.username)) == 1
	passOK := subtle.ConstantTimeCompare([]byte(r.PostForm.Get("password")), []byte(a.password)) == 1
	if !userOK || !passOK {
		a.renderLogin(w, http.StatusUnauthorized, "Wrong username or password.")
		return
	}
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    a.newSession(time.Now()),
		Path:     "/",
		MaxAge:   int(sessionDuration.Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *authGate) clearSession(w http.ResponseWriter, r *http.Request) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *authGate) renderLogin(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.WriteHeader(status)
	_ = loginTemplate.Execute(w, loginPageData{StyleHref: a.styleHref, Error: message})
}

func publicAsset(path string) bool {
	switch path {
	case "/style.css", "/favicon.svg":
		return true
	}
	if strings.HasPrefix(path, "/_gothic/rpc/") {
		return false
	}
	return strings.HasPrefix(path, "/_gothic/")
}
