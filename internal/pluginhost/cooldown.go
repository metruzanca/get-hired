package pluginhost

import (
	"net/http"
	"time"

	"github.com/metruzanca/get-hired/internal/httpx"
)

// Cooldown and the rate-limit helpers are shared with the core app. The
// aliases keep the plugin host API stable.
type Cooldown = httpx.Cooldown

var NewCooldown = httpx.NewCooldown

func RateLimitBackoff(resp *http.Response) time.Duration {
	return httpx.RateLimitBackoff(resp)
}

func IsRateLimited(resp *http.Response) bool {
	return httpx.IsRateLimited(resp)
}
