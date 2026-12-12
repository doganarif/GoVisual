package mcp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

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
	srv := httptest.NewServer(Handler(seedStore(t), WithReview(cfg.suite)))
	defer srv.Close()
	cli := sdk.NewClient(&sdk.Implementation{Name: "fixture-test", Version: "1"}, nil)
	session, err := cli.Connect(t.Context(), &sdk.StreamableClientTransport{Endpoint: srv.URL, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	check := call(t, session, "verify_behavior", map[string]any{"variant": "local", "case": "ping", "fault": "500"})
	if check["passed"] != false || check["exploratory"] != true {
		t.Fatal(check)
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
