// Package browser owns the Playwright session used to fill and submit job
// applications. It uses the system Chrome with a persistent profile so ATS
// logins survive between applications.
package browser

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	playwright "github.com/mxschmitt/playwright-go"
)

// Options controls one browser launch.
type Options struct {
	Headless   bool
	ChromePath string
	ProfileDir string
	Timeout    time.Duration
}

// Session is one persistent browser context.
type Session struct {
	pw   *playwright.Playwright
	ctx  playwright.BrowserContext
	page playwright.Page

	closeOnce   sync.Once
	chooserOnce sync.Once
}

var (
	driverMu    sync.Mutex
	driverReady bool
)

// Launch starts a persistent Chrome context. The profile directory keeps
// cookies and local storage between sessions.
func Launch(ctx context.Context, opts Options) (*Session, error) {
	if strings.TrimSpace(opts.ProfileDir) == "" {
		return nil, fmt.Errorf("browser profile directory is empty")
	}
	if err := os.MkdirAll(opts.ProfileDir, 0o700); err != nil {
		return nil, fmt.Errorf("create browser profile: %w", err)
	}
	if err := os.Chmod(opts.ProfileDir, 0o700); err != nil {
		return nil, fmt.Errorf("secure browser profile: %w", err)
	}
	driverMu.Lock()
	if !driverReady {
		if err := playwright.Install(&playwright.RunOptions{
			SkipInstallBrowsers: true,
			Verbose:             false,
		}); err != nil {
			driverMu.Unlock()
			return nil, fmt.Errorf("install playwright driver: %w", err)
		}
		driverReady = true
	}
	driverMu.Unlock()
	pw, err := playwright.Run()
	if err != nil {
		return nil, fmt.Errorf("start playwright: %w", err)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	launch := playwright.BrowserTypeLaunchPersistentContextOptions{
		Headless: playwright.Bool(opts.Headless),
		Args: []string{
			"--disable-blink-features=AutomationControlled",
			"--no-sandbox",
			"--disable-dev-shm-usage",
		},
		Locale:   playwright.String("en-US"),
		Viewport: &playwright.Size{Width: 1440, Height: 900},
		Timeout:  playwright.Float(float64(timeout.Milliseconds())),
	}
	chrome := strings.TrimSpace(opts.ChromePath)
	if chrome == "" {
		chrome = resolveChrome()
	}
	if chrome != "" {
		launch.ExecutablePath = playwright.String(chrome)
	} else {
		launch.Channel = playwright.String("chrome")
	}
	bctx, err := pw.Chromium.LaunchPersistentContext(opts.ProfileDir, launch)
	if err != nil {
		_ = pw.Stop()
		return nil, fmt.Errorf("launch chrome: %w", err)
	}
	page := bctx.Pages()[0]
	if page == nil {
		page, err = bctx.NewPage()
		if err != nil {
			_ = bctx.Close()
			_ = pw.Stop()
			return nil, fmt.Errorf("open browser page: %w", err)
		}
	}
	page.SetDefaultTimeout(float64(timeout.Milliseconds()))
	return &Session{pw: pw, ctx: bctx, page: page}, nil
}

func (s *Session) Page() playwright.Page { return s.page }

func (s *Session) Goto(url string) error {
	_, err := s.page.Goto(url, playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded})
	return err
}

func (s *Session) URL() string { return s.page.URL() }

func (s *Session) Title() (string, error) { return s.page.Title() }

func (s *Session) Wait(ms int) { s.page.WaitForTimeout(float64(ms)) }

func (s *Session) Close() {
	s.closeOnce.Do(func() {
		if s.ctx != nil {
			_ = s.ctx.Close()
		}
		if s.pw != nil {
			_ = s.pw.Stop()
		}
	})
}

func resolveChrome() string {
	if value := strings.TrimSpace(os.Getenv("GH_CHROME_PATH")); value != "" {
		return value
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// ProfileDir returns the persistent profile directory for a provider or
// tenant. It lives under the user state directory so cookies are not in the
// repository or the database.
func ProfileDir(parts ...string) string {
	base := strings.TrimSpace(os.Getenv("GH_BROWSER_DATA_DIR"))
	if base == "" {
		state, err := os.UserConfigDir()
		if err != nil {
			state = filepath.Join(os.Getenv("HOME"), ".config")
		}
		base = filepath.Join(state, "get-hired", "browser")
	}
	all := append([]string{base}, parts...)
	return filepath.Join(all...)
}
