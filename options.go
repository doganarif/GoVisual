package govisual

import (
	"context"
	"crypto/subtle"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/doganarif/govisual/v3/internal/middleware"
	"github.com/doganarif/govisual/v3/review"

	"github.com/doganarif/govisual/v3/internal/profiling"
	"github.com/doganarif/govisual/v3/store"
)

// DashboardAuth authorizes a request to the dashboard. Return true to allow,
// false to deny (govisual sends an HTTP 401). Implementations should be
// constant-time when comparing secrets.
type DashboardAuth func(r *http.Request) bool

// ErrorHandler receives capture/storage errors synchronously after the wrapped
// handler returns. It should return promptly. Panics are recovered and logged
// so observability failures never replace the application's result.
type ErrorHandler func(error)

type Config struct {
	active       *middleware.Active
	sampleStacks bool
	tracing      bool
	suite        *review.Suite
	MaxRequests  int

	DashboardPath string

	LogRequestBody bool

	LogResponseBody bool

	// MaxBodyBytes caps the captured request and response body size.
	// 0 (default) means use middleware.DefaultMaxBodyBytes (1 MiB).
	// Set to -1 to disable the cap entirely (NOT recommended).
	MaxBodyBytes int

	IgnorePaths []string

	// SampleRate is the fraction of requests to capture, 0..1. 1 captures
	// everything (the default); lower values shed load on chatty services.
	SampleRate float64

	// Store is the storage backend for captured requests. Nil means an
	// in-memory store bounded by MaxRequests. Database-backed stores live in
	// their own modules under store/ (postgres, redis, sqlite, mongodb).
	Store store.Store

	// ActivityLog, if set, is displayed on the dashboard's Agents tab. Share
	// the same instance with the mcp module (mcp.WithActivityLog) so agent
	// tool calls appear here.
	ActivityLog *store.ActivityLog

	// ErrorHandler receives storage errors. Nil uses log.Printf.
	ErrorHandler ErrorHandler

	// Performance Profiling configuration
	EnableProfiling bool

	ProfileType ProfileType

	ProfileThreshold time.Duration

	MaxProfileMetrics int

	// Dashboard security ----------------------------------------------------

	// DashboardAuth, if set, must approve every request to the dashboard.
	// If nil, the dashboard is fully open — only safe for local dev.
	DashboardAuth DashboardAuth

	// LocalhostOnly rejects dashboard requests whose remote address is not a
	// loopback IP. On by default — even with the rest of the server bound to
	// 0.0.0.0, the dashboard stays local unless WithAllowRemote is used.
	LocalhostOnly bool

	// EnableReplay enables the POST /__viz/api/replay endpoint. Replays target
	// only ReplayBaseURL or a validated loopback dashboard origin. It remains
	// disabled by default because replay can repeat captured side effects.
	EnableReplay bool

	// ReplayBaseURL pins dashboard replays to a configured application origin.
	// It is required when LocalhostOnly is false. A localhost-only dashboard
	// may leave it empty to target its own validated localhost origin.
	ReplayBaseURL string

	// ExposeSystemInfo controls whether the GET /__viz/api/system-info endpoint
	// is enabled. Disabled by default; enabling exposes runtime info (hostname,
	// Go version, memory stats).
	ExposeSystemInfo bool

	// ExposeEnvVars is an explicit allowlist of environment variable names that
	// the system-info endpoint may surface. Anything not in this set is omitted
	// entirely (NOT redacted) so an attacker cannot infer the existence of a
	// sensitive name.
	ExposeEnvVars []string

	// ShutdownContext, if set, triggers graceful shutdown of govisual-owned
	// resources (the storage backend) when the context is cancelled. This
	// replaces the prior behavior of registering a global signal handler that
	// called os.Exit — a library has no business killing the host process.
	ShutdownContext context.Context
}

// Option is a function that modifies the configuration
type Option func(*Config)

// WithMaxRequests sets the maximum number of requests to store
func WithMaxRequests(max int) Option {
	return func(c *Config) {
		c.MaxRequests = max
	}
}

// WithDashboardPath sets the path to access the dashboard
func WithDashboardPath(path string) Option {
	return func(c *Config) {
		c.DashboardPath = strings.TrimSuffix(path, "/")
	}
}

// WithRequestBodyLogging enables or disables request body logging
func WithRequestBodyLogging(enabled bool) Option {
	return func(c *Config) {
		c.LogRequestBody = enabled
	}
}

// WithResponseBodyLogging enables or disables response body logging
func WithResponseBodyLogging(enabled bool) Option {
	return func(c *Config) {
		c.LogResponseBody = enabled
	}
}

// WithMaxBodyBytes caps the captured request and response body size.
// Values:
//   - 0: use the package default (1 MiB)
//   - >0: explicit cap in bytes
//   - <0: disable cap (unbounded — be careful with large downloads)
func WithMaxBodyBytes(n int) Option {
	return func(c *Config) {
		c.MaxBodyBytes = n
	}
}

// WithSampleRate captures only the given fraction of requests (0..1).
// Uncaptured requests pass through with no overhead. Useful when govisual
// wraps a busy service and full capture would be noise.
func WithSampleRate(rate float64) Option {
	return func(c *Config) {
		if rate < 0 {
			rate = 0
		}
		if rate > 1 {
			rate = 1
		}
		c.SampleRate = rate
	}
}

// WithIgnorePaths sets the path patterns to ignore
func WithIgnorePaths(patterns ...string) Option {
	return func(c *Config) {
		c.IgnorePaths = append(c.IgnorePaths, patterns...)
	}
}

// WithStore sets the storage backend for captured requests. Construct one
// from a storage module, e.g. postgres.New(...) from
// github.com/doganarif/govisual/store/postgres/v2. Without this option an
// in-memory store bounded by WithMaxRequests is used.
func WithStore(s store.Store) Option {
	return func(c *Config) {
		c.Store = s
	}
}

// WithActivityLog attaches an activity log the dashboard can surface. Pass
// the same *store.ActivityLog to the mcp module so coding-agent tool calls
// show up on the dashboard's Agents tab.
func WithActivityLog(a *store.ActivityLog) Option {
	return func(c *Config) {
		c.ActivityLog = a
	}
}

// WithErrorHandler receives request-capture persistence errors synchronously.
// The callback should return promptly; its panics are recovered and logged.
// Govisual does not turn these errors into application failures.
func WithErrorHandler(fn func(error)) Option {
	return func(c *Config) {
		c.ErrorHandler = fn
	}
}

// ShouldIgnorePath checks if a path should be ignored based on the configured patterns.
func (c *Config) ShouldIgnorePath(path string) bool {
	// The dashboard itself must always be ignored, otherwise opening it
	// would recursively log every poll.
	if path == c.DashboardPath || strings.HasPrefix(path, c.DashboardPath+"/") {
		return true
	}

	for _, pattern := range c.IgnorePaths {
		if matched, err := filepath.Match(pattern, path); err == nil && matched {
			return true
		}
		// Trailing-slash patterns are treated as "prefix match".
		if len(pattern) > 0 && pattern[len(pattern)-1] == '/' {
			if strings.HasPrefix(path, pattern) {
				return true
			}
		}
	}
	return false
}

// WithProfiling enables or disables performance profiling
func WithProfiling(enabled bool) Option {
	return func(c *Config) {
		c.EnableProfiling = enabled
	}
}

// WithProfileType sets the types of profiling to perform
func WithProfileType(profileType ProfileType) Option {
	return func(c *Config) {
		c.ProfileType = profileType
	}
}

// WithProfileThreshold sets the minimum duration to trigger profiling
func WithProfileThreshold(threshold time.Duration) Option {
	return func(c *Config) {
		c.ProfileThreshold = threshold
	}
}

// WithMaxProfileMetrics sets the maximum number of profile metrics to store
func WithMaxProfileMetrics(max int) Option {
	return func(c *Config) {
		c.MaxProfileMetrics = max
	}
}

// WithDashboardAuth installs a custom authentication function for the dashboard.
// The function runs on every dashboard request and must return true to allow access.
func WithDashboardAuth(fn DashboardAuth) Option {
	return func(c *Config) {
		c.DashboardAuth = fn
	}
}

// WithBasicAuth protects the dashboard with HTTP Basic Auth using a constant-time
// comparison. Both username and password are required.
func WithBasicAuth(username, password string) Option {
	expectedUser := []byte(username)
	expectedPass := []byte(password)
	return func(c *Config) {
		c.DashboardAuth = func(r *http.Request) bool {
			user, pass, ok := r.BasicAuth()
			if !ok {
				return false
			}
			userOK := subtle.ConstantTimeCompare([]byte(user), expectedUser) == 1
			passOK := subtle.ConstantTimeCompare([]byte(pass), expectedPass) == 1
			return userOK && passOK
		}
	}
}

// WithLocalhostOnly restricts the dashboard to requests originating from a
// loopback address. This is the default; the option exists so the intent can
// be stated explicitly.
func WithLocalhostOnly() Option {
	return func(c *Config) {
		c.LocalhostOnly = true
	}
}

// WithAllowRemote lets non-loopback addresses reach the dashboard. Always pair
// it with WithBasicAuth or WithDashboardAuth; an open dashboard exposes every
// captured request and response body to whoever can reach the port. Dashboard
// replay also requires WithReplayBaseURL when remote access is enabled.
func WithAllowRemote() Option {
	return func(c *Config) {
		c.LocalhostOnly = false
	}
}

// WithReplayEnabled enables the dashboard's /api/replay endpoint. Disabled by
// default because the endpoint, if reachable, lets a caller make the server
// perform arbitrary outbound HTTP requests (an SSRF primitive). Only enable
// behind authentication and/or localhost-only access.
func WithReplayEnabled(enabled bool) Option {
	return func(c *Config) {
		c.EnableReplay = enabled
	}
}

// WithReplayBaseURL pins dashboard replays to the supplied application base
// URL. It is required with WithAllowRemote and is also useful behind a reverse
// proxy where the browser-facing dashboard origin is not directly reachable
// from the application process.
func WithReplayBaseURL(baseURL string) Option {
	return func(c *Config) {
		c.ReplayBaseURL = strings.TrimSuffix(baseURL, "/")
	}
}

// WithSystemInfo enables the dashboard's /api/system-info endpoint and
// optionally sets the allowlist of environment variable names to expose.
// Pass no names to enable the endpoint but expose nothing (memory/runtime
// info only).
func WithSystemInfo(envAllowlist ...string) Option {
	return func(c *Config) {
		c.ExposeSystemInfo = true
		c.ExposeEnvVars = append(c.ExposeEnvVars, envAllowlist...)
	}
}

// WithShutdownContext wires govisual's internal cleanup (the storage
// backend) to a caller-provided context. When the context is
// cancelled, govisual releases its resources. Replaces the prior behavior of
// installing a global signal handler that called os.Exit.
//
// Note: govisual spawns one goroutine that blocks on ctx.Done() for the
// lifetime of the wrapped handler. If you never cancel the context (for
// example, by passing context.Background()), that goroutine is retained for
// the process lifetime — harmless in long-running services, but tests should
// pass a cancellable context (e.g. t.Context()) to avoid leaks across cases.
func WithShutdownContext(ctx context.Context) Option {
	return func(c *Config) {
		c.ShutdownContext = ctx
	}
}

// defaultConfig returns the default configuration
func defaultConfig() *Config {
	return &Config{
		MaxRequests:     100,
		DashboardPath:   "/__viz",
		LogRequestBody:  false,
		LogResponseBody: false,
		MaxBodyBytes:    0, // 0 => use middleware.DefaultMaxBodyBytes
		// Browser probes that would otherwise clutter every capture; users
		// can extend this list via WithIgnorePaths.
		IgnorePaths:       []string{"/favicon.ico"},
		SampleRate:        1,
		EnableProfiling:   false,
		ProfileType:       profiling.ProfileAll,
		ProfileThreshold:  10 * time.Millisecond,
		MaxProfileMetrics: 1000,
		LocalhostOnly:     true,
		EnableReplay:      false,
		ExposeSystemInfo:  false,
	}
}

// LiveTracker supplies the transient registry to the capture middleware.
func (c *Config) LiveTracker() *middleware.Active { return c.active }

// WithStackSampling enables opt-in, request-labelled goroutine samples on
// loopback dashboards. One sample per second is allowed across all requests.
func WithStackSampling(enabled bool) Option { return func(c *Config) { c.sampleStacks = enabled } }

// WithReview registers local test cases. The handler factory must use isolated
// dependencies. A review executes real application code. Disabled for remote dashboards.
func WithReview(s *review.Suite) Option { return func(c *Config) { c.suite = s } }

// WithTracing enables scoped middleware, handler and function timings without
// starting a CPU profiler. WithProfiling already includes this functionality.
func WithTracing(enabled bool) Option { return func(c *Config) { c.tracing = enabled } }
