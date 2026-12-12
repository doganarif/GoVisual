import { ProfilePage } from "./components/ProfilePage";
import { Review } from "./components/Review";
import { h, Fragment } from "preact";
import { useEffect, useMemo, useState } from "preact/hooks";
import { api, RequestLog } from "./lib/api";
import { Navigation, View, currentView } from "./components/Navigation";
import { RequestList } from "./components/RequestList";
import { DetailPane } from "./components/DetailPane";
import { AgentActivity } from "./components/AgentActivity";
import { EnvironmentInfo } from "./components/EnvironmentInfo";
import { RequestComparison } from "./components/RequestComparison";
import { RequestReplay } from "./components/RequestReplay";
import { Analytics } from "./components/Analytics";

type StatusFilter = Set<"2xx" | "3xx" | "4xx" | "5xx">;

// Slow threshold (ms): anything at or above this lands in the Slow view.
// Matches the default profiling threshold on the server (10ms) but bumped to
// 200ms to be useful as a triage tool rather than a profiler.
const SLOW_MS = 200;

function isErrorRequest(request: RequestLog): boolean {
  return (
    request.StatusCode >= 400 ||
    Boolean(request.Error?.trim()) ||
    Boolean(request.PanicStack?.trim())
  );
}

function dedupeRequests(requests: RequestLog[]): RequestLog[] {
  const seen = new Set<string>();
  return requests.filter((request) => {
    if (seen.has(request.ID)) return false;
    seen.add(request.ID);
    return true;
  });
}

export function App() {
  const [requests, setRequests] = useState<RequestLog[]>([]);
  const [view, setView] = useState<View>(currentView);
  useEffect(() => {
    const navigate = () => setView(currentView());
    window.addEventListener("hashchange", navigate);
    return () => window.removeEventListener("hashchange", navigate);
  }, []);
  const navigate = (next: View) => {
    setView(next);
    if (location.hash !== "#" + next) location.hash = next;
  };
  const [selected, setSelected] = useState<RequestLog | null>(null);

  // Search + status filter live at the App level so they persist across view
  // changes — switching from Inbox to Errors and back shouldn't drop the
  // user's typed filter.
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>(new Set());

  const [compareIds, setCompareIds] = useState<string[]>([]);
  const [showComparison, setShowComparison] = useState(false);
  const [replayRequest, setReplayRequest] = useState<RequestLog | null>(null);
  const [live, setLive] = useState(false);
  const [demo, setDemo] = useState(false);
  const [streaming, setStreaming] = useState(false);
  const [streamError, setStreamError] = useState(false);

  const [onlyActive, setOnlyActive] = useState(false);
  const [active, setActive] = useState<RequestLog[]>([]);
  const [detail, setDetail] = useState<RequestLog | null>(null);
  const activeId = selected?.Live ? selected.ID : "";
  useEffect(() => {
    if (!["inbox", "errors", "slow", "flame"].includes(view)) return;
    const c = new AbortController();
    let timer: number;
    async function refresh() {
      try {
        if (!document.hidden) {
          const [all, current] = await Promise.all([
            api.active("", c.signal),
            activeId ? api.active(activeId, c.signal) : Promise.resolve([]),
          ]);
          if (!c.signal.aborted) {
            setActive(all);
            setDetail(current[0] || null);
          }
        }
      } catch {
        if (!c.signal.aborted) {
          setActive([]);
          setDetail(null);
        }
      }
      if (!c.signal.aborted)
        timer = window.setTimeout(refresh, activeId ? 500 : 1000);
    }
    refresh();
    return () => {
      c.abort();
      clearTimeout(timer);
    };
  }, [activeId, view]);

  // Initial fetch + live subscription.
  useEffect(() => {
    const controller = new AbortController();
    // SSE sends an authoritative snapshot as soon as it connects. If that
    // beats the REST request, do not let the older REST response overwrite it.
    let receivedLiveEvent = false;
    api
      .getRequests(controller.signal)
      .then(({ data, demo }) => {
        setDemo(demo);
        if (!receivedLiveEvent) setRequests(dedupeRequests(data));
      })
      .catch((err) => {
        if (err?.name !== "AbortError") console.error(err);
      });

    const es = api.subscribeToEvents(
      (event) => {
        receivedLiveEvent = true;
        setLive(true);
        if (event.kind === "snapshot") {
          setRequests(dedupeRequests(event.data));
          return;
        }
        setRequests((prev) => dedupeRequests([...event.data, ...prev]));
      },
      () => setLive(false),
    );

    return () => {
      controller.abort();
      es.close();
    };
  }, []);

  // Derive the request list for the current view + filters. Memoized so the
  // expensive filter pass doesn't run on every render.
  const filtered = useMemo(() => {
    const finished = new Set(requests.map((r) => r.ID));
    let out = [...active.filter((r) => !finished.has(r.ID)), ...requests];
    if (onlyActive) out = out.filter((r) => r.Live);
    if (view === "errors") {
      out = out.filter(isErrorRequest);
    } else if (view === "slow") {
      out = out.filter((r) => r.Duration >= SLOW_MS);
    }
    if (statusFilter.size > 0) {
      out = out.filter((r) => {
        const k = statusKey(r.StatusCode);
        return k ? statusFilter.has(k) : false;
      });
    }
    if (search.trim()) {
      const q = search.trim().toLowerCase();
      out = out.filter((r) =>
        [r.Method, r.Path, String(r.StatusCode), r.ID].some((value) =>
          value?.toLowerCase().includes(q),
        ),
      );
    }
    return out;
  }, [active, requests, view, statusFilter, search, onlyActive]);

  const errorCount = useMemo(
    () => requests.filter(isErrorRequest).length,
    [requests],
  );

  // Keep the selected request in sync with the visible list. If the user
  // switches views and the selected request is filtered out, drop the
  // selection so the right pane shows the empty state rather than a row
  // that doesn't appear anywhere.
  useEffect(() => {
    if (!selected || view === "flame") return;
    const current = filtered.find((r) => r.ID === selected.ID);
    if (selected.Live && current && !current.Live) {
      setSelected(current);
      return;
    }
    if (
      !current &&
      (!selected.Live ||
        search ||
        statusFilter.size ||
        view !== "inbox" ||
        onlyActive)
    ) {
      setSelected(null);
    }
  }, [filtered, selected?.ID, view]);

  // Keep selection by ID while the completed SSE snapshot catches up.
  const current = selected?.Live
    ? requests.find((r) => r.ID === selected.ID) ||
      (detail?.ID === selected.ID
        ? detail
        : active.find((r) => r.ID === selected.ID)) ||
      selected
    : selected;

  // The checkout demo advertises this endpoint explicitly. Never request an
  // application route on mount or infer it from the visible scenario names.
  const startStream = async () => {
    if (!demo || streaming) return;
    setStreaming(true);
    setStreamError(false);
    try {
      const response = await fetch("/stream", {
        redirect: "error",
        cache: "no-store",
      });
      const id = response.headers.get("X-GoVisual-Request-ID");
      if (!response.ok || !id) {
        await response.body?.cancel();
        throw new Error("Missing demo stream");
      }
      const [row] = await api.active(id);
      if (!row) throw new Error("Stream finished");
      setSearch("");
      setOnlyActive(false);
      setStatusFilter(new Set());
      setActive((prev) => dedupeRequests([row, ...prev]));
      setDetail(row);
      setSelected(row);
      navigate("inbox");
      await response.text();
    } catch {
      setStreamError(true);
    } finally {
      setStreaming(false);
    }
  };

  const handleClearAll = async () => {
    try {
      await api.clearRequests();
      setRequests([]);
      setSelected(null);
      setCompareIds([]);
    } catch (err) {
      console.error("Failed to clear requests:", err);
    }
  };

  const handleCompareToggle = (req: RequestLog) => {
    setCompareIds((prev) =>
      prev.includes(req.ID)
        ? prev.filter((id) => id !== req.ID)
        : [...prev, req.ID],
    );
  };

  const handleImport = (incoming: RequestLog[]) => {
    setRequests((prev) => {
      const merged = [...prev];
      const seen = new Set(merged.map((r) => r.ID));
      for (const r of incoming) {
        if (!seen.has(r.ID)) merged.push(r);
      }
      return merged;
    });
  };

  // The request views share a list and a detail pane.
  const isListView = view === "inbox" || view === "errors" || view === "slow";

  return (
    <div class="gv-app text-zinc-950">
      <Navigation
        active={view}
        onChange={navigate}
        errorCount={errorCount}
        connected={live}
      />
      {streamError && (
        <p class="gv-stream-error" role="alert">
          Could not open the demo stream. Restart the demo and try again.
        </p>
      )}
      <div
        class={
          "gv-workspace" + (isListView && current ? " gv-show-detail" : "")
        }
      >
        {isListView ? (
          <Fragment>
            <RequestList
              title={titleFor(view)}
              subtitle={subtitleFor(view)}
              requests={filtered}
              selectedId={selected?.ID}
              onSelect={setSelected}
              statusFilter={statusFilter}
              onStatusFilterChange={setStatusFilter}
              search={search}
              onSearchChange={setSearch}
              onlyActive={onlyActive}
              onActiveChange={setOnlyActive}
              demoStream={demo && view === "inbox" ? startStream : undefined}
              streaming={streaming}
              shortcutsEnabled={!showComparison && !replayRequest}
            />
            <DetailPane
              request={current}
              onBack={() => setSelected(null)}
              count={filtered.length}
              onFirst={() => setSelected(filtered[0] ?? null)}
              onReplay={current?.Live ? undefined : setReplayRequest}
              onCompareAdd={current?.Live ? undefined : handleCompareToggle}
              comparePending={
                selected ? compareIds.includes(selected.ID) : false
              }
            />
          </Fragment>
        ) : view === "flame" ? (
          <ProfilePage
            requests={requests}
            selected={current}
            active={active}
            onSelect={setSelected}
            onCapture={(row) => {
              setRequests((prev) => dedupeRequests([row, ...prev]));
              setSelected(row);
            }}
            demo={demo}
          />
        ) : view === "review" ? (
          <Review
            demoStream={demo ? startStream : undefined}
            streaming={streaming}
          />
        ) : view === "analytics" ? (
          <Analytics
            requests={requests}
            onClearAll={handleClearAll}
            onImport={handleImport}
          />
        ) : view === "agents" ? (
          <AgentActivity demo={demo} />
        ) : (
          <EnvironmentView />
        )}
      </div>

      {/* Floating bar for batch compare. Only appears when 2+ items are checked. */}
      {isListView && compareIds.length >= 2 && (
        <div class="gv-compare fixed left-1/2 -translate-x-1/2 bottom-6 bg-zinc-900 text-white rounded-full shadow-xl px-5 py-2.5 flex items-center gap-4 text-sm z-40">
          <span class="font-medium">{compareIds.length} selected</span>
          <div class="w-px h-4 bg-white/20" />
          <button
            onClick={() => setShowComparison(true)}
            class="hover:text-zinc-200"
          >
            Compare
          </button>
          <button
            onClick={() => setCompareIds([])}
            class="text-zinc-400 hover:text-white text-xs"
          >
            Clear
          </button>
        </div>
      )}

      {showComparison && (
        <div class="fixed inset-0 bg-black/50 flex items-center justify-center z-50 p-6">
          <div class="bg-white rounded-lg p-6 max-w-7xl w-full max-h-[90vh] overflow-auto">
            <RequestComparison
              requestIds={compareIds}
              allRequests={requests}
              onClose={() => {
                setShowComparison(false);
                setCompareIds([]);
              }}
            />
          </div>
        </div>
      )}

      {replayRequest && (
        <div class="fixed inset-0 bg-black/50 flex items-center justify-center z-50 p-6">
          <div class="bg-white rounded-lg p-6 max-w-4xl w-full max-h-[90vh] overflow-auto">
            <RequestReplay
              request={replayRequest}
              onClose={() => setReplayRequest(null)}
            />
          </div>
        </div>
      )}
    </div>
  );
}

function statusKey(s: number): "2xx" | "3xx" | "4xx" | "5xx" | null {
  if (s >= 200 && s < 300) return "2xx";
  if (s >= 300 && s < 400) return "3xx";
  if (s >= 400 && s < 500) return "4xx";
  if (s >= 500) return "5xx";
  return null;
}

function titleFor(v: View): string {
  switch (v) {
    case "flame":
      return "Flame graph";
    case "review":
      return "Behavior review";
    case "inbox":
      return "Inbox";
    case "errors":
      return "Errors";
    case "slow":
      return "Slow";
    case "analytics":
      return "Analytics";
    case "agents":
      return "Agents";
    case "environment":
      return "Environment";
  }
}

function subtitleFor(v: View): string | undefined {
  switch (v) {
    case "errors":
      return "HTTP errors, captured errors, and panics";
    case "slow":
      return `Duration ≥ ${SLOW_MS}ms`;
    default:
      return undefined;
  }
}

function EnvironmentView() {
  return (
    <main class="flex-1 overflow-auto">
      <header class="px-4 sm:px-8 pt-6 pb-4">
        <h1 class="text-2xl font-semibold tracking-tight">Environment</h1>
        <p class="text-sm text-zinc-500 mt-1">
          Server runtime and explicitly allowlisted environment variables.
        </p>
      </header>
      <div class="px-4 sm:px-8 pb-8">
        <EnvironmentInfo />
      </div>
    </main>
  );
}
