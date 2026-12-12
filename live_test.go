package govisual

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/doganarif/govisual/v3/internal/checkout"
	"github.com/doganarif/govisual/v3/internal/middleware"
	"github.com/doganarif/govisual/v3/store"
)

func TestLiveStream(t *testing.T) {
	for _, profile := range []bool{false, true} {
		t.Run(fmt.Sprint(profile), func(t *testing.T) {
			gate := make(chan struct{})
			st := store.NewMemory(4)
			app := Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Set-Cookie", "private")
				fmt.Fprint(w, "data: hello\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-gate:
				case <-time.After(4 * time.Second):
					return
				}
				fmt.Fprint(w, "data: end\n\n")
			}), WithStore(st), WithStackSampling(true), WithRequestBodyLogging(true), WithResponseBodyLogging(true), WithDashboardPath("/tools"), WithProfiling(profile), WithProfileType(ProfileGoroutine))
			s := httptest.NewServer(app)
			defer s.Close()
			req, _ := http.NewRequest("POST", s.URL+"/event", strings.NewReader("payload"))
			req.Header.Set("Authorization", "private")
			resp, err := s.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			start := make([]byte, len("data: hello\n\n"))
			if _, err := io.ReadFull(resp.Body, start); err != nil {
				t.Fatal(err)
			}
			list := func(id string) []middleware.Snapshot {
				res, err := s.Client().Get(s.URL + "/tools/api/live?id=" + id)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				var entries []middleware.Snapshot
				if err := json.NewDecoder(res.Body).Decode(&entries); err != nil {
					t.Fatal(err)
				}
				return entries
			}
			rows := list("")
			if len(rows) != 1 || rows[0].RequestBody != "" || len(st.GetAll()) != 0 {
				t.Fatal(rows)
			}
			id := rows[0].ID
			current := list(id)[0]
			raw, _ := json.Marshal(current)
			if !current.Live || current.ResponseBody != string(start) || current.RequestBody != "payload" || strings.Contains(string(raw), "private") {
				t.Fatal(string(raw))
			}
			res, err := s.Client().Post(s.URL+"/tools/api/stack?id="+id, "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			sample, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != 200 || !strings.Contains(string(sample), "live_test.go") {
				t.Fatal(res.StatusCode, string(sample))
			}
			close(gate)
			_, err = io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if len(list("")) != 0 || len(st.GetAll()) != 1 || st.GetAll()[0].ID != id {
				t.Fatal("active request did not reconcile")
			}
		})
	}
}
func TestReviewGates(t *testing.T) {
	for _, tc := range []struct {
		opts   []Option
		mime   string
		status int
	}{
		{nil, "application/json", 404},
		{[]Option{WithReview(checkout.Suite()), WithAllowRemote()}, "application/json", 404},
		{[]Option{WithReview(checkout.Suite())}, "text/plain", 415},
	} {
		r := httptest.NewRequest("POST", "http://localhost/__viz/api/review", strings.NewReader("{}"))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", tc.mime)
		w := httptest.NewRecorder()
		Wrap(http.NotFoundHandler(), tc.opts...).ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("got %d want %d", w.Code, tc.status)
		}
	}
}
