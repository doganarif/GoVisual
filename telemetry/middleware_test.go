package telemetry

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestMiddleware_ServeHTTP(t *testing.T) {
	// Set up a test tracer provider and span recorder
	sr := sdktrace.NewSimpleSpanProcessor(&testSpanExporter{})
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	defer func() { _ = tp.Shutdown(context.Background()) }()
	otel.SetTracerProvider(tp)

	// Dummy handler to respond with status
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		io.WriteString(w, "traced")
	})

	// Wrap with Middleware
	middleware := NewMiddleware(handler, "test-service", "v1.0")

	req := httptest.NewRequest("GET", "/hello", nil)
	req.Header.Set("User-Agent", "TestClient")
	rec := httptest.NewRecorder()

	middleware.ServeHTTP(rec, req)

	// Basic output check
	if rec.Code != http.StatusAccepted {
		t.Errorf("expected status %d, got %d", http.StatusAccepted, rec.Code)
	}
}

// testSpanExporter implements a basic SpanExporter to print spans (you can extend this to assert attributes)
type testSpanExporter struct{}

func (e *testSpanExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	for _, span := range spans {
		if span.Name() == "" {
			panic("span name is empty")
		}
		if span.SpanKind() != trace.SpanKindServer {
			panic("span kind is not server")
		}
	}
	return nil
}

func (e *testSpanExporter) Shutdown(_ context.Context) error {
	return nil
}

// The middleware must not hide the optional interfaces of the server's
// ResponseWriter; streaming handlers (SSE) and upgrade handlers rely on them.
func TestMiddleware_PreservesFlusher(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		io.WriteString(w, "chunk")
		f.Flush()
	})

	rec := httptest.NewRecorder()
	NewMiddleware(handler, "test-service", "v1.0").ServeHTTP(rec, httptest.NewRequest("GET", "/stream", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("handler could not see http.Flusher: status %d body %q", rec.Code, rec.Body.String())
	}
	if !rec.Flushed {
		t.Error("Flush did not reach the underlying ResponseWriter")
	}
}

func TestMiddleware_ResponseControllerReachesUnderlyingWriter(t *testing.T) {
	var flushErr error
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "chunk")
		flushErr = http.NewResponseController(w).Flush()
	})

	rec := httptest.NewRecorder()
	NewMiddleware(handler, "test-service", "v1.0").ServeHTTP(rec, httptest.NewRequest("GET", "/stream", nil))

	if flushErr != nil {
		t.Errorf("ResponseController.Flush through the middleware: %v", flushErr)
	}
	if !rec.Flushed {
		t.Error("ResponseController flush did not reach the underlying ResponseWriter")
	}
}

func TestMiddleware_PreservesHijacker(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "hijack unsupported", http.StatusInternalServerError)
			return
		}
		conn, buf, err := h.Hijack()
		if err != nil {
			t.Errorf("Hijack: %v", err)
			return
		}
		defer conn.Close()
		buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
		buf.Flush()
	})

	srv := httptest.NewServer(NewMiddleware(handler, "test-service", "v1.0"))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Errorf("hijack through the middleware failed: status %d body %q", resp.StatusCode, body)
	}
}
