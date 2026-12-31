# Changelog

All notable changes to GoVisual are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [mcp/v2.1.0] - 2026-12-31

This release changes only the MCP module.

### Changed

- The MCP module uses Go MCP SDK v1.9.1, serves protocol 2026-07-28 and requires Go 1.25. The endpoint is now stateless: it no longer issues `Mcp-Session-Id`, and GET and DELETE return 405.
- On protocol 2026-07-28, a tool call stops when its client disconnects. With an older protocol version, `await_request` runs until it matches or times out.

### Security

- Go MCP SDK v1.0.0 is affected by four high-severity advisories, all fixed by v1.4.1: [GHSA-wvj2-96wp-fq3f](https://github.com/modelcontextprotocol/go-sdk/security/advisories/GHSA-wvj2-96wp-fq3f), [GHSA-xw59-hvm2-8pj6](https://github.com/modelcontextprotocol/go-sdk/security/advisories/GHSA-xw59-hvm2-8pj6), [GHSA-89xv-2j6f-qhc8](https://github.com/modelcontextprotocol/go-sdk/security/advisories/GHSA-89xv-2j6f-qhc8) and [GHSA-q382-vc8q-7jhj](https://github.com/modelcontextprotocol/go-sdk/security/advisories/GHSA-q382-vc8q-7jhj).

## [v3.1.0] - 2026-12-12

### Added

- Interactive per-request [CPU flame graphs and execution timelines](docs/middleware-tracing.md) with stack search, zoom, source locations and hot functions.
- `WithTracing`, `TraceMiddleware`, `TraceHandler` and `TraceFunc` for named spans. Inspect parallel work, short circuits and time before, inside and after a call to `next`.
- `govisual profile -url URL -id ID` and a clipboard summary for local debugging tools. These exports omit HTTP bodies, headers, SQL text and raw error messages.
- A local checkout workload with a blocked path and a streaming request in the demo.

### Changed

- The dashboard supports direct links to each view, a responsive request inspector, comparison of handler variants and playback of recorded review traces.

### Fixed

- CPU flame graphs filter by the selected request's label and preserve sample weights. Parent frames no longer double-count their children.
- Handler timing excludes CPU profile flushing. Concurrent child spans retain their individual parents.

## [v3.0.0] - 2026-12-12

### Added

- Behavior review with isolated HTTP fixtures, explicit write expectations, reply overrides, a timeline and JSON export.
- A CLI for a local checkout demo, request summaries, fixture capture, test generation, verification, saved report comparison and CI summaries.
- Opt-in MCP `verify_behavior`, an agent brief, and a portable project skill.
- Active request inspection, SSE previews and optional labelled goroutine samples. Addresses [#71](https://github.com/doganarif/GoVisual/issues/71).
- Outbound header inspection and opt-in bounded body capture from [@fondoger](https://github.com/fondoger) in [#70](https://github.com/doganarif/GoVisual/pull/70), addressing [#69](https://github.com/doganarif/GoVisual/issues/69).

### Changed

- Core imports now use `/v3`. MCP and the four store add-ons use `/v2`. See the [migration guide](docs/migration-v3.md).
- `WrapTransport` accepts variadic capture options. Standard credential headers are scrubbed. The MCP request detail view omits outbound headers and bodies.

## [v2.0.1] - 2026-09-03

This patch release hardens the capture-to-replay workflow and fixes several cases where observability could change application behavior or present misleading data.

### Security

- Dashboard and MCP endpoints now reject untrusted Host values and cross-origin browser requests, and dashboard SSE no longer opts into wildcard CORS.
- Dashboard replay loads a stored request by ID and pins the destination to `WithReplayBaseURL(...)` or a validated loopback dashboard origin. Remote dashboards require an explicit replay base URL.
- MCP replay and generated curl commands now require and use `WithBaseURL(...)`; captured Host values are never used as destinations. Existing MCP replay setups that relied on captured Host must configure `WithBaseURL(...)`.
- Replay strips Host, content length, hop-by-hop headers, connection-nominated headers, and stored redaction placeholders. Redirect following remains disabled.

### Fixed

- Capped request-body capture no longer replaces the application's body with the truncated copy. The handler receives the complete original stream, including read failures and close behavior.
- Response headers are captured at commit time and credential-bearing values are redacted before storage.
- `RequestLog.RawPath` preserves encoded path semantics during replay; PostgreSQL and SQLite persist both it and `Host` while migrating existing tables safely.
- SQL instrumentation preserves optional `database/sql/driver` interfaces used for context-aware connections, health checks, session reset, validation, named values, and column conversion.
- Store write failures are logged by default and can be routed through `WithErrorHandler(...)` without failing the application request.
- `ResponseWriter.Unwrap()` now works with `http.ResponseController` and compatible middleware.
- Dashboard Errors includes captured errors and panics, live updates no longer race the initial fetch, comparisons retain requested order, and duration units render correctly.
- Profiling now reports allocation and GC deltas for the request window while identifying process-wide heap and goroutine gauges accurately. Existing persisted v2.0.0 records retain their original cumulative GC values.
- MCP outputs have hard ceilings, replay reports omitted redacted headers, `diff_replay` accepts credential/body overrides and compares the full bounded replay body, and `save_as_test` accepts an optional `expected_status`.
- Generated curl commands quote custom methods, disable curl's `@file` body expansion, use only safe destinations, and reject incomplete or oversized captured bodies.

### Developer experience

- The dashboard dependency lockfile is committed, and the development build moves to a patched esbuild release. CI now installs the locked graph, type-checks and rebuilds the UI, verifies generated assets, and tests modules against their declared Go versions.
- Dashboard, configuration, API, request-logging, and contributor documentation now match the v2 runtime behavior.

## [v2.0.0] - 2026-07-02

The 2.0 release turns GoVisual into a runtime debugger a coding agent can drive, keeps the core module dependency-free, and hardens every prior rough edge with a full test suite.

### Highlights

- **MCP server for coding agents.** New `github.com/doganarif/govisual/mcp` module serves captured traffic to Claude Code, Cursor, and any other Model Context Protocol client over streamable HTTP. Twelve tools cover the loop: `get_last_error`, `list_requests`, `get_request`, `search_requests`, `get_stats`, `get_debug_context`, `replay_request`, `diff_replay`, `await_request`, `save_as_test`, `copy_as_curl`, `clear_requests`. Responses are token-aware; replays are pinned to a configured base URL, so the endpoint is not an SSRF primitive.
- **Zero-dependency core.** `github.com/doganarif/govisual/v2` requires stdlib plus `google/pprof` and nothing else. Postgres, Redis, SQLite, MongoDB drivers, gRPC and the OpenTelemetry SDK are all separate modules you install only when you use them.
- **Per-request capture.** New public wrappers attach data to the request that caused it:
  - `govisual.WrapDriver` for SQL queries
  - `govisual.WrapTransport` for outbound HTTP calls
  - `govisual.SlogHandler` for slog output (bounded at 200 lines per request)
  - `govisual.Event(ctx, name, kv...)` for application-level markers
  - Handler panics are captured with their full stack, then re-raised so recovery middleware behaves exactly as before.
- **Dashboard rewrite.** Inbox / Errors / Slow filters, per-request drawer with Overview, Headers, Body, Trace, Logs, and Performance tabs, analytics view, agent activity feed, dark mode. Live updates push over SSE.
- **Secure by default.** Dashboard is loopback-only unless `WithAllowRemote()`. Replay and system-info endpoints are opt-in. Sensitive headers (Authorization, Cookie, Set-Cookie, X-Api-Key, X-Auth-Token, X-Csrf-Token) are redacted at capture time.

### New modules

- `github.com/doganarif/govisual/v2` (root, stdlib + pprof)
- `github.com/doganarif/govisual/mcp`
- `github.com/doganarif/govisual/telemetry`
- `github.com/doganarif/govisual/store/postgres`
- `github.com/doganarif/govisual/store/redis`
- `github.com/doganarif/govisual/store/sqlite`
- `github.com/doganarif/govisual/store/mongodb`

### New APIs (root module)

- `govisual.WithStore(store.Store)` replaces the per-backend storage options.
- `govisual.WithActivityLog(*store.ActivityLog)` pairs with `mcp.WithActivityLog` to surface agent tool calls on the dashboard.
- `govisual.WithSampleRate(rate float64)` for capture on chatty services.
- `govisual.WithMaxBodyBytes(n int)` for a configurable body-capture cap (default 1 MiB).
- `govisual.WithAllowRemote()` opts out of the loopback-only default.
- `govisual.WithReplayEnabled(bool)`, `govisual.WithSystemInfo(names ...string)`, `govisual.WithBasicAuth(user, pass)`, `govisual.WithDashboardAuth(func(*http.Request) bool)`.
- `govisual.WithShutdownContext(ctx)` releases resources when the context is cancelled (v1 installed a global signal handler).
- Public store package: `store.Store`, `store.RequestLog`, `store.NewMemory`, `store.WithNotify`, `store.NewActivityLog`.

### Breaking changes

1. **Module path** moves to `github.com/doganarif/govisual/v2`. Update imports.
2. **Storage options moved.** `WithMemoryStorage`, `WithPostgresStorage`, `WithSQLiteStorage`, `WithSQLiteStorageDB`, `WithRedisStorage`, `WithMongoDBStorage` are gone. Install the backend module you want and pass its `New(...)` result to `WithStore(...)`.
3. **OpenTelemetry moved.** `WithOpenTelemetry`, `WithServiceName`, `WithServiceVersion`, `WithOTelEndpoint`, `WithOTelInsecure`, `WithOTelExporter` are gone. Install `github.com/doganarif/govisual/telemetry` and wrap your mux with `telemetry.Wrap(mux, cfg)` before handing it to `govisual.Wrap`.
4. **Dashboard is loopback-only by default.** Existing setups that bind to 0.0.0.0 will keep working for the app, but the dashboard now refuses non-loopback requests unless you opt in with `WithAllowRemote()`.
5. **Library no longer installs signal handlers.** Pass `WithShutdownContext(ctx)` to release resources on shutdown; the host application owns the process lifecycle.
6. **/favicon.ico is on the default ignore list.** Add or replace via `WithIgnorePaths(...)`.

The [Upgrading from v0.2.1](README.md#upgrading-from-v021) section of the README has copy-paste migration snippets.

### Bug fixes since v0.2.1

- `WithDashboardPath` now works. The Preact bundle used to hard-code `/__viz/api` for every fetch and the static assets used absolute URLs, so a custom path loaded a blank shell. The UI now derives its API base at load time, and the route matcher requires a `/` boundary so `/__vizfoo` no longer falls into the dashboard ([#31](https://github.com/doganarif/GoVisual/issues/31)).
- Nested middleware traces were silently dropped. `StartTrace` looked up the wrong parent, so the first level of nesting vanished and every user trace under the profiler's root was lost.
- The profiler produced absurd memory numbers when a GC cycle ran during a request. The MemoryTotalAlloc delta used `MemStats.Alloc` (live heap, which shrinks after GC) and wrapped around uint64. Now uses monotonic `TotalAlloc`.
- Data race on the response writer. Status and body are now read through locked accessors that match the writer's own mutex, so leaked handler goroutines cannot race the middleware's post-handler read.
- Redis backend result ordering. `ZRevRange` order was thrown away by a map iteration in `getLogs`; results now stay aligned with the sorted set, and expired keys prune their own IDs from the index so it does not diverge from the key space.
- Capacity trims for SQL, Mongo, and Redis backends are now expressed as "keep the newest N" instead of "count then delete", so concurrent writes cannot leave the store above capacity.
- `EndProfiling` and `analyzeBottlenecks` now mutate the Metrics struct under the same lock that `RecordSQLQuery` and `RecordHTTPCall` hold, so a leaked recorder cannot race the teardown. `GetMetrics` returns a snapshot.
- SQL backends (Postgres, SQLite) now persist the v2 capture fields (Logs, PanicStack, PerformanceMetrics) via an `extras` JSON/JSONB column. Pre-v2 tables are migrated on open. A new persistence contract test in `store/storetest` prevents future backends from silently dropping these fields.
- Redis and MongoDB backends already persisted the full RequestLog via whole-struct serialization; verified via the new contract test.
- Dashboard SSE now pushes on store `Add` instead of polling every 2 seconds. Subscribing happens before the initial snapshot so an `Add` in that window is not missed.

### Community pull requests that landed

- WithConsoleLogging spirit is now covered by `govisual.SlogHandler` and `govisual.Event`.
- Multi-storage examples updated for the new module layout.
- Documentation folder pass to match the current API.

### Install

```bash
go get github.com/doganarif/govisual/v2
go get github.com/doganarif/govisual/mcp                # optional: MCP server
go get github.com/doganarif/govisual/telemetry          # optional: OpenTelemetry
go get github.com/doganarif/govisual/store/postgres     # or redis, sqlite, mongodb
```

### Thanks

To everyone who filed issues, opened pull requests, or used GoVisual in v1 and reported what did and did not work. Full list of contributors on the [repository page](https://github.com/doganarif/GoVisual/graphs/contributors).

## v0.2.x and earlier

See the [Git history](https://github.com/doganarif/GoVisual/commits/main) and [release notes](https://github.com/doganarif/GoVisual/releases) on GitHub for changes prior to v2.
