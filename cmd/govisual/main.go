// Command govisual runs an offline demo and reviews instrumented local apps.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime/pprof"
	"strings"
	"time"

	gv "github.com/doganarif/govisual/v3"
	"github.com/doganarif/govisual/v3/internal/checkout"
	"github.com/doganarif/govisual/v3/internal/dashboard"
	"github.com/doganarif/govisual/v3/review"
	"github.com/doganarif/govisual/v3/store"
)

const usage = `govisual 3
  demo      [-addr 127.0.0.1:8787]                Start the offline checkout lab
  verify    (-demo | -url URL) [-variant NAME] [-case NAME] [-markdown]
  diff      before.json after.json               Compare single-variant snapshots
  inspect   -url URL [-id ID | -live | -errors]  Read request summaries as JSON
  profile   -url URL -id ID                      Read the execution trace and sampled CPU tree
  capture   -url URL -id ID [-bodies]            Export an unverified case template
  test      [-package main] [-factory newHandler] case.json   Generate a Go test
  skill                                           Print the project skill
URL is the loopback dashboard URL, including its mount path.
verify exits 0 for passing checks, 1 for failed checks and 2 for errors or exploration.
JSON goes to stdout. Never pipe captured traffic into a shell.`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
func run(args []string, out, diagnostics io.Writer) int {
	fail := func(err any) int { fmt.Fprintln(diagnostics, err); return 2 }
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		return 0
	}
	cmd := args[0]
	if cmd == "version" || cmd == "--version" {
		fmt.Fprintln(out, "govisual 3.0.0")
		return 0
	}
	if cmd == "diff" {
		ok, err := diff(args[1:], out)
		if err != nil {
			return fail(err)
		}
		if !ok {
			return 1
		}
		return 0
	}
	if cmd == "test" {
		if err := generate(args[1:], out, diagnostics); err != nil {
			return fail(err)
		}
		return 0
	}
	if cmd == "skill" {
		fmt.Fprint(out, skill)
		return 0
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(diagnostics)
	var target, id, addr string
	var q review.Query
	var offline, md, live, onlyErrors, bodies bool
	if cmd != "demo" {
		fs.StringVar(&target, "url", "", "local dashboard URL")
	}
	switch cmd {
	case "demo":
		fs.StringVar(&addr, "addr", "127.0.0.1:8787", "loopback IP:port")
	case "verify":
		fs.BoolVar(&offline, "demo", false, "use the offline checkout example")
		fs.StringVar(&q.Variant, "variant", "", "registered handler")
		fs.StringVar(&q.Case, "case", "", "registered scenario")
		fs.StringVar(&q.Fault, "fault", "", "explore 500, 429, timeout or delay")
		fs.BoolVar(&md, "markdown", false, "render a Markdown summary")
	case "inspect", "capture", "profile":
		fs.StringVar(&id, "id", "", "request ID")
		if cmd == "inspect" {
			fs.BoolVar(&live, "live", false, "active requests")
			fs.BoolVar(&onlyErrors, "errors", false, "failed requests")
		} else if cmd == "capture" {
			fs.BoolVar(&bodies, "bodies", false, "include sensitive captured bodies in local template")
		}
	default:
		return fail(usage)
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		return fail(usage)
	}
	if cmd == "demo" {
		return fail(serve(addr, out))
	}
	if (target != "") == offline {
		return fail("choose exactly one of -url or -demo")
	}
	var report review.Report
	if cmd == "verify" {
		var err error
		if offline {
			report, err = checkout.Suite().Run(context.Background(), q)
		} else {
			err = fetch(target, "review", q, &report)
		}
		if err != nil {
			return fail(err)
		}
		if report.Version != 1 || len(report.Runs) == 0 {
			return fail("incomplete review response")
		}
		if md {
			_, err = fmt.Fprint(out, report.Markdown())
		} else {
			err = json.NewEncoder(out).Encode(report)
		}
		if err != nil {
			return fail(err)
		}
		if q.Fault != "" || report.Fault != "" {
			return 2
		}
		if !report.Passed() {
			return 1
		}
		return 0
	}
	if cmd == "profile" {
		if id == "" {
			return fail("profile requires -id")
		}
		var result dashboard.RequestProfile
		if err := fetchID(target, "profile", id, nil, &result); err != nil {
			return fail(err)
		}
		if result.ID != id {
			return fail("profile ID mismatch")
		}
		if err := json.NewEncoder(out).Encode(result); err != nil {
			return fail(err)
		}
		return 0
	}
	endpoint := "requests"
	if live {
		endpoint = "live"
	}
	var logs []store.RequestLog
	if err := fetch(target, endpoint, nil, &logs); err != nil {
		return fail(err)
	}
	rows := []map[string]any{}
	for _, l := range logs {
		if (id != "" && id != l.ID) || (onlyErrors && l.StatusCode < 400 && l.Error == "" && l.PanicStack == "") {
			continue
		}
		if cmd == "capture" {
			if id == "" {
				return fail("capture requires -id")
			}
			c, err := template(l, bodies)
			if err != nil {
				return fail(err)
			}
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			if err := enc.Encode(c); err != nil {
				return fail(err)
			}
			return 0
		}
		row := map[string]any{"id": l.ID, "method": l.Method, "path": l.Path, "status": l.StatusCode, "ms": l.Duration, "live": live, "panic": l.PanicStack != ""}
		if m := l.PerformanceMetrics; m != nil {
			row["sql_count"] = len(m.SQLQueries)
			row["outbound_count"] = len(m.HTTPCalls)
		}
		rows = append(rows, row)
	}
	if cmd == "capture" || id != "" && len(rows) == 0 {
		return fail("request not found")
	}
	if err := json.NewEncoder(out).Encode(rows); err != nil {
		return fail(err)
	}
	return 0
}

func template(l store.RequestLog, bodies bool) (review.Case, error) {
	c := review.Case{Name: "captured", Method: l.Method, Path: l.Path, Calls: []review.Reply{}}
	if l.RawPath != "" {
		c.Path = l.RawPath
	}
	if bodies {
		c.Body = l.RequestBody
	}
	if m := l.PerformanceMetrics; m != nil {
		for _, call := range m.HTTPCalls {
			u, err := url.Parse(call.URL)
			if err != nil {
				return c, errors.New("invalid captured URL")
			}
			u.User = nil
			u.RawQuery = ""
			u.Fragment = ""
			u.ForceQuery = false
			f := review.Reply{Method: call.Method, URL: u.String(), Status: call.Status, Timeout: call.Status == 0}
			if bodies && call.ResponseBody != nil {
				if call.ResponseBodyTruncated {
					return c, errors.New("truncated dependency response")
				}
				f.Body = *call.ResponseBody
			}
			c.Calls = append(c.Calls, f)
		}
	}
	if strings.HasSuffix(c.Body, "...[truncated by govisual]") {
		return c, errors.New("truncated input")
	}
	return c, nil
}

func fetch(target, path string, payload, dest any) error {
	return fetchID(target, path, "", payload, dest)
}

func fetchID(target, path, id string, payload, dest any) error {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !net.ParseIP(u.Hostname()).IsLoopback() && u.Hostname() != "localhost" {
		return errors.New("use a loopback http dashboard, e.g. http://127.0.0.1:8787/__viz")
	}
	if u.Hostname() == "localhost" {
		port := u.Port()
		u.Host = "127.0.0.1"
		if port != "" {
			u.Host += ":" + port
		}
	}
	u = u.JoinPath("api", path)
	if id != "" {
		u.RawQuery = url.Values{"id": {id}}.Encode()
	}
	method := "GET"
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		method = "POST"
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, u.String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 35 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("dashboard returned HTTP %d for %s", res.StatusCode, path)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (32<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 32<<20 {
		return errors.New("dashboard response exceeds 32 MiB")
	}
	return json.Unmarshal(data, dest)
}

func serve(addr string, out io.Writer) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("demo requires a loopback IP and port")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	app, err := demoHandler()
	if err != nil {
		return err
	}
	// Prime the demo with a real, local request so the graph opens with data.
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/checkout", nil))
	server := http.Server{Handler: app, ReadHeaderTimeout: 5 * time.Second}
	fmt.Fprintf(out, "Open http://%s/__viz/#review\n", ln.Addr())
	return server.Serve(ln)
}

func demoHandler() (http.Handler, error) {
	mux := http.NewServeMux()
	mux.Handle("POST /checkout", checkoutTrace())
	mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		// Select the exact stream started by this tab even with concurrent demos.
		if id, ok := pprof.Label(r.Context(), "govisual.request"); ok {
			w.Header().Set("X-GoVisual-Request-ID", id)
		}
		for i, token := range strings.Fields("This is an offline stream of synthetic tokens from a local Go handler.") {
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", i, token)
			if http.NewResponseController(w).Flush() != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/__viz/#review", 302) })
	suite := checkout.Suite()
	if _, err := suite.Run(context.Background(), review.Query{}); err != nil {
		return nil, err
	}
	app := gv.Wrap(mux, gv.WithReview(suite), gv.WithProfiling(true), gv.WithProfileType(gv.ProfileCPU|gv.ProfileGoroutine), gv.WithStackSampling(true), gv.WithResponseBodyLogging(true))
	profiling := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/checkout" {
			switch r.Header.Get("Sec-Fetch-Site") {
			case "cross-site", "same-site":
				http.Error(w, "use the local demo", 403)
				return
			}
			select {
			case profiling <- struct{}{}:
				defer func() { <-profiling }()
			default:
				http.Error(w, "checkout in progress", 429)
				return
			}
		}
		// Only the built-in demo can offer the synthetic traffic button.
		if r.URL.Path == "/__viz/api/requests" {
			w.Header().Set("X-GoVisual-Demo", "checkout")
		}
		app.ServeHTTP(w, r)
	}), nil
}
