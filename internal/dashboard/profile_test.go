package dashboard

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/doganarif/govisual/v3/store"
)

func TestProfileAllowsTimingsOnly(t *testing.T) {
	st := store.NewMemory(2)
	h := NewHandler(st, nil, HandlerOptions{})
	l := &store.RequestLog{ID: "first", Path: "/sensitive", StatusCode: 200, Duration: 4, RequestBody: "sensitive", ResponseBody: "sensitive", Query: "sensitive", MiddlewareTrace: []map[string]any{
		{"name": "root", "type": "handler", "status": "completed", "duration": float64(4), "details": map[string]any{"sql": "sensitive"}, "children": []any{
			map[string]any{"name": "lookup", "type": "function", "duration": float64(225), "status": "error", "error": "sensitive", "details": map[string]any{"path": "/sensitive"}},
		}},
	}}
	if err := st.Add(l); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		method, path string
		code         int
	}{{"GET", "", 400}, {"POST", "?id=first", 405}, {"GET", "?id=missing", 404}, {"GET", "?id=first", 200}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tt.method, "/api/profile"+tt.path, nil))
		if w.Code != tt.code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "sensitive") {
			t.Fatal(w.Code, w.Body.String())
		}
		if w.Code == 200 {
			var report RequestProfile
			if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			if report.Wall != 4*time.Millisecond || report.Trace[0].Children[0].Duration != 225 || report.CPU != nil {
				t.Fatal(report)
			}
		}
	}
}
