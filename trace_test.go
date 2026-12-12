package govisual

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/doganarif/govisual/v3/internal/middleware"
	"github.com/doganarif/govisual/v3/internal/profiling"
	"github.com/doganarif/govisual/v3/store"
)

func traceChildren(t *testing.T, st store.Store) []middleware.TraceEntry {
	t.Helper()
	l := st.GetAll()[0]
	if len(l.MiddlewareTrace) != 1 {
		t.Fatalf("expected one root, got %v", l.MiddlewareTrace)
	}
	root := l.MiddlewareTrace[0]
	if ns, ok := root["duration_ns"].(time.Duration); !ok || root["duration"] != ns.Milliseconds() {
		t.Fatalf("inconsistent units: %+v", root)
	}
	return root["children"].([]middleware.TraceEntry)
}

func TestTraceDelegation(t *testing.T) {
	for _, count := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			st := store.NewMemory(1)
			calls, constructed := 0, 0
			chain := TraceMiddleware("cache", func(next http.Handler) http.Handler {
				constructed++
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					for i := 0; i < count; i++ {
						next.ServeHTTP(w, r)
					}
					Event(r.Context(), "finished")
				})
			})(TraceHandler("lookup", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ })))
			h := Wrap(chain, WithStore(st), WithTracing(true))
			for range 2 {
				h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/item", nil))
			}
			if constructed != 1 || calls != 2*count {
				t.Fatal(constructed, calls)
			}
			if st.GetAll()[0].PerformanceMetrics != nil {
				t.Fatal("tracing started a profiler")
			}
			m := traceChildren(t, st)[0]
			if m.Type != "middleware" || m.Name != "cache" || m.File != "trace_test.go" || m.Line == 0 || m.NextCalls == nil || *m.NextCalls != count ||
				m.Status != "completed" || len(m.Children) != count+1 || m.Children[count].Name != "finished" {
				t.Fatalf("middleware: %+v", m)
			}
			if count == 1 {
				timing := m.NextTiming
				if timing == nil || timing.Before+timing.Inside+timing.After != m.Duration || timing.Inside < m.Children[0].Duration || m.Children[0].Name != "lookup" {
					t.Fatal(m, timing)
				}
			} else if m.NextTiming != nil {
				t.Fatal("ambiguous delegation split")
			}
		})
	}
}

func TestParallelTraceContexts(t *testing.T) {
	st := store.NewMemory(1)
	started := make(chan struct{}, 2)
	proceed := make(chan struct{})
	var wg sync.WaitGroup
	h := Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{"price", "stock"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = TraceFunc(r.Context(), name, func(ctx context.Context) error {
					started <- struct{}{}
					<-proceed
					Event(ctx, name+" event")
					return nil
				})
			}()
		}
		<-started
		<-started
		tracer := middleware.GetTracer(r.Context())
		running := tracer.GetTraces()[0].Children
		close(proceed)
		wg.Wait()
		if len(running) != 2 || running[0].Status != "running" || running[1].Status != "running" || len(running[0].Children) != 0 {
			t.Fatal(running)
		}
	}), WithStore(st), WithTracing(true))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/item", nil))
	children := traceChildren(t, st)
	if len(children) != 2 || children[0].EndTime.Before(children[1].StartTime) {
		t.Fatal(children)
	}
	for _, c := range children {
		if c.Type != "function" || c.Status != "completed" || len(c.Children) != 1 || c.Children[0].Name != c.Name+" event" || c.StartNS > c.Children[0].StartNS {
			t.Fatal(c)
		}
	}
}

func TestTraceFuncErrorAndPanic(t *testing.T) {
	st := store.NewMemory(1)
	failure := errors.New("sensitive value")
	h := Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := TraceFunc(r.Context(), "fail", func(context.Context) error { return failure }); err != failure {
			t.Fatal(err)
		}
		defer func() {
			if recover() != failure {
				t.Fatal("changed panic")
			}
		}()
		_ = TraceFunc(r.Context(), "panic", func(context.Context) error { panic(failure) })
	}), WithTracing(true), WithStore(st))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	children := traceChildren(t, st)
	if len(children) != 2 || children[0].Status != "error" || children[1].Status != "error" {
		t.Fatal(children)
	}
	data, _ := json.Marshal(children)
	if strings.Contains(string(data), failure.Error()) {
		t.Fatal(string(data))
	}
	ctx := context.Background()
	calls := 0
	if err := TraceFunc(ctx, "outside", func(got context.Context) error {
		calls++
		if got != ctx {
			t.Error("changed context")
		}
		return failure
	}); err != failure || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestStandaloneTraceIO(t *testing.T) {
	st := store.NewMemory(1)
	transport := WrapTransport(transportFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	}))
	h := Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = TraceFunc(r.Context(), "work", func(ctx context.Context) error {
			profiling.RecordSQL(ctx, "sensitive SQL", time.Nanosecond, 0, errors.New("sensitive error"))
			req, _ := http.NewRequestWithContext(ctx, "GET", "https://example.test/sensitive", nil)
			res, err := transport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			return nil
		})
	}), WithTracing(true), WithStore(st))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	events := traceChildren(t, st)[0].Children
	if len(events) != 2 || events[0].Type != "sql" || events[0].Status != "error" || events[1].Name != "HTTP GET" {
		t.Fatal(events)
	}
	data, _ := json.Marshal(events)
	if strings.Contains(string(data), "sensitive") {
		t.Fatal(string(data))
	}
}
