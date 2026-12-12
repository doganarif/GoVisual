package review

import (
	"fmt"
	"strings"
)

// Difference ignores wall-clock jitter. Only compare matching fixtures, never
// two different tests that happen to have the same name.
func Difference(before, after Result) string {
	if before.Fixture == "" || before.Fixture != after.Fixture {
		return "fixture changed"
	}
	for i := 0; i < min(len(before.Calls), len(after.Calls)); i++ {
		a, b := before.Calls[i], after.Calls[i]
		switch {
		case a.Host != b.Host || a.Method != b.Method:
			return fmt.Sprintf("call %d destination changed", i+1)
		case a.Key != b.Key:
			return fmt.Sprintf("call %d key changed", i+1)
		case a.Status != b.Status:
			return fmt.Sprintf("call %d status changed", i+1)
		case a.Effect != b.Effect:
			return fmt.Sprintf("call %d effect changed", i+1)
		}
	}
	if len(before.Calls) != len(after.Calls) {
		return "call count changed"
	}
	if before.Writes != after.Writes {
		return "write count changed"
	}
	if before.Status != after.Status {
		return "status changed"
	}
	if before.BodyHash != after.BodyHash {
		return "response body changed"
	}
	if before.Pass != after.Pass || strings.Join(before.Problems, ",") != strings.Join(after.Problems, ",") {
		return "outcome changed"
	}
	return "unchanged"
}

// Markdown produces a concise report suitable for a CI job summary. It
// excludes paths, raw payloads, headers and timing-dependent assertions.
func (r Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintln(&b, "## GoVisual behavior review")
	if r.Fault != "" {
		fmt.Fprintf(&b, "\nExploration only (%s)\n", r.Fault)
	}
	fmt.Fprintln(&b, "\n| Case | Variant | HTTP | Calls | Writes / expected | Result | First change vs first run |\n| --- | --- | ---: | ---: | ---: | --- | --- |")
	base := map[string]Result{}
	for _, v := range r.Runs {
		delta := "reference"
		if prev, ok := base[v.Case]; ok {
			delta = Difference(prev, v)
		} else {
			base[v.Case] = v
		}
		outcome := "pass"
		if !v.Pass {
			outcome = "fail · " + strings.Join(v.Problems, ", ")
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d / %d | %s | %s |\n", v.Case, v.Variant, v.Status, len(v.Calls), v.Writes, v.WantWrites, outcome, delta)
	}
	return b.String()
}
