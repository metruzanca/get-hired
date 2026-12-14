package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopPathsUseDataDirAndOverrides(t *testing.T) {
	base := t.TempDir()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	paths := desktopPathsFrom(desktopPathInputs{
		dataBase:   base,
		executable: filepath.Join(base, "app", "get-hired"),
		workingDir: work,
		getenv:     func(key string) string { return env[key] },
	})
	dataDir := filepath.Join(base, "get-hired")
	if paths.DataDir != dataDir || paths.DatabasePath != filepath.Join(dataDir, "get-hired.db") {
		t.Fatalf("paths = %+v", paths)
	}
	if paths.PluginsDir != filepath.Join(work, "plugins") {
		t.Fatalf("plugins = %q", paths.PluginsDir)
	}
	if paths.BrowserDataDir != filepath.Join(dataDir, "browser") || paths.ResumeFile != filepath.Join(dataDir, "resume.pdf") {
		t.Fatalf("paths = %+v", paths)
	}

	env["GH_DB"] = "/tmp/custom.db"
	env["GH_PLUGINS_DIR"] = "/opt/plugins"
	env["GH_BROWSER_DATA_DIR"] = "/tmp/browser"
	env["GH_RESUME_FILE"] = "/tmp/resume.pdf"
	paths = desktopPathsFrom(desktopPathInputs{dataBase: base, getenv: func(key string) string { return env[key] }})
	if paths.DatabasePath != "/tmp/custom.db" || paths.PluginsDir != "/opt/plugins" ||
		paths.BrowserDataDir != "/tmp/browser" || paths.ResumeFile != "/tmp/resume.pdf" {
		t.Fatalf("override paths = %+v", paths)
	}
}

func TestDesktopPluginsPreferBundledDirectory(t *testing.T) {
	base := t.TempDir()
	exeDir := filepath.Join(base, "Contents", "MacOS")
	work := filepath.Join(base, "work")
	exe := filepath.Join(exeDir, "get-hired")
	for _, dir := range []string{filepath.Join(exeDir, "plugins"), filepath.Join(base, "Contents", "Resources", "plugins"), filepath.Join(work, "plugins")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := resolveDesktopPluginsDir(exe, work); got != filepath.Join(exeDir, "plugins") {
		t.Fatalf("executable plugins = %q", got)
	}
	if err := os.Remove(filepath.Join(exeDir, "plugins")); err != nil {
		t.Fatal(err)
	}
	if got := resolveDesktopPluginsDir(exe, work); got != filepath.Join(base, "Contents", "Resources", "plugins") {
		t.Fatalf("resource plugins = %q", got)
	}
}

func TestDesktopOpenHandler(t *testing.T) {
	var opened []string
	handler := desktopOpenHandler(func(raw string) error {
		opened = append(opened, raw)
		return nil
	})

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/__desktop/open", strings.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := post(`{"url":"https://example.com/job"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if len(opened) != 1 || opened[0] != "https://example.com/job" {
		t.Fatalf("opened = %v", opened)
	}
	for _, body := range []string{
		`{"url":"javascript:alert(1)"}`,
		`{"url":"file:///etc/passwd"}`,
		`{"url":"https://"}`,
		`not json`,
	} {
		if rec := post(body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%q status = %d", body, rec.Code)
		}
	}
}

func TestDesktopServerInjectsExternalLinkHandler(t *testing.T) {
	a, _ := testApplication(t)
	handler := newAppServer(a, serverOptions{
		openExternal: func(string) error { return nil },
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("/__desktop/open")) {
		t.Fatal("desktop page is missing the external link handler")
	}

	req = httptest.NewRequest(http.MethodPost, "/__desktop/open", jsonBody(t, `{"url":"https://example.com"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("open status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func jsonBody(t *testing.T, value string) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(value)); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(buf.Bytes())
}
