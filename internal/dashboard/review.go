package dashboard

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/doganarif/govisual/v3/review"
)

func (h *Handler) handleRuntime(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	id := r.URL.Query().Get("id")
	if r.URL.Path == "/api/live" {
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		list := h.opts.Active.List(id)
		if len(list) == 1 && id != "" && h.profiler != nil {
			if metrics, ok := h.profiler.GetMetrics(id); ok {
				list[0].PerformanceMetrics = metrics.Model()
			}
		}
		json.NewEncoder(w).Encode(list)
		return
	}
	if r.URL.Path == "/api/review" && r.Method == "GET" {
		if h.opts.Review == nil {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(h.opts.Review.Latest())
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		w.WriteHeader(415)
		return
	}
	if r.URL.Path == "/api/stack" {
		frames, code := h.opts.Active.Stacks(id)
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(frames)
		return
	}
	if h.opts.Review == nil {
		w.WriteHeader(404)
		return
	}
	var q review.Query
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		w.WriteHeader(400)
		return
	}
	if !h.reviewLock.TryLock() {
		w.WriteHeader(409)
		return
	}
	defer h.reviewLock.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	report, err := h.opts.Review.Run(ctx, q)
	if err != nil {
		w.WriteHeader(422)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(report)
}
