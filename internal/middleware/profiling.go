package middleware

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/doganarif/govisual/v3/internal/profiling"
	"github.com/doganarif/govisual/v3/store"
)

// ProfilingConfig contains configuration for profiling middleware
type ProfilingConfig struct {
	Enabled       bool
	ProfileType   profiling.ProfileType
	Threshold     time.Duration
	CaptureTraces bool
}

// WrapWithProfiling wraps an http.Handler with request visualization and performance profiling.
func WrapWithProfiling(handler http.Handler, st store.Store, logRequestBody, logResponseBody bool, pathMatcher PathMatcher, profiler *profiling.Profiler) http.Handler {
	return WrapWithProfilingAndLimits(handler, st, logRequestBody, logResponseBody, pathMatcher, profiler, DefaultMaxBodyBytes, 1)
}

// WrapWithProfilingAndLimits is identical to WrapWithProfiling but exposes the captured-body size cap.
func WrapWithProfilingAndLimits(handler http.Handler, st store.Store, logRequestBody, logResponseBody bool, pathMatcher PathMatcher, profiler *profiling.Profiler, maxBody int, sampleRate float64) http.Handler {
	return WrapWithProfilingLimitsAndErrorHandler(handler, st, logRequestBody, logResponseBody, pathMatcher, profiler, maxBody, sampleRate, nil)
}

// WrapWithProfilingLimitsAndErrorHandler adds an optional callback for store
// failures while retaining the existing profiling middleware API.
func WrapWithProfilingLimitsAndErrorHandler(handler http.Handler, st store.Store, logRequestBody, logResponseBody bool, pathMatcher PathMatcher, profiler *profiling.Profiler, maxBody int, sampleRate float64, onError func(error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pathMatcher != nil && pathMatcher.ShouldIgnorePath(r.URL.Path) {
			handler.ServeHTTP(w, r)
			return
		}

		if sampleRate < 1 && rand.Float64() >= sampleRate {
			handler.ServeHTTP(w, r)
			return
		}

		reqLog := store.NewRequestLog(r)

		tracer := NewRequestTracer(reqLog.ID)
		tracer.StartTrace("Request Handler", "handler", map[string]interface{}{
			"method": r.Method,
			"path":   r.URL.Path,
			"query":  r.URL.RawQuery,
		})

		ctx, collector := WithLogCollector(r.Context())
		active := begin(pathMatcher, reqLog, collector)
		defer active.end(reqLog.ID)
		ctx = WithTracer(ctx, tracer)
		// Register the tracer as a TracerSink so the profiler forwards SQL/HTTP
		// events into the tracer's child traces.
		ctx = profiling.WithTracerSink(ctx, tracer)

		if profiler != nil {
			ctx = profiler.StartProfiling(ctx, reqLog.ID)
		}
		r = r.WithContext(ctx)

		var requestBodyErr error
		if logRequestBody && r.Body != nil {
			bodyBytes, restoredBody, err := captureRequestBody(r.Body, maxBody)
			r.Body = restoredBody
			if err == nil {
				reqLog.RequestBody = string(bodyBytes)
			} else {
				requestBodyErr = fmt.Errorf("govisual: capture request body: %w", err)
			}
		}

		resWriter := &responseWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
			maxBody:        maxBody,
		}
		if logResponseBody {
			resWriter.buffer = &bytes.Buffer{}
		}

		start := time.Now()
		finish := func(panicErr error) {
			reqLog.Duration = time.Since(start).Milliseconds()

			if profiler != nil {
				if metrics := profiler.EndProfiling(ctx); metrics != nil {
					reqLog.PerformanceMetrics = metrics.Model()
				}
			}

			reqLog.StatusCode = resWriter.status()
			if panicErr != nil && !resWriter.wrote() {
				// The handler died before writing; the client effectively
				// sees a failed request.
				reqLog.StatusCode = http.StatusInternalServerError
			}

			tracer.EndTrace(panicErr)
			tracer.Complete()

			reqLog.MiddlewareTrace = make([]map[string]interface{}, 0)
			for _, trace := range tracer.GetTraces() {
				traceMap := map[string]interface{}{
					"name":       trace.Name,
					"type":       trace.Type,
					"start_time": trace.StartTime,
					"end_time":   trace.EndTime,
					// Keep the top-level duration in milliseconds for compatibility
					// with persisted v2.0.0 RequestLog records. Nested TraceEntry
					// durations are time.Duration values encoded as nanoseconds.
					"duration": trace.Duration.Milliseconds(),
					"status":   trace.Status,
					"details":  trace.Details,
					"children": trace.Children,
				}
				if trace.Error != "" {
					traceMap["error"] = trace.Error
				}
				reqLog.MiddlewareTrace = append(reqLog.MiddlewareTrace, traceMap)
			}

			if v := r.Context().Value(MiddlewareStackKey{}); v != nil {
				if middlewareInfo, ok := v.(map[string]interface{}); ok {
					if stack, ok := middlewareInfo["stack"].([]map[string]interface{}); ok {
						reqLog.MiddlewareTrace = append(reqLog.MiddlewareTrace, stack...)
					}
				}
			}

			if logResponseBody {
				reqLog.ResponseBody = resWriter.body()
			}
			reqLog.SetResponseHeaders(resWriter.headers())

			reqLog.Logs = collector.Snapshot()

			if requestBodyErr != nil {
				reportError(onError, requestBodyErr)
			}
			addToStore(st, reqLog, onError)
		}

		defer func() {
			if rec := recover(); rec != nil {
				reqLog.Error = fmt.Sprintf("panic: %v", rec)
				reqLog.PanicStack = string(debug.Stack())
				finish(fmt.Errorf("panic: %v", rec))
				// Re-panic so recovery middleware and net/http behave exactly
				// as they would without govisual in the chain.
				panic(rec)
			}
		}()

		active.serve(handler, resWriter, r, reqLog)
		finish(nil)
	})
}

// HTTPRoundTripper is a profiling HTTP round tripper for outgoing requests
type HTTPRoundTripper struct {
	Transport http.RoundTripper
	Profiler  *profiling.Profiler
}

// RoundTrip implements http.RoundTripper with profiling
func (rt *HTTPRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	transport := rt.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}

	if rt.Profiler == nil {
		return transport.RoundTrip(req)
	}

	start := time.Now()
	resp, err := transport.RoundTrip(req)
	duration := time.Since(start)

	if resp != nil {
		size := resp.ContentLength
		if size < 0 {
			size = 0
		}
		rt.Profiler.RecordHTTPCall(req.Context(), req.Method, req.URL.String(), duration, resp.StatusCode, size)
	} else {
		rt.Profiler.RecordHTTPCall(req.Context(), req.Method, req.URL.String(), duration, 0, 0)
	}
	return resp, err
}

// NewProfilingHTTPClient creates an HTTP client with profiling support
func NewProfilingHTTPClient(profiler *profiling.Profiler) *http.Client {
	return &http.Client{
		Transport: &HTTPRoundTripper{
			Transport: http.DefaultTransport,
			Profiler:  profiler,
		},
		Timeout: 30 * time.Second,
	}
}
