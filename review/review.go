// Package review replays explicit HTTP scenarios against fresh Go handlers.
// Only the injected client's transport is virtualized. Use isolated test
// dependencies for databases, other clients, workers and other side effects.
package review

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Variant builds a fresh handler for every case.
type Variant struct {
	Name string
	New  func(*http.Client) http.Handler
}

// Suite is immutable after configuration. The first variant is the reference.
type Suite struct {
	running  sync.Mutex
	mu       sync.RWMutex
	last     []byte
	Variants []Variant
	Cases    []Case
}

// Case must have explicit expectations. Calls is an ordered, finite script.
// Unused replies are allowed so a handler may stop retrying early.
type Case struct {
	Name    string            `json:"name"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
	Calls   []Reply           `json:"calls"`
	Want    Expect            `json:"want"`
}

type Expect struct {
	Status   int     `json:"status"`
	Body     *string `json:"body,omitempty"`
	Writes   int     `json:"writes"`
	MaxCalls int     `json:"max_calls,omitempty"`
}

// Reply models one dependency. Commit records an effect, even when the
// gateway subsequently fails. Matching nonempty Idempotency-Key values on
// the same method and URL reuse a recorded effect within one run.
type Reply struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Status  int               `json:"status"`
	Body    string            `json:"body,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	DelayMS int               `json:"delay_ms,omitempty"`
	Timeout bool              `json:"timeout,omitempty"`
	Commit  bool              `json:"commit,omitempty"`
}

// Query filters registered cases. Fault only changes the first reply.
type Query struct {
	Variant string `json:"variant,omitempty"`
	Case    string `json:"case,omitempty"`
	Fault   string `json:"fault,omitempty"`
}

type Call struct {
	Method     string `json:"method"`
	Host       string `json:"host"`
	Status     int    `json:"status"`
	Key        int    `json:"key,omitempty"`
	Effect     string `json:"effect"`
	StartMS    int64  `json:"start_ms"`
	DurationMS int64  `json:"duration_ms"`
}

type Result struct {
	Case       string   `json:"case"`
	Variant    string   `json:"variant"`
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	Fixture    string   `json:"fixture"`
	Status     int      `json:"status"`
	WantStatus int      `json:"want_status"`
	BodyHash   string   `json:"body_hash"`
	Writes     int      `json:"writes"`
	WantWrites int      `json:"want_writes"`
	Calls      []Call   `json:"calls"`
	DurationMS int64    `json:"duration_ms"`
	Problems   []string `json:"problems"`
	Pass       bool     `json:"pass"`
}
type Report struct {
	Version int      `json:"version"`
	Fault   string   `json:"fault,omitempty"`
	Runs    []Result `json:"runs"`
}

// Passed rejects empty reports and exploratory fault injections.
func (r Report) Passed() bool {
	if len(r.Runs) == 0 || r.Fault != "" || r.Version != 1 {
		return false
	}
	for _, v := range r.Runs {
		if !v.Pass {
			return false
		}
	}
	return true
}

var nameRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)

// Validate catches incomplete fixtures before a handler executes.
func (s *Suite) Validate() error {
	if s == nil || len(s.Variants) == 0 || len(s.Cases) == 0 || len(s.Variants)*len(s.Cases) > 256 {
		return errors.New("expected 1 to 256 case and variant combinations")
	}
	seen := map[string]bool{}
	for _, v := range s.Variants {
		if !nameRE.MatchString(v.Name) || seen[v.Name] || v.New == nil {
			return errors.New("invalid or duplicate variant")
		}
		seen[v.Name] = true
	}
	seen = map[string]bool{}
	for _, c := range s.Cases {
		if !nameRE.MatchString(c.Name) || seen[c.Name] || c.Method == "" || len(c.Path) > 2048 || !strings.HasPrefix(c.Path, "/") || strings.HasPrefix(c.Path, "//") || c.Want.Status < 200 || c.Want.Status > 599 || c.Want.Writes < 0 || c.Want.MaxCalls < 0 || len(c.Calls) > 64 {
			return errors.New("invalid or duplicate case, status, path or call budget")
		}
		seen[c.Name] = true
		if _, err := http.NewRequest(c.Method, c.Path, nil); err != nil {
			return errors.New("invalid request")
		}
		if _, err := url.ParseRequestURI(c.Path); err != nil {
			return errors.New("invalid request path")
		}
		for _, f := range c.Calls {
			u, err := url.Parse(f.URL)
			if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") || f.Method == "" || f.DelayMS < 0 || f.DelayMS > 2000 || (!f.Timeout && (f.Status < 200 || f.Status > 599)) {
				return errors.New("invalid dependency reply")
			}
		}
	}
	return nil
}

// Run executes selected cases sequentially, with fresh clients and ledgers.
// Only developer-registered fixtures are executable, never supplied code or URLs.
func (s *Suite) Run(ctx context.Context, q Query) (Report, error) {
	out := Report{Version: 1, Fault: q.Fault}
	if err := s.Validate(); err != nil {
		return out, err
	}
	if !s.running.TryLock() {
		return out, errors.New("review already running")
	}
	defer s.running.Unlock()
	switch q.Fault {
	case "", "500", "429", "timeout", "delay":
	default:
		return out, errors.New("unknown fault")
	}
	for _, v := range s.Variants {
		if q.Variant != "" && q.Variant != v.Name {
			continue
		}
		for _, c := range s.Cases {
			if q.Case != "" && q.Case != c.Name {
				continue
			}
			if err := ctx.Err(); err != nil {
				return Report{}, err
			}
			out.Runs = append(out.Runs, execute(ctx, v, c, q.Fault))
		}
	}
	if len(out.Runs) == 0 {
		return out, errors.New("no matching case or variant")
	}
	if ctx.Err() == nil && q == (Query{}) {
		data, _ := json.Marshal(out)
		s.mu.Lock()
		s.last = data
		s.mu.Unlock()
	}
	return out, ctx.Err()
}

// hashWriter keeps the digest of the response without retaining its body.
type hashWriter struct {
	*httptest.ResponseRecorder
	digest io.Writer
}

func (w hashWriter) Write(b []byte) (int, error) {
	n, e := w.ResponseRecorder.Write(b)
	w.digest.Write(b[:n])
	return n, e
}
func (w hashWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

func execute(ctx context.Context, v Variant, c Case, fault string) (r Result) {
	start := time.Now()
	raw, _ := json.Marshal(c)
	u, _ := url.ParseRequestURI(c.Path)
	r = Result{Variant: v.Name, Case: c.Name, Method: c.Method, Path: u.EscapedPath(), Fixture: fmt.Sprintf("%x", sha256.Sum256(raw)), WantStatus: c.Want.Status, WantWrites: c.Want.Writes, Problems: []string{}}
	t := &transport{start: start, script: c.Calls, fault: fault, keys: map[key]int{}, ledger: map[key]bool{}}
	rr := httptest.NewRecorder()
	rr.Body = nil
	digest := sha256.New()
	defer func() {
		if recover() != nil {
			r.Problems = append(r.Problems, "handler panicked")
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		t.closed = true
		r.Calls = append([]Call{}, t.calls...)
		r.Writes = t.writes
		r.Status = rr.Code
		r.DurationMS = time.Since(start).Milliseconds()
		r.BodyHash = fmt.Sprintf("%x", digest.Sum(nil))
		if t.unexpected {
			r.Problems = append(r.Problems, "unexpected outbound request blocked")
		}
		if t.active != 0 {
			r.Problems = append(r.Problems, "unfinished dependency call")
		}
		if fault != "" && len(t.calls) == 0 {
			r.Problems = append(r.Problems, "fault was not exercised")
		}
		if r.Status != c.Want.Status {
			r.Problems = append(r.Problems, "unexpected response status")
		}
		if c.Want.Body != nil && r.BodyHash != fmt.Sprintf("%x", sha256.Sum256([]byte(*c.Want.Body))) {
			r.Problems = append(r.Problems, "unexpected response body")
		}
		if r.Writes != c.Want.Writes {
			r.Problems = append(r.Problems, "unexpected number of writes")
		}
		if c.Want.MaxCalls > 0 && len(r.Calls) > c.Want.MaxCalls {
			r.Problems = append(r.Problems, "call budget exceeded")
		}
		if ctx.Err() != nil {
			r.Problems = append(r.Problems, "review canceled")
		}
		r.Pass = len(r.Problems) == 0
	}()
	req := httptest.NewRequestWithContext(ctx, c.Method, c.Path, strings.NewReader(c.Body))
	for k, value := range c.Headers {
		req.Header.Set(k, value)
	}
	client := &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	v.New(client).ServeHTTP(hashWriter{rr, digest}, req)
	return r
}

type key struct{ method, url, id string }
type transport struct {
	mu                 sync.Mutex
	start              time.Time
	script             []Reply
	fault              string
	calls              []Call
	keys               map[key]int
	ledger             map[key]bool
	writes, active     int
	unexpected, closed bool
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	t.mu.Lock()
	i := len(t.calls)
	if t.closed || i >= len(t.script) || req.Method != t.script[i].Method || req.URL.String() != t.script[i].URL {
		t.unexpected = true
		t.mu.Unlock()
		return nil, errors.New("unmatched fixture")
	}
	f := t.script[i]
	if i == 0 {
		switch t.fault {
		case "500", "429", "timeout":
			f.Status = 500
			if t.fault == "429" {
				f.Status = 429
			}
			f.Timeout = t.fault == "timeout"
			f.Commit = false
			f.Body = ""
			f.Headers = nil
		case "delay":
			f.DelayMS += 500
		}
	}
	k := key{f.Method, f.URL, req.Header.Get("Idempotency-Key")}
	if k.id != "" && t.keys[k] == 0 {
		t.keys[k] = len(t.keys) + 1
	}
	call := Call{Method: f.Method, Host: req.URL.Hostname(), Key: t.keys[k], StartMS: time.Since(t.start).Milliseconds(), Effect: "none", Status: f.Status}
	if f.Commit {
		if k.id != "" && t.ledger[k] {
			call.Effect = "reused"
		} else {
			t.ledger[k] = true
			t.writes++
			call.Effect = "created"
		}
	}
	if f.Timeout {
		call.Status = 0
	}
	t.calls = append(t.calls, call)
	t.active++
	t.mu.Unlock()
	start := time.Now()
	defer func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.active--
		t.calls[i].DurationMS = time.Since(start).Milliseconds()
		t.calls[i].Status = call.Status
	}()
	if f.DelayMS > 0 {
		select {
		case <-req.Context().Done():
			call.Status = 0
			return nil, req.Context().Err()
		case <-time.After(time.Duration(f.DelayMS) * time.Millisecond):
		}
	}
	if f.Timeout {
		return nil, context.DeadlineExceeded
	}
	h := make(http.Header)
	for name, value := range f.Headers {
		h.Set(name, value)
	}
	return &http.Response{StatusCode: f.Status, Status: fmt.Sprintf("%d %s", f.Status, http.StatusText(f.Status)), Body: io.NopCloser(strings.NewReader(f.Body)), Header: h, ContentLength: int64(len(f.Body)), Request: req}, nil
}

// Latest returns a copy of the last complete unfiltered review. Readers
// never execute a handler. Reports and fixtures stay in process memory.
func (s *Suite) Latest() Report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var report Report
	if len(s.last) > 0 {
		_ = json.Unmarshal(s.last, &report)
	}
	return report
}
