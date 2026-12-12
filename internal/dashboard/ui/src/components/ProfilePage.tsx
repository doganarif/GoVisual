import { h } from "preact";
import { useState, useEffect } from "preact/hooks";
import { ChevronDown, Play, ShieldX, Flame } from "lucide-preact";
import { api, ApiError, FlameGraphNode, RequestLog } from "@/lib/api";
import { FlameGraph } from "./FlameGraph";

type Props = {
  requests: RequestLog[];
  active: RequestLog[];
  selected: RequestLog | null;
  onSelect: (request: RequestLog | null) => void;
  demo: boolean;
  onCapture: (request: RequestLog) => void;
};

export function ProfilePage({
  requests,
  active,
  selected,
  onSelect,
  onCapture,
  demo,
}: Props) {
  const [running, setRunning] = useState<"checkout" | "blocked" | null>(null);
  const [failed, setFailed] = useState(false);
  const options = [
    ...active.filter((r) => !requests.some((done) => done.ID === r.ID)),
    ...requests,
  ];
  const current = options.find((r) => r.ID === selected?.ID);
  const fallback =
    (demo &&
      requests.find((r) => r.Path === "/checkout" && r.StatusCode === 200)) ||
    requests.find((r) => r.MiddlewareTrace?.length || r.PerformanceMetrics) ||
    options[0];
  const request =
    current?.Live && selected?.Live ? selected : current || fallback;
  // Pin the profile, including when a new event lands while investigating.
  useEffect(() => {
    if (request && (!current || (selected?.Live && !current.Live)))
      onSelect(request);
  }, [request?.ID, request?.Live, current?.ID, selected?.Live]);

  async function run(blocked: boolean) {
    if (!demo || running) return;
    setFailed(false);
    setRunning(blocked ? "blocked" : "checkout");
    try {
      const result = await fetch(
        blocked ? "/checkout?blocked=1" : "/checkout",
        { method: "POST", redirect: "error" },
      );
      const id = result.headers.get("X-GoVisual-Request-ID");
      if (!id || result.status !== (blocked ? 403 : 200))
        throw new Error("Missing demo request");
      await result.text();
      const { data } = await api.getRequests();
      const row = data.find((r) => r.ID === id);
      if (!row) throw new Error("Demo capture unavailable");
      onCapture(row);
    } catch {
      setFailed(true);
    } finally {
      setRunning(null);
    }
  }
  return (
    <main class="fg-page">
      <article>
        <header class="fg-head">
          <h1>Flame graph</h1>
          {request && (
            <label class="fg-request">
              <strong>{request.Method}</strong>
              <b>{request.Path}</b>
              <span class={request.StatusCode >= 400 ? "fg-failed" : ""}>
                {request.Live ? "Live" : request.StatusCode}
              </span>
              <small>
                {new Date(request.Timestamp).toLocaleTimeString([], {
                  hour12: false,
                })}
              </small>
              <ChevronDown size={16} />
              <select
                aria-label="Profiled request"
                value={request.ID}
                onChange={(e) => {
                  const row = options.find(
                    (r) => r.ID === e.currentTarget.value,
                  );
                  if (row) onSelect(row);
                }}
              >
                {options.map((r) => (
                  <option key={r.ID} value={r.ID}>
                    {r.Method} {r.Path} · {r.Live ? "Live" : r.StatusCode} ·{" "}
                    {r.Duration} ms ·{" "}
                    {new Date(r.Timestamp).toLocaleTimeString()} ·{" "}
                    {r.ID.slice(0, 8)}
                  </option>
                ))}
              </select>
            </label>
          )}
          {demo && (
            <div class="fg-actions">
              <button
                class="fg-btn"
                disabled={!!running}
                onClick={() => run(true)}
              >
                <ShieldX size={15} />
                {running === "blocked" ? "Checking…" : "Block at auth"}
              </button>
              <button
                class="fg-btn fg-primary"
                disabled={!!running}
                onClick={() => run(false)}
              >
                <Play size={14} fill="currentColor" />
                {running === "checkout" ? "Profiling…" : "Run checkout"}
              </button>
            </div>
          )}
        </header>
        {failed && (
          <p role="alert" class="fg-failed">
            Could not load the demo capture. Try running it again.
          </p>
        )}
        {request ? (
          <RequestProfile key={request.ID} request={request} />
        ) : (
          <div class="fg-empty">
            <Flame size={28} />
            <b>No requests yet</b>
            <p>
              Send a request with <code>govisual.WithProfiling(true)</code> or{" "}
              <code>govisual.WithTracing(true)</code> enabled.
            </p>
          </div>
        )}
      </article>
    </main>
  );
}

function RequestProfile({ request: r }: { request: RequestLog }) {
  const [data, setData] = useState<FlameGraphNode | null>(null);
  const [pending, setPending] = useState(true);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    if (r.Live || !r.PerformanceMetrics) {
      setPending(false);
      return;
    }
    const c = new AbortController();
    setFailed(false);
    setPending(true);
    api
      .getFlameGraph(r.ID, c.signal)
      .then((result) => {
        if (!c.signal.aborted) setData(result);
      })
      .catch((err) => {
        if (
          c.signal.aborted ||
          (err instanceof ApiError && [404, 501].includes(err.status))
        )
          return;
        setFailed(true);
      })
      .finally(() => {
        if (!c.signal.aborted) setPending(false);
      });
    return () => c.abort();
  }, [r.ID, r.Live, !!r.PerformanceMetrics, attempt]);
  return (
    <div>
      {failed && (
        <p role="alert" class="fg-failed">
          Could not load CPU samples.{" "}
          <button class="fg-btn" onClick={() => setAttempt(attempt + 1)}>
            Retry
          </button>
        </p>
      )}
      {pending && !r.Live && !data ? (
        <div class="fg-empty" role="status">
          Reading CPU samples…
        </div>
      ) : (
        <FlameGraph
          data={data}
          requestID={r.ID}
          spans={r.MiddlewareTrace}
          live={r.Live}
          elapsed={r.Duration}
          status={r.StatusCode}
          standalone
        />
      )}
    </div>
  );
}
