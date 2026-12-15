package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/cathedral"
	"github.com/metruzanca/cathedral/gothicest"
	mcpserver "github.com/metruzanca/get-hired/internal/mcp"
	"github.com/metruzanca/gothic"
)

func testGate() (*authGate, http.Handler) {
	gate := newAuthGate("metru", "secret", "/style.css")
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return gate, gate.middleware(next)
}

func TestAuthGateLoginFlow(t *testing.T) {
	gate, handler := testGate()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("login page status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Sign in") {
		t.Fatal("login page did not render")
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/backlog", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("protected page = %d %q, want 303 /", rec.Code, rec.Header().Get("Location"))
	}

	form := url.Values{"username": {"metru"}, "password": {"wrong"}}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", rec.Code)
	}

	form.Set("password", "secret")
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("login status = %d %q, want 303 /", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("login did not set a cookie")
	}
	var session *http.Cookie
	for _, cookie := range cookies {
		if cookie.Name == sessionCookieName {
			session = cookie
		}
	}
	if session == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v", session)
	}
	if !gate.validSession(session.Value, time.Now()) {
		t.Fatal("issued session is not valid")
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("authenticated board status = %d, want 204", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/_gothic/rpc/Snapshot", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated rpc status = %d, want 401", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/style.css", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("public asset status = %d, want 204", rec.Code)
	}
}

func TestAuthGateLogoutAndExpiry(t *testing.T) {
	gate, handler := testGate()

	session := gate.newSession(time.Now().Add(-sessionDuration - time.Minute))
	if gate.validSession(session, time.Now()) {
		t.Fatal("expired session is still valid")
	}

	form := url.Values{"username": {"metru"}, "password": {"secret"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	sessionCookie := rec.Result().Cookies()[0]

	req = httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("logout status = %d, want 303", rec.Code)
	}
	cleared := rec.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Fatalf("logout cookies = %+v", cleared)
	}
}

func TestAuthGateSecureCookieOnTLS(t *testing.T) {
	_, handler := testGate()
	form := url.Values{"username": {"metru"}, "password": {"secret"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-Proto", "https")
	handler.ServeHTTP(rec, req)
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure {
		t.Fatalf("cookie should be Secure behind HTTPS: %+v", cookies)
	}
}

func TestAuthGateLeavesMCPToBearerAuth(t *testing.T) {
	a, _ := testApplication(t)
	s := cathedral.NewServer()
	s.Use(newAuthGate("metru", "secret", "/style.css").middleware)
	s.Handle("/mcp", mcpserver.NewHandler(a, "mcp-secret"))

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated MCP status = %d, want 401 (not a login redirect)", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "" {
		t.Fatalf("MCP request redirected to %q", got)
	}

	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer mcp-secret")
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("authenticated MCP GET status = %d, want 405", rec.Code)
	}
}

func TestAuthGateServerRendersLoginAtRoot(t *testing.T) {
	a, _ := testApplication(t)
	s := cathedral.NewServer(cathedral.WithHealth(cathedral.HealthPath))
	s.Use(newAuthGate("metru", "secret", "/style.css").middleware)
	RegisterProcedures(s, procedures{app: a})
	s.Asset("/style.css", styleCSS)
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(a, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, s)

	if res := ts.Get("/healthz"); res.StatusCode != http.StatusOK {
		t.Fatalf("healthz = %d, want 200", res.StatusCode)
	}

	body := ts.Body(ts.Get("/"))
	if !strings.Contains(body, "Sign in") {
		t.Fatal("root did not render the login page")
	}
	if strings.Contains(body, "Sync now") {
		t.Fatal("root rendered the board before authentication")
	}

	form := url.Values{"username": {"metru"}, "password": {"secret"}}
	res, err := ts.Client().PostForm(ts.URL+"/login", form)
	if err != nil {
		t.Fatal(err)
	}
	body = ts.Body(res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Sync now") {
		t.Fatalf("login did not reach the board: status %d", res.StatusCode)
	}

	res = ts.Get("/logout")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("logout status = %d", res.StatusCode)
	}
	body = ts.Body(ts.Get("/"))
	if !strings.Contains(body, "Sign in") {
		t.Fatal("root did not return to the login page after logout")
	}
}
