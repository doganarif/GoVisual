![GoVisual — HTTP tracing for Go](.github/cover.png)

# GoVisual 3

**Debug Go HTTP requests and verify what changed after a fix.** Inspect running handlers, replay local scenarios and give your coding agent a regression test it can run.

Two checkout handlers return the same `200 paid`. One charges twice. GoVisual shows where their outbound calls diverge and checks the writes modeled by your fixture.

![The checkout demo moves from a lost reply to a duplicate write and finally a safe retry](docs/media/review.gif)

[Watch the 30-second demo](https://github.com/doganarif/GoVisual/releases/download/v3.1.0/govisual-3.mp4) · [Review your own handler](docs/behavior-review.md) · [Upgrade from v2](docs/migration-v3.md) · [API](docs/api-reference.md)

## Try it locally

With Go 1.24 or newer, run the example directly.

```sh
go run github.com/doganarif/govisual/v3/cmd/govisual@v3.1.0 demo
```

Open [localhost:8787/__viz/#review](http://127.0.0.1:8787/__viz/#review). Switch from **Retry** to **Stable key**. The second call reuses the first write. Drag the trace cursor to step through the attempts, then change the first reply to a timeout and run the experiment.

The payment service is simulated in memory. No account, model key, database or payment credentials are needed.

## See where a request spends its time

In the same demo, open [Flame graph](http://127.0.0.1:8787/__viz/#flame) and click `main.rankOffers` to zoom into the work behind a quote. Switch to **Timeline** to see how long authorization took and which calls ran in parallel. **Block at auth** shows exactly where the request stopped.

![A sampled checkout CPU flame graph with hot functions](docs/media/flame.png)

[Watch the 22-second walkthrough](https://github.com/doganarif/GoVisual/releases/download/v3.1.0/govisual-3-flame.mp4) · [Read the tracing guide](docs/middleware-tracing.md)

Use `WithTracing(true)` for named middleware, handlers and function spans. Enable `WithProfiling(true)` to also sample CPU stacks.

## Inspect your app

```sh
go get github.com/doganarif/govisual/v3
```

```go
package main

import (
    "fmt"
    "log"
    "net/http"

    "github.com/doganarif/govisual/v3"
)

func main() {
    mux := http.NewServeMux()
    mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) {
        fmt.Fprint(w, "hello")
    })
    log.Fatal(http.ListenAndServe("127.0.0.1:8080", govisual.Wrap(mux)))
}
```

Open [the inbox](http://127.0.0.1:8080/__viz/) and visit [/hello](http://127.0.0.1:8080/hello). The dashboard ships inside your Go binary.

- **Catch a stuck request.** Inspect it before the handler returns. Enable `WithStackSampling(true)` to sample goroutines carrying its request label.
- **Watch a stream.** With response capture enabled, follow SSE events, common model text deltas, tool names and reported token usage.
- **Trace the dependencies.** Connect SQL drivers, outbound HTTP clients and structured logs using the [capture adapters](docs/runtime.md). Compare the number of calls and their status sequence across requests.
- **Verify a change.** Register a [review suite](docs/behavior-review.md) with fresh handler factories and explicit expectations. Run the same suite from the dashboard, Go tests, CLI or MCP.

![A streaming request with a sampled Go stack before the handler returns](docs/media/live.png)

## Give your agent a reproducible case

Use **Copy for agent** on a request or **Agent brief** on a review. The review brief contains the failed check, fixture digest and call sequence. Your agent can use the CLI from a terminal or connect to the [optional MCP server](docs/claude-code.md).

```sh
go install github.com/doganarif/govisual/v3/cmd/govisual@v3.1.0
govisual skill
```

Try both implementations without a running server. The first command deliberately fails with exit code 1.

```sh
govisual verify -demo -variant retry > before.json
govisual verify -demo -variant stable-key > after.json
govisual diff before.json after.json
```

On your own app, replace `-demo` with `-url http://127.0.0.1:8080/__viz` and use the registered variant name. The [project skill](cmd/govisual/SKILL.md) walks a coding agent through reproduction, a focused fix and verification.

| Goal | Command |
| --- | --- |
| Find failures | `govisual inspect -url URL -errors` |
| Read a completed request profile | `govisual profile -url URL -id ID` |
| Find active handlers | `govisual inspect -url URL -live` |
| Start a fixture from captured traffic | `govisual capture -url URL -id ID > case.json` |
| Generate a test after reviewing the fixture | `govisual test -package main -factory newHandler case.json > case_test.go` |
| Write a CI summary | `govisual verify -url URL -variant current -markdown` |

## Local by default

GoVisual stores the last 100 completed requests in memory by default. Dashboard access is restricted to loopback. Body logging, live request replay, stack sampling and scenario execution are opt-in. Captured URLs, custom headers, logs and bodies may contain private data. Review exports before sharing them with an agent.

The review transport intercepts only the HTTP client injected into the handler. Isolate other dependencies yourself. Real request replay can repeat real writes.

## Documentation

[Installation](docs/installation.md) · [Configuration](docs/configuration.md) · [Dashboard](docs/dashboard.md) · [Storage](docs/storage-backends.md) · [OpenTelemetry](docs/opentelemetry.md) · [Examples](cmd/examples) · [Troubleshooting](docs/troubleshooting.md) · [Changelog](CHANGELOG.md)

Core depends on the Go standard library and `google/pprof`. MCP, telemetry and database drivers live in separate modules. Contributions are welcome. Read the [contributing guide](docs/contributing.md) and [MIT license](LICENSE.md).


### Featured In

- [**Applied Go Weekly**](https://newsletter.appliedgo.net/archive/2025-05-11-tuppers-formula/), May 2025
- [**GDG Berlin Golang Meetup**](https://www.youtube.com/watch?v=5ZbpWDnYxLM), talk: "Building GoVisual: Zero-Config HTTP Debugging in Go" (Jan 2026)
- [**Hacker News**](https://news.ycombinator.com/item?id=43884112), Show HN
- [**Golang Weekly (X)**](https://x.com/golangch/status/1918925327843422248), 9,100+ impressions

<!-- arif-signature:start -->

---

Built by [Arif Dogan](https://arif.sh), production AI and backend engineer.

I help SaaS teams ship production AI features, fast backends, and reliable developer tools.

[Work with me](https://arif.sh/work) | [Book a 30-min intro](https://calendar.superhuman.com/book/11SzDRA4zo8tuYoehO/A3kIl)

<!-- arif-signature:end -->
