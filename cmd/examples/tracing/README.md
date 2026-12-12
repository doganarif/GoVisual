# Trace a local HTTP handler

From this directory run `go run .` with CGO and a C compiler available for SQLite. Visit the endpoints below, then select a request in [Flame graph → Timeline](http://127.0.0.1:8090/__viz/#flame).

| Request | What to inspect |
| --- | --- |
| [Home](http://127.0.0.1:8090/) | Logging, authorization and an application event |
| [List users](http://127.0.0.1:8090/api/users) | A SQLite query under the `getUsers` function |
| [Blocked request](http://127.0.0.1:8090/api/users?blocked=1) | Authorization returns 403 before calling the handler |
| [Slow operation](http://127.0.0.1:8090/api/slow) | Three measured waits in sequence |
| [External call](http://127.0.0.1:8090/api/external) | A local transport fixture with an HTTP span |

The server uses an in-memory database and never contacts the example hostname. Sleeping and short handlers may produce no CPU samples. For CPU-heavy work, try the [checkout demo and instrumentation guide](../../../docs/middleware-tracing.md).
