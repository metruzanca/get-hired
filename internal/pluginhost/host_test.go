package pluginhost

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/pluginapi"
)

func TestCooldown(t *testing.T) {
	c := NewCooldown()
	c.Cool("https://example.com/a", time.Now().Add(50*time.Millisecond))
	if cooling, remaining := c.Cooling("https://example.com/b"); !cooling || remaining <= 0 {
		t.Fatal("expected the host to be cooling")
	}
	time.Sleep(70 * time.Millisecond)
	if cooling, _ := c.Cooling("https://example.com/c"); cooling {
		t.Fatal("expected the cooldown to expire")
	}
}

func TestHostMediatesAndCools(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if got := r.Header.Get("User-Agent"); got != UserAgent {
			t.Errorf("user agent = %q", got)
		}
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "slow down")
	}))
	defer srv.Close()

	cool := NewCooldown()
	host := NewHost(srv.Client(), cool, "test")
	resp, err := host.Do(context.Background(), pluginHTTPRequest(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if !resp.RateLimited || resp.Status != http.StatusTooManyRequests {
		t.Fatalf("response = %+v", resp)
	}
	if resp.RetryAfter < 50*time.Second {
		t.Fatalf("retry after = %s", resp.RetryAfter)
	}
	// The second call is refused locally.
	resp, err = host.Do(context.Background(), pluginHTTPRequest(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if !resp.RateLimited || requests != 1 {
		t.Fatalf("requests = %d, response = %+v", requests, resp)
	}
}

func TestHostOverridesUserAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	host := NewHost(srv.Client(), NewCooldown(), "test")
	req := pluginHTTPRequest(srv.URL)
	req.Headers = map[string]string{"User-Agent": "spoofed"}
	if _, err := host.Do(context.Background(), req); err != nil {
		t.Fatal(err)
	}
}

func TestHostUsesRequestedUserAgent(t *testing.T) {
	const want = "Mozilla/5.0 test browser"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != want {
			t.Errorf("user agent = %q, want %q", got, want)
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	host := NewHost(srv.Client(), NewCooldown(), "test")
	req := pluginHTTPRequest(srv.URL)
	req.UserAgent = want
	req.Headers = map[string]string{"User-Agent": "spoofed"}
	if _, err := host.Do(context.Background(), req); err != nil {
		t.Fatal(err)
	}
}

func TestHostSetting(t *testing.T) {
	host := NewHost(http.DefaultClient, NewCooldown(), "test")
	if got, err := host.Setting(context.Background(), "session"); err != nil || got != "" {
		t.Fatalf("unset setting = %q, %v", got, err)
	}
	host.SetSettingProvider(func(_ context.Context, key string) (string, error) {
		if key != "session" {
			t.Errorf("key = %q", key)
		}
		return "cookie", nil
	})
	if got, err := host.Setting(context.Background(), "session"); err != nil || got != "cookie" {
		t.Fatalf("setting = %q, %v", got, err)
	}
}

func TestRateLimitBackoff(t *testing.T) {
	resp := &http.Response{Header: http.Header{}}
	resp.Header.Set("Retry-After", "42")
	if got := RateLimitBackoff(resp); got != 42*time.Second {
		t.Fatalf("backoff = %s", got)
	}
	resp.Header.Del("Retry-After")
	resp.Header.Set("x-ratelimit-reset", "100")
	if got := RateLimitBackoff(resp); got != time.Minute {
		t.Fatalf("past reset should use the fallback, got %s", got)
	}
	if !IsRateLimited(&http.Response{StatusCode: 429, Header: http.Header{}}) {
		t.Fatal("429 should be a rate limit")
	}
	if IsRateLimited(&http.Response{StatusCode: 503, Header: http.Header{}}) {
		t.Fatal("a bare 503 should not be a rate limit")
	}
	if !IsRateLimited(&http.Response{StatusCode: 503, Header: http.Header{"Retry-After": []string{"5"}}}) {
		t.Fatal("503 with Retry-After should be a rate limit")
	}
}

func TestLoadSkipsNonExecutables(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	reg := Load(dir, http.DefaultClient, NewCooldown())
	defer reg.Close()
	if len(reg.Loaded()) != 0 {
		t.Fatalf("loaded = %+v", reg.Loaded())
	}
	if len(reg.Infos()) != 0 {
		t.Fatalf("infos = %+v", reg.Infos())
	}
}

func TestLoadMissingDirectory(t *testing.T) {
	reg := Load(filepath.Join(t.TempDir(), "nope"), http.DefaultClient, NewCooldown())
	defer reg.Close()
	if reg.DirError() == "" {
		t.Fatal("expected a directory error")
	}
}

func pluginHTTPRequest(url string) pluginapi.HTTPRequest {
	return pluginapi.HTTPRequest{Method: "GET", URL: url}
}
