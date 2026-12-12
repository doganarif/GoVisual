package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/doganarif/govisual/v3/review"
)

type change struct {
	Case   string        `json:"case"`
	First  string        `json:"first_change"`
	Before review.Result `json:"before"`
	After  review.Result `json:"after"`
}

// One result per case prevents implicit, ambiguous cross-version matches.
// Refuse to compare when the fixture or its expectations have drifted.
func diff(args []string, w io.Writer) (bool, error) {
	if len(args) != 2 {
		return false, errors.New("usage: govisual diff before.json after.json")
	}
	load := func(file string) (review.Report, error) {
		var r review.Report
		f, err := os.Open(file)
		if err != nil {
			return r, err
		}
		defer f.Close()
		buf, err := io.ReadAll(io.LimitReader(f, (16<<20)+1))
		if err != nil || len(buf) > 16<<20 || json.Unmarshal(buf, &r) != nil || r.Version != 1 || r.Fault != "" || len(r.Runs) == 0 {
			return r, errors.New("need a complete v1 report without injected faults")
		}
		seen := map[string]bool{}
		for _, run := range r.Runs {
			if run.Case == "" || seen[run.Case] || len(run.Fixture) != 64 || run.Variant == "" || len(run.BodyHash) != 64 || run.Status < 100 || run.WantStatus < 200 || run.Problems == nil || run.Calls == nil || run.Pass != (len(run.Problems) == 0) || run.Pass && (run.Status != run.WantStatus || run.Writes != run.WantWrites) {
				return r, errors.New("expected one complete result per case (select a single -variant)")
			}
			seen[run.Case] = true
		}
		return r, nil
	}
	a, err := load(args[0])
	if err != nil {
		return false, err
	}
	b, err := load(args[1])
	if err != nil {
		return false, err
	}
	if len(a.Runs) != len(b.Runs) {
		return false, errors.New("case count changed")
	}
	prev := map[string]review.Result{}
	for _, r := range a.Runs {
		prev[r.Case] = r
	}
	changes := []change{}
	for _, r := range b.Runs {
		old, ok := prev[r.Case]
		if !ok || old.Fixture != r.Fixture || old.WantStatus != r.WantStatus || old.WantWrites != r.WantWrites {
			return false, fmt.Errorf("missing or changed fixture %q", r.Case)
		}
		changes = append(changes, change{r.Case, review.Difference(old, r), old, r})
	}
	return b.Passed(), json.NewEncoder(w).Encode(changes)
}
