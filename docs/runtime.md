# Runtime capture adapters

## Per-request capture

### SQL queries

Wrap your database driver. Queries executed with the request's context land on that request's profile with duration, affected rows, and any error.

```go
import (
	"database/sql"

	"github.com/doganarif/govisual/v3"
	_ "github.com/mattn/go-sqlite3" // your driver of choice
)

sql.Register("sqlite3+viz", govisual.WrapDriver(&sqlite3.SQLiteDriver{}))
db, err := sql.Open("sqlite3+viz", "app.db")
// then in a handler:
rows, err := db.QueryContext(r.Context(), "SELECT ...")
```

Enable `govisual.WithProfiling(true)` on the wrap call and the SQL panel shows up on the request drawer's Trace tab.

### Outbound HTTP

Wrap your `http.RoundTripper` and outbound calls made with the inbound request's context are attached to it.

```go
client := &http.Client{Transport: govisual.WrapTransport(nil)}
resp, err := client.Do(req.WithContext(r.Context()))
```

Expand a call in **Trace → HTTP calls** to inspect its request and response
headers. Credential headers use the same redaction as inbound captures.
Request headers reflect the values supplied to `WrapTransport`; headers added
later by the underlying transport are not included.

To also inspect outbound request and response bodies,
opt in on the transport (profiling must also be enabled on `Wrap`):

```go
client := &http.Client{Transport: govisual.WrapTransport(nil,
    govisual.WithTransportBodyLogging(true),
    govisual.WithTransportMaxBodyBytes(64 << 10), // optional; default 1 MiB per body
)}
```

Bodies are captured as the transport/caller reads them; read or close the
response before returning from the handler to retain the capture. Streaming
responses are not eagerly consumed. The limit truncates only the recorded
copy, and the dashboard labels truncated bodies. Body capture is off by
default and may include sensitive application data when enabled.
The detail viewer switches between request headers, response headers, request
body, and response body, showing one scrollable panel at a time.

### Application logs (slog)

Wrap your `slog.Handler`. Every record logged with the request's context also lands on that request's Logs tab, capped at 200 lines per request.

```go
logger := slog.New(govisual.SlogHandler(slog.NewJSONHandler(os.Stdout, nil)))

// in a handler:
logger.InfoContext(r.Context(), "cache miss", "key", key)
```

Your base handler still receives every record unchanged.

### Panics

Handler panics land on the captured request with the panic value and full stack, then the panic is re-raised so recovery middleware and net/http behave exactly as they would without govisual in the chain.

### Custom events

```go
govisual.Event(r.Context(), "cache miss", "key", key, "tier", "redis")
```

The event appears on the request's Logs tab and (with profiling on) inside the middleware trace.

## Dashboard

`http://localhost:8080/__viz` by default. Customize with `WithDashboardPath("/__debug")`.

- **Inbox, Errors, Slow**: filter captured requests by status and duration.
- **Request drawer** per request: Overview, Headers, Body, Trace (middleware, SQL, outbound HTTP), Logs, Performance (allocations, process heap, goroutines, GC, and a flame graph when profiling is on).
- **Analytics**: per-route request counts, p50/p95, error rates.
- **Agents**: recent MCP tool calls with their arguments, so you can watch a coding agent debug the app in real time.
- **Environment**: Go version, GOOS/GOARCH, memory stats, allowlisted env vars.
- **Dark mode**, toggled from the rail; choice persists via `localStorage`.
- **Push updates** (SSE): new requests appear on the dashboard as they land, not on a poll.

## Storage backends

By default requests live in memory bounded by `WithMaxRequests` (100). For persistence, install one of the storage modules and pass its constructor to `WithStore`.

```go
import (
	"github.com/doganarif/govisual/store/postgres/v2"
	"github.com/doganarif/govisual/v3"
)

st, err := postgres.New(
	"postgres://user:pass@localhost:5432/dbname?sslmode=disable",
	"govisual_requests", // table, created and migrated automatically
	500,                 // capacity
)
if err != nil {
	log.Fatal(err)
}

handler := govisual.Wrap(mux, govisual.WithStore(st))
```

Same shape for the others:

```go
redis.New("redis://localhost:6379/0", 500, 86400)         // capacity, TTL seconds
sqlite.New("requests.db", "govisual_requests", 500)
mongodb.New("mongodb://localhost:27017", "db", "coll", 500)
```

If your app already registers a SQLite driver, reuse your own `*sql.DB`:

```go
db, _ := sql.Open("sqlite3", "app.db")
st, err := sqlite.NewWithDB(db, "govisual_requests", 500)
```

The v2 capture fields (logs, panic stacks, performance metrics) round-trip through every backend, including on tables that pre-date v2 (an ALTER TABLE runs on open).

## OpenTelemetry

Tracing lives in its own module so the OTel SDK and gRPC stay out of builds that don't use them.

```bash
go get github.com/doganarif/govisual/telemetry
```

```go
traced, shutdown, err := telemetry.Wrap(mux, telemetry.Config{
	ServiceName:    "my-service",
	ServiceVersion: "1.0.0",
	Endpoint:       "localhost:4317",
	Insecure:       true,
	Exporter:       "otlp", // or "stdout", "noop"
})
if err != nil {
	log.Fatal(err)
}
defer shutdown(context.Background())

// Wrap the mux (not the final handler) so govisual's dashboard stays untraced.
handler := govisual.Wrap(traced)
```

## Configuration reference

```go
handler := govisual.Wrap(
	mux,

	// Basics
	govisual.WithMaxRequests(100),
	govisual.WithDashboardPath("/__dashboard"),
	govisual.WithRequestBodyLogging(true),
	govisual.WithResponseBodyLogging(true),
	govisual.WithMaxBodyBytes(1<<20),          // default 1 MiB, negative disables the cap
	govisual.WithIgnorePaths("/health"),        // /favicon.ico is ignored by default
	govisual.WithSampleRate(0.1),               // capture 10% of traffic

	// Storage (in-memory by default)
	govisual.WithStore(myStore),
	govisual.WithErrorHandler(func(err error) { logger.Error("capture failed", "error", err) }),

	// Dashboard security
	govisual.WithAllowRemote(),                 // loopback-only by default
	govisual.WithBasicAuth("admin", "s3cret"),
	govisual.WithReplayEnabled(true),           // opt-in; destination is pinned
	govisual.WithReplayBaseURL("http://127.0.0.1:8080"), // required with WithAllowRemote
	govisual.WithSystemInfo("GOPATH", "HOME"),  // env vars require an explicit allowlist

	// Profiling (feeds the Performance tab and the bottleneck analyzer)
	govisual.WithProfiling(true),
	govisual.WithProfileThreshold(50 * time.Millisecond),

	// Lifecycle
	govisual.WithShutdownContext(ctx),          // release the store when ctx is cancelled

	// Coding-agent integration
	govisual.WithActivityLog(activity),         // pair with mcp.WithActivityLog
)
```

Full option reference: [api-reference.md](api-reference.md). Longer configuration guide: [configuration.md](configuration.md).

## Dashboard security

The dashboard sees every captured request and response, so the defaults are conservative:

- **Loopback-only** unless `WithAllowRemote()`. Never expose a remote dashboard without `WithBasicAuth`, `WithDashboardAuth`, or equivalent authentication in an outer handler.
- **Request replay** is off unless `WithReplayEnabled(true)`. Replays load a captured request by ID and are pinned to `WithReplayBaseURL(...)`, or to a validated loopback dashboard origin when no base URL is configured. `WithAllowRemote()` requires an explicit replay base URL. Clients may edit the method, path, headers, and body, but cannot choose another destination host.
- **System info** is off unless `WithSystemInfo(...)`. Environment variables are only exposed if you list them by name.
- **Basic auth** via `WithBasicAuth(user, pass)`, or a custom check via `WithDashboardAuth(func(*http.Request) bool)`.
- **Sensitive headers** (Authorization, Cookie, Set-Cookie, X-Api-Key, X-Auth-Token, X-Csrf-Token) are redacted at capture time. The header name is kept, the value is replaced.
