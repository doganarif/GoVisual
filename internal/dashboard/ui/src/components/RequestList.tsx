import { h, Fragment } from "preact";
import { useMemo, useRef, useLayoutEffect } from "preact/hooks";
import { Search, X, Radio, Check, Inbox } from "lucide-preact";
import { RequestLog } from "@/lib/api";
import { cn } from "@/lib/utils";

interface RequestListProps {
  title: string;
  subtitle?: string;
  requests: RequestLog[];
  selectedId?: string;
  onSelect: (req: RequestLog) => void;
  // statusFilter: which status-class chips are active. Empty set = all.
  statusFilter: Set<"2xx" | "3xx" | "4xx" | "5xx">;
  onStatusFilterChange: (next: Set<"2xx" | "3xx" | "4xx" | "5xx">) => void;
  search: string;
  onSearchChange: (q: string) => void;
  onlyActive: boolean;
  onActiveChange: (value: boolean) => void;
  shortcutsEnabled: boolean;
  demoStream?: () => void;
  streaming: boolean;
}

const methodColor: Record<string, string> = {
  GET: "text-blue-700",
  POST: "text-emerald-700",
  PUT: "text-amber-700",
  PATCH: "text-amber-700",
  DELETE: "text-red-700",
  HEAD: "text-zinc-500",
  OPTIONS: "text-zinc-500",
};

const statusPillClass = (status: number) => {
  if (status >= 200 && status < 300) return "bg-emerald-50 text-emerald-700";
  if (status >= 300 && status < 400) return "bg-amber-50 text-amber-700";
  if (status >= 400 && status < 500) return "bg-orange-50 text-orange-700";
  if (status >= 500) return "bg-red-50 text-red-700";
  return "bg-zinc-100 text-zinc-700";
};

function bucket(ts: string): string {
  // Group by HH:MM in local time. This matches what the user reads in the row,
  // so the headers line up with row timestamps without surprises.
  const d = new Date(ts);
  if (isNaN(d.getTime())) return "";
  const today = new Date();
  const sameDay =
    d.getFullYear() === today.getFullYear() &&
    d.getMonth() === today.getMonth() &&
    d.getDate() === today.getDate();
  const hh = d.getHours().toString().padStart(2, "0");
  const mm = d.getMinutes().toString().padStart(2, "0");
  return sameDay ? `Today, ${hh}:${mm}` : d.toLocaleString();
}

export function RequestList({
  title,
  subtitle,
  requests,
  selectedId,
  onSelect,
  statusFilter,
  onStatusFilterChange,
  search,
  onSearchChange,
  onlyActive,
  onActiveChange,
  shortcutsEnabled,
  demoStream,
  streaming,
}: RequestListProps) {
  // Pre-group rows by their HH:MM bucket. useMemo so we don't re-bucket on
  // every render — relevant when the list is long and SSE ticks frequently.
  const groups = useMemo(() => {
    const out: { label: string; items: RequestLog[] }[] = [];
    let last = "";
    for (const r of requests) {
      const b = bucket(r.Timestamp);
      if (!out.length || b !== last) {
        out.push({ label: b, items: [r] });
        last = b;
      } else {
        out[out.length - 1].items.push(r);
      }
    }
    return out;
  }, [requests]);

  const toggle = (k: "2xx" | "3xx" | "4xx" | "5xx") => {
    const next = new Set(statusFilter);
    if (next.has(k)) next.delete(k);
    else next.add(k);
    onStatusFilterChange(next);
  };

  const query = useRef<HTMLInputElement>(null);
  const rows = useRef<HTMLDivElement>(null);
  const filtering = search || statusFilter.size > 0 || onlyActive;
  const clear = () => {
    onSearchChange("");
    onStatusFilterChange(new Set());
    onActiveChange(false);
    query.current?.focus();
  };

  useLayoutEffect(() => {
    if (!shortcutsEnabled) return;
    const onKey = (e: KeyboardEvent) => {
      if (
        e.altKey ||
        e.ctrlKey ||
        e.metaKey ||
        e.shiftKey ||
        e.defaultPrevented ||
        e.isComposing
      )
        return;
      const target = e.target as HTMLElement;
      if (
        target.closest(
          "input,textarea,select,[contenteditable=true],[role=dialog],.gv-expanded",
        )
      )
        return;
      if (e.key === "/" && query.current?.getClientRects().length) {
        e.preventDefault();
        query.current.focus();
        query.current.select();
        return;
      }
      if (!requests.length || !["j", "k"].includes(e.key)) return;
      const current = requests.findIndex((r) => r.ID === selectedId);
      const next =
        current < 0
          ? 0
          : Math.max(
              0,
              Math.min(requests.length - 1, current + (e.key === "j" ? 1 : -1)),
            );
      e.preventDefault();
      onSelect(requests[next]);
      rows.current
        ?.querySelectorAll("button")
        [next]?.scrollIntoView({ block: "nearest" });
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [requests, selectedId, shortcutsEnabled, onSelect]);

  return (
    <aside class="gv-list" aria-label="Requests">
      <header>
        <div class="gv-list-title">
          <h1>{title}</h1>
          <span>
            {requests.length} {requests.length === 1 ? "request" : "requests"}
          </span>
        </div>
        {subtitle && <p>{subtitle}</p>}
        <div class="gv-filter">
          <Search size={16} aria-hidden="true" />
          <input
            ref={query}
            aria-label="Filter requests"
            aria-keyshortcuts="/"
            value={search}
            onInput={(e) => onSearchChange(e.currentTarget.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                onSearchChange("");
                e.currentTarget.blur();
              }
              if (e.key === "Enter" && requests[0]) {
                e.currentTarget.blur();
                onSelect(requests[0]);
              }
            }}
            placeholder="Path, method, status or ID"
          />
          {search ? (
            <button
              aria-label="Clear search"
              onClick={() => {
                onSearchChange("");
                query.current?.focus();
              }}
            >
              <X size={15} />
            </button>
          ) : (
            <kbd>/</kbd>
          )}
        </div>
        <div class="gv-filters" role="group" aria-label="Filter requests">
          {(["2xx", "3xx", "4xx", "5xx"] as const).map((k) => (
            <button
              key={k}
              aria-pressed={statusFilter.has(k)}
              onClick={() => toggle(k)}
            >
              {k}
            </button>
          ))}
          <button
            aria-pressed={onlyActive}
            onClick={() => onActiveChange(!onlyActive)}
            title="Only show requests in progress"
          >
            <Radio size={14} /> Active
          </button>
        </div>
      </header>
      <div class="gv-rows" ref={rows}>
        {!groups.length ? (
          <div class="gv-no-rows">
            {filtering ? (
              <Search size={21} />
            ) : title === "Errors" ? (
              <Check size={21} />
            ) : (
              <Inbox size={21} />
            )}
            <strong>
              {filtering
                ? "No matching requests"
                : title === "Inbox"
                  ? "Waiting for requests"
                  : title === "Slow"
                    ? "No slow requests"
                    : "No errors captured"}
            </strong>
            {filtering ? (
              <button onClick={clear}>Clear filters</button>
            ) : (
              title === "Inbox" && (
                <p>Send a request to your Go app to see it here.</p>
              )
            )}
          </div>
        ) : (
          groups.map((g, i) => (
            <Fragment key={g.label + i}>
              <div class="gv-bucket">{g.label}</div>
              {g.items.map((r) => (
                <button
                  class="gv-row"
                  key={r.ID}
                  onClick={() => onSelect(r)}
                  aria-pressed={r.ID === selectedId}
                >
                  <span class="gv-row-top">
                    <b class={methodColor[r.Method] || "text-zinc-700"}>
                      {r.Method}
                    </b>
                    <span class={cn("gv-code", statusPillClass(r.StatusCode))}>
                      {r.Live ? "In progress" : r.StatusCode}
                    </span>
                    <time>{formatDuration(r.Duration)}</time>
                  </span>
                  <span class="gv-path" title={r.Path}>
                    {r.Path}
                  </span>
                </button>
              ))}
            </Fragment>
          ))
        )}
      </div>
      {demoStream && (
        <button class="gv-try" onClick={demoStream} disabled={streaming}>
          <Radio size={16} /> {streaming ? "Streaming…" : "Try live stream"}
        </button>
      )}
      <footer>
        <span>
          <kbd>J</kbd>
          <kbd>K</kbd> Navigate
        </span>
        <span>
          <kbd>/</kbd> Filter
        </span>
      </footer>
    </aside>
  );
}

function formatDuration(d: number): string {
  if (d < 1) return "<1ms";
  if (d < 1000) return `${d}ms`;
  return `${(d / 1000).toFixed(2)}s`;
}
