package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	gv "github.com/doganarif/govisual/v3"
	"github.com/doganarif/govisual/v3/internal/checkout"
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
