package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	gv "github.com/doganarif/govisual/v3"
	"github.com/doganarif/govisual/v3/internal/checkout"
	"github.com/doganarif/govisual/v3/internal/dashboard"
	"github.com/doganarif/govisual/v3/store"
)

func TestVerify(t *testing.T) {
	s := httptest.NewServer(gv.Wrap(http.NotFoundHandler(), gv.WithReview(checkout.Suite()), gv.WithDashboardPath("/tools")))
	defer s.Close()
	for _, tc := range []struct {
		variant string
		exit    int
		want    string
	}{{"retry", 1, "unexpected number of writes"}, {"stable-key", 0, "pass"}, {"unknown", 2, "HTTP 422"}} {
		var buf bytes.Buffer
		code := run([]string{"verify", "-url", s.URL + "/tools/", "-case", "lost-reply", "-variant", tc.variant, "-markdown"}, &buf, &buf)
		if code != tc.exit || !strings.Contains(buf.String(), tc.want) {
			t.Fatal(code, buf.String())
		}
	}
}
func TestTemplate(t *testing.T) {
	secret := "sensitive"
	l := store.RequestLog{Method: "GET", Path: "/x", Query: secret, RequestBody: secret, PerformanceMetrics: &store.PerformanceMetrics{HTTPCalls: []store.HTTPCall{{Method: "GET", URL: "https://u:sensitive@example.org/x?a=sensitive", ResponseBody: &secret, Status: 200}}}}
	c, err := template(l, false)
	if err != nil || c.Body != "" || c.Want.Status != 0 || c.Calls[0].URL != "https://example.org/x" || c.Calls[0].Body != "" {
		t.Fatal(c, err)
	}
}

func TestDemoStreamSelection(t *testing.T) {
	h, err := demoHandler()
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	defer s.Close()
	res, err := s.Client().Get(s.URL + "/__viz/api/requests")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("X-GoVisual-Demo") != "checkout" {
		t.Fatal("missing demo flag")
	}
	stream, err := s.Client().Get(s.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	id := stream.Header.Get("X-GoVisual-Request-ID")
	var rows []store.RequestLog
	if id == "" {
		t.Fatal("missing stream ID")
	}
	active, err := s.Client().Get(s.URL + "/__viz/api/live?id=" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer active.Body.Close()
	if err := json.NewDecoder(active.Body).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != id || rows[0].Path != "/stream" {
		t.Fatal("stream request not available")
	}
}

func TestCheckoutProfileCommand(t *testing.T) {
	h, err := demoHandler()
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	defer s.Close()
	url := s.URL + "/__viz"
	for _, tc := range []struct {
		query  string
		status int
		calls  int
	}{
		{"?blocked=1&private=secret-value", 403, 0},
		{"?private=secret-value", 200, 1},
	} {
		r, err := s.Client().Post(s.URL+"/checkout"+tc.query, "text/plain", strings.NewReader("secret-value"))
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		id := r.Header.Get("X-GoVisual-Request-ID")
		if r.StatusCode != tc.status || id == "" {
			t.Fatal(r.StatusCode, id)
		}
		var buf, diag bytes.Buffer
		if code := run([]string{"profile", "-url", url, "-id", id}, &buf, &diag); code != 0 {
			t.Fatal(diag.String())
		}
		if strings.Contains(buf.String(), "secret-value") || strings.Contains(buf.String(), "inventory.example") || strings.Contains(buf.String(), "demo access denied") || strings.Contains(buf.String(), "ResponseBody") {
			t.Fatal("request content in profile")
		}
		var profile dashboard.RequestProfile
		if err := json.Unmarshal(buf.Bytes(), &profile); err != nil {
			t.Fatal(err)
		}
		if profile.ID != id || profile.Status != tc.status || len(profile.Trace) != 1 {
			t.Fatal(profile)
		}
		auth := profile.Trace[0].Children[0].Children[0]
		if auth.Name != "authorize" || auth.NextCalls == nil || *auth.NextCalls != tc.calls || (auth.Timing != nil) != (tc.calls == 1) {
			t.Fatal(auth)
		}
		if strings.Contains(buf.String(), "buildQuote") != (tc.calls == 1) {
			t.Fatal("incorrect checkout invocation")
		}
	}
}
