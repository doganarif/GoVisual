# Trace one Go request

Run `go run github.com/doganarif/govisual/v3/cmd/govisual@v3.1.0 demo` and open [Flame graph](http://127.0.0.1:8787/__viz/#flame). The demo records a real local request at startup. **Run checkout** repeats a time-bounded calculation with a local inventory fixture. **Block at auth** runs the same chain with a simulated denial.

![CPU samples and hot functions for the checkout handler](media/flame.png)

## Two ways to read the same request

**CPU flame** groups Go CPU samples by call stack, with the caller underneath its callees. A wide frame received a large share of the samples. Horizontal position has no time meaning. Hover over a frame for the function, source lines, caller, total and self time. The table aggregates self time across stack paths. Selecting a row opens the path with the most self time. **Full stack** restores the common prefix and wrapper frames hidden in the compact graph.

**Timeline** places each recorded call at its start time. Sibling calls can overlap on separate rows. In the demo, `checkInventory` runs alongside `priceCart` inside `buildQuote`. The start-ordered table names each call's parent. Self time excludes the union of direct child intervals so that parallel calls count once. Uninstrumented work and waits can appear in self time.

![The checkout timeline with a breakdown for each middleware](media/timeline.png)

Click a frame to zoom, then use its ancestors or **Reset zoom** to return. Search by function, package, file or span kind. Press Enter or Shift+Enter to jump through matches, including folded frames. Use Escape to clear a query or return to the original view. The request selector stays on the selected capture as new traffic arrives.

## Add a timeline to your service

Build middleware once, inside the outer `Wrap`. Use stable names such as route patterns. The dashboard and local tools display the names you supply.

```go
package main

import (
    "context"
    "log"
    "net/http"
    "time"

    gv "github.com/doganarif/govisual/v3"
)

func gate(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Query().Get("blocked") == "1" {
            gv.Event(r.Context(), "Access denied")
            http.Error(w, "demo denied", http.StatusForbidden)
            return
        }
        next.ServeHTTP(w, r)
    })
}

func main() {
    endpoint := gv.TraceHandler("quote", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        err := gv.TraceFunc(r.Context(), "loadPrices", func(ctx context.Context) error {
            gv.Event(ctx, "Cache miss")
            select {
            case <-ctx.Done():
                return ctx.Err()
            case <-time.After(25 * time.Millisecond):
                return nil
            }
        })
        if err != nil {
            http.Error(w, "interrupted", http.StatusServiceUnavailable)
            return
        }
        w.WriteHeader(http.StatusNoContent)
    }))
    mux := http.NewServeMux()
    mux.Handle("GET /quote", gv.TraceMiddleware("gate", gate)(endpoint))
    app := gv.Wrap(mux, gv.WithTracing(true))
    log.Fatal(http.ListenAndServe("127.0.0.1:8080", app))
}
```

Visit [the handler](http://127.0.0.1:8080/quote) and [the blocked path](http://127.0.0.1:8080/quote?blocked=1). Open [the timeline](http://127.0.0.1:8080/__viz/#flame). You can also select a running request in **Inbox → Trace**. The registration line is shown for handlers and middleware. A function span points to the line that called `TraceFunc`.

- With a single synchronous `next` call, **Middleware** reports the time before, inside and after it. Zero calls on a completed middleware show **Stopped here**, including cache hits that return 200. Multiple calls show the count. Middleware must forward the request context to preserve attribution.
- Pass the child context to nested functions, goroutines, `Event`, instrumented SQL queries and outbound requests. Wait for the work you want measured before returning. Open spans at request completion are marked unfinished.
- `TraceFunc` returns the original error. It records a failure state without copying the returned error text. Panics keep unwinding. Standard request panic capture still applies.
- [WrapDriver and WrapTransport](runtime.md) add I/O timing under the current span. Standalone tracing omits SQL text, outbound URLs and payloads. Full profiling can retain additional request data.
- The trace is limited to 1,024 entries and 64 levels per request. A warning reports skipped entries. Sampling and ignored paths still apply. Without tracing or profiling, wrappers pass calls through.

## Collect CPU samples

Replace `gv.WithTracing(true)` with the following options for the outer wrapper.

```go
app := gv.Wrap(mux, gv.WithProfiling(true), gv.WithProfileType(gv.ProfileCPU))
```

Profiling already includes the timeline. GoVisual filters CPU samples by the selected request's pprof label. The sampler sees running code, including functions without explicit spans. It can miss short calls, sleeping handlers and work handed to pre-existing workers without the label. Go supports one CPU capture per process at a time. Concurrent requests can still have timelines. The default 10 ms profile threshold affects retention. Capturing and flushing a CPU profile adds overhead even for short requests. Use it selectively during development.

CPU time and elapsed time can differ in either direction. A waiting request can have no samples. Parallel CPU work can consume more CPU time than the wall duration. The demo uses local fixtures and measurements vary by machine.

## Share a diagnostic

**Copy for agent** puts JSON on the local clipboard with timings, outcomes, up to 20 hot functions and a representative stack for each. To read a completed trace and the full sampled CPU tree from a terminal, run these commands using the request ID returned by `inspect`.

```sh
go install github.com/doganarif/govisual/v3/cmd/govisual@v3.1.0
govisual inspect -url http://127.0.0.1:8787/__viz
govisual profile -url http://127.0.0.1:8787/__viz -id ID
```

The CLI reads `GET /api/profile?id=ID` under the dashboard mount. All report durations and offsets are nanoseconds. CPU nodes contain inclusive `value`, exclusive `self`, sample count and children when present. The CPU tree can be absent or have zero samples. The profile report omits headers, bodies, route URLs, SQL text, event attributes and error messages. Review span names, source identifiers and event names before sharing.
