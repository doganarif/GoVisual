package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"runtime/pprof"
	"strings"
	"time"

	gv "github.com/doganarif/govisual/v3"
)

// The demo runs a bounded, local quote calculation. The clock budgets make
// the hot paths visible even on fast machines. Every span and CPU sample is
// measured on the current machine. No production service receives a call.
func checkoutTrace() http.Handler {
	checkout := gv.TraceHandler("checkout", http.HandlerFunc(handleCheckout))
	auth := gv.TraceMiddleware("authorize", authorize)
	log := gv.TraceMiddleware("requestID", requestID)
	return log(auth(checkout))
}

func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pprof.Label(r.Context(), "govisual.request"); ok {
			w.Header().Set("X-GoVisual-Request-ID", id)
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = gv.TraceFunc(r.Context(), "readSession", func(ctx context.Context) error { return waitFor(ctx, 24*time.Millisecond) })
		if r.URL.Query().Get("blocked") == "1" {
			gv.Event(r.Context(), "Access denied")
			http.Error(w, "demo access denied", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func handleCheckout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var price, fees, discount float64
	if err := gv.TraceFunc(ctx, "buildQuote", func(ctx context.Context) error {
		ready := make(chan error, 1)
		go func() { ready <- gv.TraceFunc(ctx, "checkInventory", checkInventory) }()
		err := gv.TraceFunc(ctx, "priceCart", func(ctx context.Context) error {
			_ = gv.TraceFunc(ctx, "rankOffers", func(ctx context.Context) error {
				price = rankOffers(ctx)
				return ctx.Err()
			})
			_ = gv.TraceFunc(ctx, "applyDiscounts", func(ctx context.Context) error {
				discount = applyDiscounts(ctx)
				return ctx.Err()
			})
			return ctx.Err()
		})
		if inventoryErr := <-ready; inventoryErr != nil {
			return inventoryErr
		}
		return err
	}); err != nil {
		http.Error(w, "quote interrupted", 502)
		return
	}
	_ = gv.TraceFunc(ctx, "estimateShipping", func(ctx context.Context) error {
		fees = estimateShipping(ctx)
		return ctx.Err()
	})
	_ = gv.TraceFunc(ctx, "encodeReceipt", func(ctx context.Context) error {
		w.Header().Set("Content-Type", "application/json")
		return json.NewEncoder(w).Encode(map[string]any{"demo": true, "quote": math.Round(100*(price+fees-discount)) / 100})
	})
}

func waitFor(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

type inventoryFixture struct{}

func (inventoryFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := waitFor(req.Context(), 95*time.Millisecond); err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("available")), Header: make(http.Header), Request: req}, nil
}

func checkInventory(ctx context.Context) error {
	client := http.Client{Transport: gv.WrapTransport(inventoryFixture{})}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://inventory.example/stock", nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("inventory returned %d", res.StatusCode)
	}
	return nil
}

// Synthetic batches model successive passes over the same candidate set.
// Keep separate call sites so an actual CPU profile identifies each phase.
func rankOffers(ctx context.Context) float64 {
	base := runCandidates(ctx, 78, offerPrice)
	risk := runCandidates(ctx, 55, returnRisk)
	return base + risk
}

func applyDiscounts(ctx context.Context) float64 {
	loyalty := runCandidates(ctx, 46, loyaltyDiscount)
	bulk := runCandidates(ctx, 38, volumeDiscount)
	return loyalty + bulk
}

func estimateShipping(ctx context.Context) float64 {
	route := runCandidates(ctx, 67, routeCost)
	return route + runCandidates(ctx, 33, fuelCost)
}

func runCandidates(ctx context.Context, budget int, evaluate func(float64) float64) float64 {
	until := time.Now().Add(time.Duration(budget) * time.Millisecond)
	var sum float64
	for time.Now().Before(until) && ctx.Err() == nil {
		sum = 0
		for j := 1; j <= 8192; j++ {
			sum += evaluate(float64(j) / 8192)
		}
	}
	return sum / 8192
}
func offerPrice(x float64) float64      { return 40 + math.Exp(-x)*math.Sqrt(x+1) }
func returnRisk(x float64) float64      { return math.Log1p(x) * math.Tanh(x) }
func loyaltyDiscount(x float64) float64 { return 2 + math.Sin(x)*math.Cos(x) }
func volumeDiscount(x float64) float64  { return math.Pow(1+x, 1.3) }
func routeCost(x float64) float64       { return 2 + math.Hypot(2*x, math.Cos(x)) }
func fuelCost(x float64) float64        { return math.Log(1+x) * math.Exp(x) }
