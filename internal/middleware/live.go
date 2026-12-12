package middleware

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"sync"
	"time"

	"github.com/doganarif/govisual/v3/internal/profiling"
	"github.com/doganarif/govisual/v3/store"
	"github.com/google/pprof/profile"
)

// Active requests live separately from persistent stores. Never share the
// mutable log being finalized, or read the application's header map live.
type Active struct {
	mu         sync.Mutex
	entries    map[string]*pending
	limit      int
	sample     bool
	lastSample time.Time
}
type pending struct {
	log       store.RequestLog
	writer    *responseWriter
	collector *LogCollector
	tracer    *RequestTracer
}
type Snapshot struct {
	store.RequestLog
	Live      bool
	CanSample bool
}

func NewActive(limit int, sample bool) *Active {
	return &Active{entries: make(map[string]*pending), limit: min(512, max(limit, 1)), sample: sample}
}

type tracker interface{ LiveTracker() *Active }

func begin(m PathMatcher, log *store.RequestLog, logs *LogCollector) *Active {
	cfg, ok := m.(tracker)
	if !ok {
		return nil
	}
	a := cfg.LiveTracker()
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.entries) >= a.limit {
		return nil
	}
	a.entries[log.ID] = &pending{log: *log, collector: logs}
	return a
}
func (a *Active) end(id string) {
	if a != nil {
		a.mu.Lock()
		delete(a.entries, id)
		a.mu.Unlock()
	}
}
func (a *Active) serve(h http.Handler, w *responseWriter, r *http.Request, log *store.RequestLog) {
	if a != nil {
		a.mu.Lock()
		p := a.entries[log.ID]
		p.writer = w
		p.tracer = GetTracer(r.Context())
		p.log.RequestBody = log.RequestBody
		a.mu.Unlock()
	}
	if (a != nil && a.sample) || profiling.LabelCPU(r.Context()) {
		pprof.Do(r.Context(), pprof.Labels("govisual.request", log.ID), func(ctx context.Context) {
			h.ServeHTTP(wrapResponseWriter(w), r.WithContext(ctx))
		})
		return
	}
	h.ServeHTTP(wrapResponseWriter(w), r)
}

// List includes payloads only for one explicitly selected request.
func (a *Active) List(id string) []Snapshot {
	out := []Snapshot{}
	if a == nil {
		return out
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for key, p := range a.entries {
		if id != "" && key != id {
			continue
		}
		l := p.log
		l.Duration = time.Since(l.Timestamp).Milliseconds()
		if id == "" {
			l.RequestHeaders = nil
			l.RequestBody = ""
			l.Query = ""
		} else {
			l.Logs = p.collector.Snapshot()
			if p.tracer != nil {
				l.MiddlewareTrace = p.tracer.Maps()
			}
		}
		if w := p.writer; w != nil && w.mu.TryLock() {
			if w.wroteHeader {
				l.StatusCode = w.statusCode
			}
			if id != "" {
				l.SetResponseHeaders(w.responseHeaders)
				if w.buffer != nil {
					l.ResponseBody = w.buffer.String()
				}
			}
			w.mu.Unlock()
		}
		out = append(out, Snapshot{l, true, a.sample})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.After(out[j].Timestamp) })
	return out
}

type Frame struct {
	Function string `json:"function"`
	File     string `json:"file"`
	Line     int64  `json:"line"`
}

// Stacks takes a process-wide goroutine sample. Only return frames matching
// this live request's label. Children may inherit labels, including workers.
func (a *Active) Stacks(id string) ([][]Frame, int) {
	if a == nil || !a.sample {
		return nil, 404
	}
	a.mu.Lock()
	if a.entries[id] == nil {
		a.mu.Unlock()
		return nil, 404
	}
	if time.Since(a.lastSample) < time.Second {
		a.mu.Unlock()
		return nil, 429
	}
	a.lastSample = time.Now()
	a.mu.Unlock()
	var b bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&b, 0); err != nil {
		return nil, 500
	}
	p, err := profile.Parse(&b)
	if err != nil {
		return nil, 500
	}
	out := [][]Frame{}
	for _, s := range p.Sample {
		labels := s.Label["govisual.request"]
		if len(labels) != 1 || labels[0] != id {
			continue
		}
		var stack []Frame
		for _, loc := range s.Location {
			for _, line := range loc.Line {
				if f := line.Function; f != nil && len(stack) < 48 {
					stack = append(stack, Frame{f.Name, filepath.Base(f.Filename), line.Line})
				}
			}
		}
		if len(stack) > 0 {
			out = append(out, stack)
		}
		if len(out) == 12 {
			break
		}
	}
	return out, 200
}
