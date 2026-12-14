package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/gothic"
)

//go:embed style.css
var styleCSS []byte

//go:embed favicon.svg
var faviconSVG []byte

type serverOptions struct {
	addr         string
	openExternal func(string) error
}

const extraHead = `<script>
(() => {
  document.addEventListener("dragover", (event) => {
    const target = event.target;
    if (target instanceof Element && target.closest("[data-drop-stage]")) {
      event.preventDefault();
    }
  });
  document.addEventListener("dragstart", (event) => {
    const target = event.target;
    if (!(target instanceof Element)) return;
    const card = target.closest("[data-drag-posting]");
    if (!card || !event.dataTransfer) return;
    event.dataTransfer.setData("text/plain", card.getAttribute("data-drag-posting") || "");
    event.dataTransfer.effectAllowed = "move";
  });
  setInterval(() => {
    if (!document.querySelector("[data-auto-refresh]")) return;
    const trigger = document.querySelector("[data-refresh-trigger]");
    if (trigger) trigger.click();
  }, 4000);
})();
</script>`

const desktopExternalLinks = `<script>
(() => {
  document.addEventListener("click", (event) => {
    const target = event.target;
    if (!(target instanceof Element)) return;
    const anchor = target.closest("a[href]");
    if (!anchor) return;
    let url;
    try {
      url = new URL(anchor.href, document.baseURI);
    } catch (_) {
      return;
    }
    if (url.protocol !== "http:" && url.protocol !== "https:") return;
    if (url.origin === window.location.origin) return;
    event.preventDefault();
    fetch("/__desktop/open", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ url: url.href }),
    }).catch(() => {});
  }, true);
})();
</script>`

func newAppServer(application *app.App, opts serverOptions) *gothic.Server {
	optsList := []gothic.Option{gothic.WithHealth(gothic.HealthPath)}
	if opts.addr != "" {
		optsList = append(optsList, gothic.WithAddr(opts.addr))
	}
	s := gothic.NewServer(optsList...)
	if opts.openExternal != nil {
		s.Post("/__desktop/open", desktopOpenHandler(opts.openExternal))
	}
	RegisterProcedures(s, procedures{app: application})
	s.Asset("/style.css", styleCSS)
	s.Asset("/favicon.svg", faviconSVG)
	head := extraHead
	if opts.openExternal != nil {
		head += desktopExternalLinks
	}
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(application, r.URL.Path)
	}), gothic.WithDocument(gothic.Document{
		Title:       "get hired",
		SiteName:    "get hired",
		Description: "A pluggable personal job board with AI match ratings.",
		Icons:       []gothic.Icon{{Href: "/favicon.svg", Type: "image/svg+xml"}},
		Styles:      []string{assetHref("/style.css", styleCSS)},
		ExtraHead:   head,
	}))
	return s
}

func desktopOpenHandler(openExternal func(string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		parsed, err := url.Parse(strings.TrimSpace(body.URL))
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			http.Error(w, "only http and https links can be opened", http.StatusBadRequest)
			return
		}
		if err := openExternal(parsed.String()); err != nil {
			log.Printf("open external link: %v", err)
			http.Error(w, "could not open link", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func assetHref(path string, data []byte) string {
	sum := sha256.Sum256(data)
	return path + "?v=" + hex.EncodeToString(sum[:6])
}
