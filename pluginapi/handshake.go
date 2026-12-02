package pluginapi

import (
	"fmt"
	"time"

	goplugin "github.com/hashicorp/go-plugin"
)

// Handshake is shared by the host and every plugin. The magic cookie proves
// the process was started by get-hired and not run by hand.
var Handshake = goplugin.HandshakeConfig{
	ProtocolVersion:  1,
	MagicCookieKey:   "GET_HIRED_PLUGIN",
	MagicCookieValue: "get-hired-plugin-v1",
}

// PluginKey is the key under which the single Leads plugin is served and
// dispensed.
const PluginKey = "leads"

// PluginSet wraps a Leads implementation as the go-plugin PluginSet a host
// dispenses and a plugin executable serves.
func PluginSet(l Leads) goplugin.PluginSet {
	return goplugin.PluginSet{
		PluginKey: &leadsPlugin{impl: l},
	}
}

// RateLimit tells the host the plugin could not finish because the upstream
// site is rate limiting it. The host records the reason on the source.
type RateLimit struct {
	Status     int
	RetryAfter time.Duration
}

func (e *RateLimit) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("rate limited (status %d), retry after %s", e.Status, e.RetryAfter.Round(time.Second))
	}
	if e.Status != 0 {
		return fmt.Sprintf("rate limited (status %d)", e.Status)
	}
	return "rate limited"
}

// StatusError is an upstream HTTP failure a plugin wants to surface as-is.
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("upstream returned status %d", e.Code)
}

type plainError struct{ msg string }

func (e *plainError) Error() string { return e.msg }
