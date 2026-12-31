# Migrate from GoVisual 2

The v3 core and its add-ons share the same request and store types. Upgrade imports in one change. Existing v2 applications can keep using their pinned versions.

| Module | Previous suffix | New import |
| --- | --- | --- |
| Core | /v2 | `github.com/doganarif/govisual/v3` |
| Store interfaces | /v2/store | `github.com/doganarif/govisual/v3/store` |
| MCP | /mcp | `github.com/doganarif/govisual/mcp/v2` |
| PostgreSQL | /store/postgres | `github.com/doganarif/govisual/store/postgres/v2` |
| Redis | /store/redis | `github.com/doganarif/govisual/store/redis/v2` |
| SQLite | /store/sqlite | `github.com/doganarif/govisual/store/sqlite/v2` |
| MongoDB | /store/mongodb | `github.com/doganarif/govisual/store/mongodb/v2` |
| Telemetry | /telemetry | unchanged |

1. Update imports, then run `go mod tidy` and `go test ./...`. Core requires Go 1.24 or newer. MCP, telemetry and the examples require Go 1.25 or newer.
2. Keep your existing `govisual.Wrap` configuration. `WrapTransport` now accepts variadic options. If you assigned it to a fixed function type, adapt it with `func(rt http.RoundTripper) http.RoundTripper { return govisual.WrapTransport(rt) }`. Use named fields for `store.HTTPCall` literals.
3. Review capture policy. Profiled outbound headers are now captured with standard credential headers redacted. Body logging, stack samples, registered review suites and live replay require explicit configuration.
4. Requests appear in the inbox while active. Persistent stores still receive a single final record. The transient list holds at most 512 simultaneous requests, bounded by the configured request capacity. Excess traffic still completes normally.
5. The dashboard exposes a loopback-only review endpoint if configured. The MCP add-on accepts the same suite as a separate option. Test handlers must inject isolated dependencies.

Read the [behavior review guide](behavior-review.md) to add your first case. See the [v2 documentation](https://github.com/doganarif/GoVisual/tree/v2.0.1) for older projects.
