package review_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/doganarif/govisual/v3/internal/checkout"
	"github.com/doganarif/govisual/v3/review"
)

func TestLostReply(t *testing.T) {
	s := checkout.Suite()
	r, err := s.Run(t.Context(), review.Query{Case: "lost-reply"})
	if err != nil || len(r.Runs) != 3 {
		t.Fatal(err, r)
	}
	a, b, c := r.Runs[0], r.Runs[1], r.Runs[2]
	if r.Passed() || a.Status != 502 || a.Pass || b.Pass || !c.Pass || b.Status != 200 || c.Status != 200 || b.BodyHash != c.BodyHash || b.Writes != 2 || c.Writes != 1 || c.Calls[1].Effect != "reused" || review.Difference(b, c) != "call 2 key changed" {
		t.Fatal(r)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "order-demo") {
		t.Fatal("key leaked")
	}
	for _, f := range []string{"500", "429", "timeout", "delay"} {
		report, err := s.Run(t.Context(), review.Query{Variant: "stable-key", Case: "lost-reply", Fault: f})
		if err != nil || report.Passed() || report.Fault != f {
			t.Fatal(err, report)
		}
	}
	good, err := s.Run(t.Context(), review.Query{Variant: "stable-key"})
	if err != nil || !good.Passed() {
		t.Fatal(good, err)
	}
}
func TestUnexpectedAndPanics(t *testing.T) {
	s := checkout.Suite()
	s.Cases = s.Cases[:1]
	s.Cases[0].Calls = nil
	s.Cases[0].Want = review.Expect{Status: 502}
	s.Variants = s.Variants[:1]
	r, err := s.Run(t.Context(), review.Query{})
	if err != nil || r.Passed() || !strings.Contains(r.Markdown(), "blocked") {
		t.Fatal(err, r)
	}
	s.Variants[0].New = func(*http.Client) http.Handler { panic("sensitive") }
	r, err = s.Run(t.Context(), review.Query{})
	if err != nil || r.Passed() || !strings.Contains(r.Markdown(), "panicked") || strings.Contains(r.Markdown(), "sensitive") {
		t.Fatal(err, r)
	}
	if _, err = s.Run(t.Context(), review.Query{Case: "unknown"}); err == nil {
		t.Fatal("missing case")
	}
	s.Cases[0].Want.Status = 0
	if s.Validate() == nil {
		t.Fatal("status must be explicit")
	}
}
func TestCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := checkout.Suite().Run(ctx, review.Query{Fault: "delay"}); err == nil {
		t.Fatal("canceled run passed")
	}
}
