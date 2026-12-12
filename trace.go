package govisual

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"runtime"

	"github.com/doganarif/govisual/v3/internal/middleware"
	"github.com/doganarif/govisual/v3/internal/profiling"
)

// TraceMiddleware measures the whole middleware, including time spent in next.
// It counts calls to next so a short circuit is visible even on HTTP 200.
// Construct it once when assembling the chain, inside Wrap.
func TraceMiddleware(name string, wrap func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	_, file, line, _ := runtime.Caller(1)
	return func(next http.Handler) http.Handler {
		// A separate key per registration also handles repeated middleware names.
		type nextKey struct{ unique byte }
		key := new(nextKey)
		h := wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if t, _ := r.Context().Value(key).(*middleware.RequestTracer); t != nil {
				t.BeginNext()
				defer t.EndNext()
			}
			next.ServeHTTP(w, r)
		}))
		return tracedHandler(name, "middleware", h, filepath.Base(file), line, key)
	}
}

// TraceHandler adds a named handler to the request timeline. Use a constant
// name or a route pattern. File and line refer to this registration.
func TraceHandler(name string, h http.Handler) http.Handler {
	_, file, line, _ := runtime.Caller(1)
	return tracedHandler(name, "handler", h, filepath.Base(file), line, nil)
}

func tracedHandler(name, kind string, h http.Handler, file string, line int, key any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parent := middleware.GetTracer(r.Context())
		if parent == nil {
			h.ServeHTTP(w, r)
			return
		}
		branch := parent.Branch(name, kind, file, line)
		if branch == nil {
			h.ServeHTTP(w, r)
			return
		}
		ctx := branchContext(r.Context(), branch)
		if key != nil {
			ctx = context.WithValue(ctx, key, branch)
		}
		returned := false
		defer func() {
			if !returned {
				branch.Finish(errUnwound)
				return
			}
			branch.Finish(nil)
		}()
		h.ServeHTTP(w, r.WithContext(ctx))
		returned = true
	})
}

var errUnwound = errors.New("scope exited without returning")
var errReturned = errors.New("function returned an error")

func branchContext(ctx context.Context, t *middleware.RequestTracer) context.Context {
	return profiling.WithTracerSink(middleware.WithTracer(ctx, t), t)
}

// TraceFunc measures fn and keeps nested spans, events and instrumented I/O
// under this function when they receive the supplied child context. The return
// error and panics pass through unchanged. Only the failure state is recorded.
// With tracing disabled, fn still runs once with the original context.
func TraceFunc(ctx context.Context, name string, fn func(context.Context) error) (err error) {
	parent := middleware.GetTracer(ctx)
	if parent == nil {
		return fn(ctx)
	}
	_, file, line, _ := runtime.Caller(1)
	branch := parent.Branch(name, "function", filepath.Base(file), line)
	if branch == nil {
		return fn(ctx)
	}
	returned := false
	defer func() {
		switch {
		case !returned:
			branch.Finish(errUnwound)
		case err != nil:
			branch.Finish(errReturned)
		default:
			branch.Finish(nil)
		}
	}()
	err = fn(branchContext(ctx, branch))
	returned = true
	return err
}
