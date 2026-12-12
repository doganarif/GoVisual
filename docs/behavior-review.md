# Behavior review

A review runs the same inputs through one or more fresh Go handlers. You choose the expected response and which simulated dependency replies record a write. The dashboard, CLI, MCP tool and Go tests share the same runner.

![GoVisual showing two writes despite HTTP 200](media/checkout.png)

## Run the checkout example

```sh
go install github.com/doganarif/govisual/v3/cmd/govisual@v3.0.0
govisual demo
```

Open [the review](http://127.0.0.1:8787/__viz/#review). The CLI pre-runs all 12 combinations in memory. The example uses its own transport, with no payment credentials or external payment calls.

Select **Lost reply**. The first call records a payment, then the gateway returns 504.

| Handler | Response | Attempts | Simulated writes | Why |
| --- | --- | ---: | ---: | --- |
| Original | 502 | 1 | 1 | The caller sees an error |
| Retry | 200 | 2 | 2 | Each attempt used a different key |
| Stable key | 200 | 2 | 1 | The provider reused the first write |

Use **Compared with** to change the reference handler. GoVisual looks for the first difference between the selected handler and that reference. It initially favors a reference with an identical response and a different write count.

Press **Play trace** or drag the cursor under **Execution trace**. Playback uses the recorded timings and sends no new requests. Short traces play in slow motion. Select an outbound call to see its start, duration, end and per-run key label. The write happens when the fixture accepts the call, before the simulated delay. K1 and K2 are per-run labels, never raw keys. The response digest covers the exact bytes emitted by the handler. Two identical digests can hide different side effects.

Use **First dependency reply** to try HTTP 500, HTTP 429, a timeout or 500 ms of additional latency. Run the experiment, then return to **Fixture default** and run the suite again. A fault experiment never certifies a fix.

## Register your own handler

This complete example checks a local service that calls a catalog. Start a Go module, add `github.com/doganarif/govisual/v3`, then save this as `main.go`.

```go
package main

import (
    "fmt"
    "log"
    "net/http"

    "github.com/doganarif/govisual/v3"
    "github.com/doganarif/govisual/v3/review"
)

const catalog = "https://catalog.example/stock"

func newHandler(client *http.Client) http.Handler {
    mux := http.NewServeMux()
    mux.HandleFunc("GET /stock", func(w http.ResponseWriter, r *http.Request) {
        req, _ := http.NewRequestWithContext(r.Context(), "GET", catalog, nil)
        resp, err := client.Do(req)
        if err != nil {
            http.Error(w, "unavailable", http.StatusBadGateway)
            return
        }
        defer resp.Body.Close()
        if resp.StatusCode != http.StatusOK {
            http.Error(w, "unavailable", http.StatusBadGateway)
            return
        }
        fmt.Fprint(w, "available")
    })
    return mux
}

func main() {
    expected := "available"
    suite := &review.Suite{
        Variants: []review.Variant{{Name: "current", New: newHandler}},
        Cases: []review.Case{{
            Name: "in-stock", Method: "GET", Path: "/stock",
            Calls: []review.Reply{{Method: "GET", URL: catalog, Status: 200}},
            Want: review.Expect{Status: 200, Body: &expected, MaxCalls: 1},
        }},
    }
    // Register the test factory separately from the application's live routes.
    app := govisual.Wrap(http.NotFoundHandler(), govisual.WithReview(suite))
    log.Fatal(http.ListenAndServe("127.0.0.1:8080", app))
}
```

Run `go run .` and open [Behavior review](http://127.0.0.1:8080/__viz/#review). Click **Run suite**. The example intentionally only exposes the dashboard. For your own server, replace `http.NotFoundHandler()` with your regular application.

A variant builds a fresh handler using the provided HTTP client. The transport matches each call by method and exact URL in order. It blocks unrecognized calls, never follows redirects and allows unused trailing replies. It does not match request bodies. Run independent sequential scenarios when concurrent calls would arrive in an unpredictable order.

Only the injected client is intercepted. Use isolated databases, clocks, files, queues and other clients. The runner executes application code in-process. Context cancellation is cooperative. Never register a factory that can write to a real service.

## Capture a starting point and generate a test

Find the request on an instrumented application using the inbox or CLI. Outbound calls need profiling, `WrapTransport` and the incoming context. Use a zero profiling threshold when short requests matter.

```sh
govisual inspect -url http://127.0.0.1:8080/__viz -errors
govisual capture -url http://127.0.0.1:8080/__viz -id REQUEST_ID > case.json
```

The template omits headers, query strings and bodies by default. Names and paths can still identify people. The optional `-bodies` flag includes the captured input and dependency response bodies where available. Review every field locally. Restore required parameters with synthetic data, set `want.status`, and mark only deliberate modeled effects with `commit: true`. A status of zero intentionally prevents running a new template as an assertion. A zero outbound status becomes a simulated timeout, so review the original cause.

For the catalog example, save this reviewed fixture as `case.json`.

```json
{
  "name": "in-stock",
  "method": "GET",
  "path": "/stock",
  "calls": [{"method": "GET", "url": "https://catalog.example/stock", "status": 200}],
  "want": {"status": 200, "body": "available", "writes": 0, "max_calls": 1}
}
```

```sh
govisual test -package main -factory newHandler case.json > stock_test.go
go test ./...
```

This generates a complete test for an existing `func(*http.Client) http.Handler`. Review the embedded fixture before committing. Rename the generated test function when adding several tests to one package.

## Compare runs across a restart

```sh
govisual verify -url http://127.0.0.1:8080/__viz -variant current > before.json
# Change your handler and restart the local app.
govisual verify -url http://127.0.0.1:8080/__viz -variant current > after.json
govisual diff before.json after.json
```

Each file must contain one result per case. Changed inputs, different expectations, missing cases and experiments are inconclusive. The diff ignores timing jitter and reports the first changed observation per case. It compares key reuse, not secret values. A passing result means the new run satisfied the declared checks. Other differences still warrant review.

| Exit | Meaning |
| ---: | --- |
| 0 | All selected expectations passed |
| 1 | At least one expectation failed |
| 2 | Invalid input, unavailable service, incomparable reports or an exploratory fault |

For a CI summary, run `govisual verify -url "$DASHBOARD" -variant current -markdown >> "$GITHUB_STEP_SUMMARY"` against an isolated test server. CI preserves the exit status. The report excludes raw paths, payloads and credentials. Use the job summary to inspect the result without posting comments.

## Effects and limits

- Each `commit` increments the fixture ledger. Repeated nonempty Idempotency-Key values on the same method and URL reuse a write. Missing keys always create another write. The ledger describes the fixture only.
- By default the expected number of writes is zero. A zero `max_calls` skips the optional call budget. Unexpected calls still fail. Body checks are exact when specified.
- The runner accepts up to 256 case and variant combinations, 64 scripted replies per case and 2,000 ms of configured delay per reply. The dashboard and MCP pass a 30-second context. Only one review per suite runs concurrently.
- The dashboard keeps the last full review in memory. Export JSON before restarting. Avoid sharing raw JSON without checking case names, paths, hostnames and digests.
- The CLI accepts local HTTP dashboards on loopback and ignores proxies and redirects. For protected dashboards use the authenticated browser. No CLI credentials are stored.
- Dashboard review and goroutine sampling are disabled when remote access is enabled. MCP requires separate registration with `gvmcp.WithReview(suite)`.
