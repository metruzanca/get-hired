// Package pluginhost loads source plugins and brokers their HTTP requests.
package pluginhost

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"
	"github.com/metruzanca/get-hired/pluginapi"
)

// maxPages bounds a paginated plugin fetch so a broken plugin cannot loop
// forever.
const maxPages = 20

var pluginLogger = hclog.New(&hclog.LoggerOptions{
	Name:   "plugin",
	Level:  hclog.Error,
	Output: os.Stderr,
})

// Info describes one plugin directory entry, loaded or not. Load errors are
// surfaced in the Sources page so a missing or stale binary is visible.
type Info struct {
	Name    string
	Version string
	Title   string
	Summary string
	Sources []pluginapi.Source
	Path    string
	Loaded  bool
	Error   string
}

// Client is a loaded plugin with its own host service.
type Client struct {
	meta     pluginapi.Meta
	path     string
	postings pluginapi.Leads
	host     *Host
	kill     func()
}

func (c *Client) Info() Info {
	return Info{
		Name:    c.meta.Name,
		Version: c.meta.APIVersion,
		Title:   c.meta.Title,
		Summary: c.meta.Summary,
		Sources: c.Sources(),
		Path:    c.path,
		Loaded:  true,
	}
}

func (c *Client) Name() string { return c.meta.Name }

// Sources returns the source URLs the plugin declared, in declaration order.
func (c *Client) Sources() []pluginapi.Source {
	out := make([]pluginapi.Source, len(c.meta.Sources))
	copy(out, c.meta.Sources)
	return out
}

// Fetch asks the plugin for every page of postings for one source URL.
func (c *Client) Fetch(ctx context.Context, sourceURL string) (pluginapi.FetchResult, error) {
	var out pluginapi.FetchResult
	seen := map[string]bool{}
	pageURL := ""
	for page := 0; page < maxPages; page++ {
		res, err := c.postings.Fetch(ctx, pluginapi.FetchRequest{
			SourceURL: sourceURL,
			PageURL:   pageURL,
		}, c.host)
		if err != nil {
			return pluginapi.FetchResult{}, err
		}
		if page == 0 {
			out.SourceTitle = res.SourceTitle
		}
		for _, posting := range res.Leads {
			if posting.ExternalID == "" || seen[posting.ExternalID] {
				continue
			}
			seen[posting.ExternalID] = true
			out.Leads = append(out.Leads, posting)
		}
		if res.NextPageURL == "" {
			return out, nil
		}
		pageURL = res.NextPageURL
	}
	return pluginapi.FetchResult{}, fmt.Errorf("plugin returned more than %d pages", maxPages)
}

// Registry holds the plugins loaded from one directory.
type Registry struct {
	dir     string
	dirErr  error
	clients map[string]*Client
	infos   []Info
	order   []string
}

// SettingsFunc looks up a plugin configuration value. The plugin name scopes
// the key so two plugins can use the same setting name.
type SettingsFunc func(ctx context.Context, plugin, key string) (string, error)

// Load scans dir for executables and starts each one. A broken plugin is
// logged and listed with its error; it never prevents the app from starting.
func Load(dir string, client *http.Client, cool *Cooldown) *Registry {
	return LoadWithSettings(dir, client, cool, nil)
}

// LoadWithSettings is Load with a per-plugin settings lookup. A plugin can read
// these values through Host.Setting.
func LoadWithSettings(dir string, client *http.Client, cool *Cooldown, settings SettingsFunc) *Registry {
	r := &Registry{dir: dir, clients: map[string]*Client{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		r.dirErr = err
		if !os.IsNotExist(err) {
			log.Printf("pluginhost: read %s: %v", dir, err)
		}
		return r
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.Mode()&0o111 == 0 {
			continue
		}
		plugin, err := loadOne(path, client, cool, settings)
		if err != nil {
			log.Printf("pluginhost: %s: %v", path, err)
			r.infos = append(r.infos, Info{Path: path, Error: err.Error()})
			continue
		}
		if _, exists := r.clients[plugin.meta.Name]; exists {
			err := fmt.Errorf("duplicate plugin name %q", plugin.meta.Name)
			log.Printf("pluginhost: %s: %v", path, err)
			r.infos = append(r.infos, Info{Path: path, Error: err.Error()})
			plugin.kill()
			continue
		}
		r.clients[plugin.meta.Name] = plugin
		r.order = append(r.order, plugin.meta.Name)
		r.infos = append(r.infos, plugin.Info())
		log.Printf("pluginhost: loaded %s (%s) from %s", plugin.meta.Name, plugin.meta.APIVersion, path)
	}
	return r
}

func loadOne(path string, client *http.Client, cool *Cooldown, settings SettingsFunc) (*Client, error) {
	cmd := exec.Command(path)
	cmd.Env = pluginEnv()
	pc := goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig:  pluginapi.Handshake,
		Plugins:          pluginapi.PluginSet(nil),
		Cmd:              cmd,
		AllowedProtocols: []goplugin.Protocol{goplugin.ProtocolGRPC},
		Managed:          true,
		StartTimeout:     10 * time.Second,
		SyncStderr:       nil,
		SyncStdout:       nil,
		Logger:           pluginLogger,
	})
	proto, err := pc.Client()
	if err != nil {
		pc.Kill()
		return nil, err
	}
	raw, err := proto.Dispense(pluginapi.PluginKey)
	if err != nil {
		pc.Kill()
		return nil, err
	}
	postings, ok := raw.(pluginapi.Leads)
	if !ok {
		pc.Kill()
		return nil, fmt.Errorf("plugin does not implement Postings")
	}
	meta := postings.Meta()
	if meta.Name == "" {
		pc.Kill()
		return nil, fmt.Errorf("plugin has no name")
	}
	if meta.APIVersion != pluginapi.APIVersion {
		pc.Kill()
		return nil, fmt.Errorf("plugin API %q is incompatible with host API %q", meta.APIVersion, pluginapi.APIVersion)
	}
	host := NewHost(client, cool, meta.Name)
	if settings != nil {
		host.SetSettingProvider(func(ctx context.Context, key string) (string, error) {
			return settings(ctx, meta.Name, key)
		})
	}
	return &Client{
		meta:     meta,
		path:     path,
		postings: postings,
		host:     host,
		kill:     pc.Kill,
	}, nil
}

func (r *Registry) Get(name string) (*Client, bool) {
	c, ok := r.clients[name]
	return c, ok
}

// Infos returns loaded plugins and load failures in directory order.
func (r *Registry) Infos() []Info {
	out := make([]Info, len(r.infos))
	copy(out, r.infos)
	return out
}

// Loaded returns the loaded plugins in directory order.
func (r *Registry) Loaded() []Info {
	out := make([]Info, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.clients[name].Info())
	}
	return out
}

func (r *Registry) Dir() string { return r.dir }

func (r *Registry) DirError() string {
	if r.dirErr == nil {
		return ""
	}
	if os.IsNotExist(r.dirErr) {
		return fmt.Sprintf("plugin directory %s does not exist", r.dir)
	}
	return r.dirErr.Error()
}

func (r *Registry) Close() {
	for _, c := range r.clients {
		c.kill()
	}
}

// pluginEnv is the environment a plugin subprocess may see. Server secrets stay
// out; proxy and TLS variables stay in.
func pluginEnv() []string {
	allow := []string{
		"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "TZ", "XDG_CONFIG_HOME",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY",
		"http_proxy", "https_proxy", "no_proxy", "all_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR",
	}
	out := make([]string, 0, len(allow))
	for _, k := range allow {
		if v, ok := os.LookupEnv(k); ok {
			out = append(out, k+"="+v)
		}
	}
	return out
}
