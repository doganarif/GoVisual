package middleware

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// NextTiming splits a single, synchronous delegation. Multiple or unfinished
// calls have a count only, because their intervals can overlap.
type NextTiming struct {
	Before time.Duration `json:"before_ns"`
	Inside time.Duration `json:"inside_ns"`
	After  time.Duration `json:"after_ns"`
}

// TraceEntry represents a single trace entry in the middleware stack
type TraceEntry struct {
	StartNS    time.Duration `json:"start_ns"`
	File       string        `json:"file,omitempty"`
	Line       int           `json:"line,omitempty"`
	NextCalls  *int          `json:"next_calls,omitempty"`
	NextTiming *NextTiming   `json:"next_timing,omitempty"`
	Skipped    int           `json:"skipped,omitempty"`

	Name      string        `json:"name"`
	Type      string        `json:"type"` // "middleware", "handler", "sql", "http", "custom"
	StartTime time.Time     `json:"start_time"`
	EndTime   time.Time     `json:"end_time"`
	Duration  time.Duration `json:"duration"`
	Status    string        `json:"status"` // "running", "completed", "error"
	Error     string        `json:"error,omitempty"`
	Details   interface{}   `json:"details,omitempty"`
	Children  []TraceEntry  `json:"children,omitempty"`
}

// Each derived request context owns a cursor into the same bounded tree.
// Sibling goroutines start from their parent's node, never a global stack.
type RequestTracer struct {
	state *traceState
	path  []*traceNode
	base  int
	depth int
}

type traceState struct {
	mu      sync.Mutex
	roots   []*traceNode
	origin  time.Time
	end     time.Time
	count   int
	skipped int
}

type traceNode struct {
	entry              TraceEntry
	children           []*traceNode
	nextStart, nextEnd time.Time
}

const maxTraceEntries = 1024
const maxTraceDepth = 64

func NewRequestTracer(_ string) *RequestTracer {
	return &RequestTracer{state: &traceState{origin: time.Now()}}
}

func (rt *RequestTracer) parent() *traceNode {
	if len(rt.path) == 0 {
		return nil
	}
	return rt.path[len(rt.path)-1]
}

// addLocked attaches a node while holding state.mu.
func (rt *RequestTracer) addLocked(entry TraceEntry) *traceNode {
	s := rt.state
	if !s.end.IsZero() {
		return nil
	}
	if s.count >= maxTraceEntries || rt.depth+len(rt.path) >= maxTraceDepth || (len(rt.path) > 0 && rt.parent() == nil) {
		s.skipped++
		return nil
	}
	entry.StartNS = entry.StartTime.Sub(s.origin)
	n := &traceNode{entry: entry}
	if p := rt.parent(); p != nil {
		p.children = append(p.children, n)
	} else {
		s.roots = append(s.roots, n)
	}
	s.count++
	return n
}

// StartTrace and EndTrace are for sequential scopes within an internal example.
// Public instrumentation derives a distinct context for each scope instead.
func (rt *RequestTracer) StartTrace(name, typ string, details any) {
	rt.state.mu.Lock()
	defer rt.state.mu.Unlock()
	n := rt.addLocked(TraceEntry{Name: name, Type: typ, StartTime: time.Now(), Status: "running", Details: details})
	rt.path = append(rt.path, n)
}

func (rt *RequestTracer) EndTrace(err error) {
	rt.state.mu.Lock()
	defer rt.state.mu.Unlock()
	if len(rt.path) <= rt.base {
		return
	}
	finishNode(rt.parent(), err, time.Now())
	rt.path = rt.path[:len(rt.path)-1]
}

func finishNode(n *traceNode, err error, t time.Time) {
	if n == nil || n.entry.Status != "running" {
		return
	}
	e := &n.entry
	e.EndTime = t
	e.Duration = t.Sub(e.StartTime)
	e.Status = "completed"
	if err != nil {
		e.Status = "error"
		e.Error = err.Error()
	}
}

// Branch gives each scope its own parent pointer, including parallel children.
func (rt *RequestTracer) Branch(name, kind, file string, line int) *RequestTracer {
	rt.state.mu.Lock()
	defer rt.state.mu.Unlock()
	e := TraceEntry{Name: name, Type: kind, StartTime: time.Now(), Status: "running", File: file, Line: line}
	if kind == "middleware" {
		e.NextCalls = new(int)
	}
	node := rt.addLocked(e)
	if node == nil {
		return nil
	}
	return &RequestTracer{state: rt.state, path: []*traceNode{node}, base: 1, depth: rt.depth + len(rt.path)}
}

func (rt *RequestTracer) Finish(err error) {
	if rt == nil {
		return
	}
	rt.state.mu.Lock()
	defer rt.state.mu.Unlock()
	if rt.state.end.IsZero() {
		finishNode(rt.path[0], err, time.Now())
	}
}

func (rt *RequestTracer) BeginNext() {
	rt.state.mu.Lock()
	defer rt.state.mu.Unlock()
	n := rt.path[0]
	if rt.state.end.IsZero() && n.entry.NextCalls != nil {
		(*n.entry.NextCalls)++
		n.nextStart = time.Now()
	}
}

func (rt *RequestTracer) EndNext() {
	rt.state.mu.Lock()
	defer rt.state.mu.Unlock()
	if rt.state.end.IsZero() {
		rt.path[0].nextEnd = time.Now()
	}
}

func (rt *RequestTracer) record(name, typ string, details any, duration time.Duration, err error) {
	end := time.Now()
	entry := TraceEntry{Name: name, Type: typ, StartTime: end.Add(-duration), EndTime: end, Duration: duration, Status: "completed", Details: details}
	if err != nil {
		entry.Status = "error"
		entry.Error = err.Error()
	}
	rt.state.mu.Lock()
	defer rt.state.mu.Unlock()
	rt.addLocked(entry)
}

func (rt *RequestTracer) RecordSQL(query string, duration time.Duration, rows int, err error) {
	rt.record("SQL Query", "sql", map[string]any{"query": query, "rows": rows}, duration, err)
}
func (rt *RequestTracer) RecordHTTP(method, url string, duration time.Duration, status int, err error) {
	rt.record("HTTP "+method, "http", map[string]any{"method": method, "url": url, "status": status}, duration, err)
}
func (rt *RequestTracer) RecordCustom(name string, details interface{}) {
	rt.record(name, "custom", details, 0, nil)
}

func (rt *RequestTracer) Complete() {
	rt.state.mu.Lock()
	defer rt.state.mu.Unlock()
	rt.state.end = time.Now()
}

func snapshot(nodes []*traceNode, now time.Time, closed bool) []TraceEntry {
	out := make([]TraceEntry, len(nodes))
	for i, node := range nodes {
		e := node.entry
		if e.NextCalls != nil {
			calls := *e.NextCalls
			e.NextCalls = &calls
			if calls == 1 && !node.nextEnd.IsZero() && !e.EndTime.Before(node.nextEnd) {
				e.NextTiming = &NextTiming{Before: node.nextStart.Sub(e.StartTime), Inside: node.nextEnd.Sub(node.nextStart), After: e.EndTime.Sub(node.nextEnd)}
			}
		}
		if e.Status == "running" {
			e.Duration = now.Sub(e.StartTime)
			if closed {
				e.Status = "unfinished"
				e.EndTime = now
			}
		}
		if len(node.children) > 0 {
			e.Children = snapshot(node.children, now, closed)
		}
		out[i] = e
	}
	return out
}

func (rt *RequestTracer) GetTraces() []TraceEntry {
	s := rt.state
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.end
	if now.IsZero() {
		now = time.Now()
	}
	entries := snapshot(s.roots, now, !s.end.IsZero())
	if len(entries) > 0 {
		entries[0].Skipped = s.skipped
	}
	return entries
}

// Maps retains the historical millisecond duration on top-level entries.
// Precise monotonic offsets and nanosecond durations power the timeline.
func (rt *RequestTracer) Maps() []map[string]any {
	entries := rt.GetTraces()
	maps := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		m := map[string]any{"name": e.Name, "type": e.Type, "status": e.Status, "start_time": e.StartTime, "end_time": e.EndTime, "start_ns": e.StartNS, "duration": e.Duration.Milliseconds(), "duration_ns": e.Duration, "details": e.Details, "children": e.Children}
		if e.Error != "" {
			m["error"] = e.Error
		}
		if e.Skipped > 0 {
			m["skipped"] = e.Skipped
		}
		maps = append(maps, m)
	}
	return maps
}

// TracerContextKey is the public context key used to attach a *RequestTracer to a request context.
// External packages (e.g. internal/profiling) read this key, so it must remain exported.
type TracerContextKey struct{}

// MiddlewareStackKey is the context key user middleware can write to in order to surface
// custom middleware-stack information into the dashboard's "middleware trace" view.
// Expected value type: map[string]interface{} with a "stack" key whose value is
// []map[string]interface{}.
type MiddlewareStackKey struct{}

// RouteTraceKey is the context key user middleware can write to in order to attach
// a JSON-encoded route descriptor to the request log.
// Expected value type: string (JSON-encoded object).
type RouteTraceKey struct{}

// WithTracer adds a tracer to the context
func WithTracer(ctx context.Context, tracer *RequestTracer) context.Context {
	return context.WithValue(ctx, TracerContextKey{}, tracer)
}

// GetTracer gets the tracer from context
func GetTracer(ctx context.Context) *RequestTracer {
	if tracer, ok := ctx.Value(TracerContextKey{}).(*RequestTracer); ok {
		return tracer
	}
	return nil
}

// TraceMiddleware wraps a handler with automatic tracing
func TraceMiddleware(name string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tracer := GetTracer(r.Context())
			if tracer != nil {
				tracer.StartTrace(name, "middleware", nil)
				defer tracer.EndTrace(nil)
			}
			next.ServeHTTP(w, r)
		})
	}
}
