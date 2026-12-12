// Package checkout is the offline example shipped with the CLI.
package checkout

import (
	"fmt"
	"net/http"

	"github.com/doganarif/govisual/v3/review"
)

const endpoint = "https://payments.example/charges"

func handler(mode string) func(*http.Client) http.Handler {
	return func(client *http.Client) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get("Idempotency-Key")
			for n := 0; n < 2; n++ {
				if n == 1 && mode == "original" {
					break
				}
				req, _ := http.NewRequestWithContext(r.Context(), "POST", endpoint, nil)
				attemptKey := key
				if mode == "retry" {
					attemptKey = fmt.Sprintf("%s-%d", key, n)
				}
				req.Header.Set("Idempotency-Key", attemptKey)
				resp, err := client.Do(req)
				if err != nil {
					continue
				}
				resp.Body.Close()
				if resp.StatusCode == 200 {
					fmt.Fprint(w, "paid")
					return
				}
				if resp.StatusCode == 402 {
					http.Error(w, "declined", 402)
					return
				}
			}
			http.Error(w, "upstream failure", 502)
		})
	}
}

func Suite() *review.Suite {
	reply := func(status int, commit bool) review.Reply {
		return review.Reply{Method: "POST", URL: endpoint, Status: status, Commit: commit, DelayMS: 24}
	}
	paid := "paid"
	ok := reply(200, true)
	busy := reply(503, false)
	lost := reply(504, true)
	lost.DelayMS = 120
	scenario := func(name string, status, writes, max int, calls ...review.Reply) review.Case {
		c := review.Case{Name: name, Method: "POST", Path: "/checkout", Headers: map[string]string{"Idempotency-Key": "order-demo"}, Calls: calls, Want: review.Expect{Status: status, Writes: writes, MaxCalls: max}}
		if status == 200 {
			c.Want.Body = &paid
		}
		return c
	}
	return &review.Suite{
		Variants: []review.Variant{
			{Name: "original", New: handler("original")},
			{Name: "retry", New: handler("retry")},
			{Name: "stable-key", New: handler("stable-key")},
		},
		Cases: []review.Case{
			scenario("lost-reply", 200, 1, 2, lost, ok),
			scenario("normal-payment", 200, 1, 1, ok, ok),
			scenario("service-outage", 502, 0, 2, busy, busy),
			scenario("card-declined", 402, 0, 1, reply(402, false)),
		},
	}
}
