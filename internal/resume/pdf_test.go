package resume

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPDFRendererRunsCLI(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "resume")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(dir, "node")
	script := "#!/bin/sh\nprintf '%%PDF-1.4\\n%%fake\\n' > resume.pdf\n"
	if err := os.WriteFile(node, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &PDFRenderer{NodePath: node, CLIPath: cli, Theme: "even", Timeout: 5 * time.Second}
	pdf, err := r.Render(context.Background(), `{"basics":{"name":"Ada"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(pdf), "%PDF") {
		t.Fatalf("pdf = %q", pdf)
	}
}

func TestPDFRendererMissingCLI(t *testing.T) {
	r := &PDFRenderer{NodePath: "node", CLIPath: "", Timeout: time.Second}
	if _, err := r.Render(context.Background(), `{}`); err == nil {
		t.Fatal("expected an error")
	}
}

func TestCacheKeyChangesWithTheme(t *testing.T) {
	a := &PDFRenderer{Theme: "even"}
	b := &PDFRenderer{Theme: "elegant"}
	if a.CacheKey(`{"basics":{}}`) == b.CacheKey(`{"basics":{}}`) {
		t.Fatal("cache key ignored the theme")
	}
}
