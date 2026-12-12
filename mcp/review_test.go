package mcp

import (
	"net/http"
	"testing"

	"github.com/doganarif/govisual/v3/review"
)

func TestVerifyBehavior(t *testing.T) {
	cfg := &config{}
	WithReview(&review.Suite{
		Cases: []review.Case{{Name: "ping", Method: "GET", Path: "/ping", Want: review.Expect{Status: 204}}},
		Variants: []review.Variant{{Name: "local", New: func(*http.Client) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
		}}},
	})(cfg)
	s := connect(t, seedStore(t), cfg)
	got := call(t, s, "verify_behavior", map[string]any{"variant": "local", "case": "ping"})
	if got["passed"] != true || got["runs"] == nil {
		t.Fatalf("%v", got)
	}
	cfg.allowRemote = true
	remote := connect(t, seedStore(t), cfg)
	tools, err := remote.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "verify_behavior" {
			t.Fatal("remote verification allowed")
		}
	}
}
