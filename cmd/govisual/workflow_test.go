package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/doganarif/govisual/v3/internal/checkout"
	"github.com/doganarif/govisual/v3/review"
)

func TestGenerateAndDiff(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, v any) string {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	s := checkout.Suite()
	var buf bytes.Buffer
	code := run([]string{"test", "-package", "orders", "-factory", "handler", write("case.json", s.Cases[0])}, &buf, &buf)
	if code != 0 || !strings.Contains(buf.String(), "package orders") || !strings.Contains(buf.String(), "New: handler") {
		t.Fatal(code, buf.String())
	}
	before, _ := s.Run(t.Context(), review.Query{Variant: "retry", Case: "lost-reply"})
	after, _ := s.Run(t.Context(), review.Query{Variant: "stable-key", Case: "lost-reply"})
	a := write("a.json", before)
	b := write("b.json", after)
	buf.Reset()
	if code := run([]string{"diff", a, b}, &buf, &buf); code != 0 || !strings.Contains(buf.String(), "call 2 key changed") {
		t.Fatal(code, buf.String())
	}
	if code := run([]string{"diff", b, a}, &buf, &buf); code != 1 {
		t.Fatal(code)
	}
	after.Runs[0].Fixture = strings.Repeat("a", 64)
	if code := run([]string{"diff", a, write("c.json", after)}, &buf, &buf); code != 2 {
		t.Fatal(code)
	}
}
