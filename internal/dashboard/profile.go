package dashboard

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/doganarif/govisual/v3/internal/middleware"
	"github.com/doganarif/govisual/v3/internal/profiling"
	"github.com/doganarif/govisual/v3/store"
)

// RequestProfile is the small, read-only view for local tools. Keep this an
// allowlist. In particular, never attach the raw RequestLog or trace Details.
type RequestProfile struct {
	ID      string                    `json:"request_id"`
	Status  int                       `json:"status"`
	Wall    time.Duration             `json:"wall_ns"`
	Trace   []ProfileSpan             `json:"trace,omitempty"`
	Skipped int                       `json:"skipped,omitempty"`
	CPU     *profiling.FlameGraphNode `json:"cpu,omitempty"`
}

type ProfileSpan struct {
	Name      string                 `json:"name"`
	Kind      string                 `json:"type"`
	Status    string                 `json:"status"`
	File      string                 `json:"file,omitempty"`
	Line      int                    `json:"line,omitempty"`
	Start     time.Duration          `json:"start_ns"`
	Duration  time.Duration          `json:"duration_ns"`
	NextCalls *int                   `json:"next_calls,omitempty"`
	Timing    *middleware.NextTiming `json:"next_timing,omitempty"`
	Children  []ProfileSpan          `json:"children,omitempty"`
}

// Only the historical top-level "duration" uses milliseconds. Normalize all
// times to nanoseconds, including records decoded by a persistent store.
func profileSpans(log *store.RequestLog) ([]ProfileSpan, int, error) {
	if len(log.MiddlewareTrace) == 0 {
		return nil, 0, nil
	}
	b, err := json.Marshal(log.MiddlewareTrace)
	if err != nil {
		return nil, 0, err
	}
	var raw []struct {
		middleware.TraceEntry
		NS *time.Duration `json:"duration_ns"`
	}
	if err = json.Unmarshal(b, &raw); err != nil {
		return nil, 0, err
	}
	var roots []middleware.TraceEntry
	skipped := 0
	for _, root := range raw {
		root.Duration *= time.Millisecond
		if root.NS != nil {
			root.Duration = *root.NS
		}
		skipped += root.Skipped
		roots = append(roots, root.TraceEntry)
	}
	return reportSpans(roots), skipped, nil
}

func reportSpans(entries []middleware.TraceEntry) []ProfileSpan {
	var out []ProfileSpan
	for _, e := range entries {
		out = append(out, ProfileSpan{
			Name: e.Name, Kind: e.Type, Status: e.Status, File: e.File, Line: e.Line,
			Start: e.StartNS, Duration: e.Duration, NextCalls: e.NextCalls, Timing: e.NextTiming,
			Children: reportSpans(e.Children),
		})
	}
	return out
}

func (h *Handler) cpuProfile(id string, log *store.RequestLog) []byte {
	if h.profiler != nil {
		if m, ok := h.profiler.GetMetrics(id); ok && len(m.CPUProfile) > 0 {
			return m.CPUProfile
		}
	}
	if log != nil && log.PerformanceMetrics != nil {
		return log.PerformanceMetrics.CPUProfile
	}
	return nil
}

func (h *Handler) handleProfile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", 405)
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "request ID required", 400)
		return
	}
	log, ok := h.store.Get(id)
	if !ok {
		http.Error(w, "request not found", 404)
		return
	}
	trace, skipped, err := profileSpans(log)
	if err != nil {
		http.Error(w, "invalid execution trace", 500)
		return
	}
	p := RequestProfile{ID: id, Status: log.StatusCode, Wall: time.Duration(log.Duration) * time.Millisecond, Trace: trace, Skipped: skipped}
	if len(trace) > 0 {
		p.Wall = trace[0].Duration
	}
	if data := h.cpuProfile(id, log); len(data) > 0 {
		graph, err := profiling.RequestFlameGraph(data, id)
		if err != nil {
			http.Error(w, "invalid CPU profile", 500)
			return
		}
		p.CPU = graph.Root
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(p)
}
