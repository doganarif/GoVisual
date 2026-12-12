import { h, Fragment } from "preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  Activity,
  ArrowLeft,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Clipboard,
  Flame,
  RotateCcw,
  Search,
  X,
} from "lucide-preact";
import type { FlameGraphNode } from "../lib/api";
import {
  cpuTree,
  flatten,
  fork,
  Frame,
  hotspots,
  layout,
  Mode,
  pathTo,
  percent,
  Span,
  time,
  timelineTree,
  shortName,
  wrapper,
} from "@/lib/flame";

interface FlameGraphProps {
  data: FlameGraphNode | null;
  spans?: Span[];
  elapsed?: number;
  status?: number;
  live?: boolean;
  requestID?: string;
  standalone?: boolean;
  width?: number;
  height?: number;
}

const heat = [
  "#ff8e69",
  "#ffad57",
  "#ff7684",
  "#ffc970",
  "#ff9665",
  "#ffa178",
  "#ff7372",
  "#ffd479",
  "#ff9390",
  "#ffb65c",
];
const colors: Record<string, string> = {
  middleware: "#aa9dfb",
  handler: "#70d7b1",
  function: "#79baff",
  http: "#ffc46f",
  sql: "#ff9867",
  custom: "#eab9ed",
};
const attention = (f: Frame) =>
  f.status === "Stopped here" ||
  f.status === "error" ||
  f.status === "unfinished";
function paint(f: Frame) {
  if (attention(f)) return "#ff7d7e";
  if (f.kind !== "cpu") return colors[f.kind] || colors.custom;
  let hash = 0;
  for (const ch of f.name)
    hash = (Math.imul(31, hash) + ch.charCodeAt(0)) >>> 0;
  return heat[hash % heat.length];
}
const source = (f: Frame) =>
  f.file + (f.lines.length ? ":" + f.lines.join(", ") : "");
function outcome(f: Frame) {
  if (f.status === "Stopped here") return f.status;
  if (f.next != null && f.status === "completed") return "next ×" + f.next;
  return f.status;
}

export function FlameGraph({
  data,
  spans,
  requestID,
  standalone,
  live,
  elapsed,
  status,
}: FlameGraphProps) {
  const cpu = useMemo(() => (data?.value ? cpuTree(data) : undefined), [data]);
  const trace = useMemo(
    () => (spans?.length ? timelineTree(spans) : undefined),
    [spans],
  );
  const [choice, choose] = useState<Mode | null>(null);
  const blocked = useMemo(
    () => trace && flatten(trace).some((f) => f.status === "Stopped here"),
    [trace],
  );
  const mode: Mode = choice || (cpu && !blocked ? "cpu" : "timeline");
  const root = mode === "cpu" ? cpu : trace;
  const skipped = spans?.[0]?.skipped;
  const [copied, copyState] = useState("");
  const timer = useRef<number>();
  useEffect(() => () => clearTimeout(timer.current), []);
  async function copy() {
    // Deliberately omit bodies, headers, raw URLs, query text and error values.
    const report = {
      request_id: requestID,
      status,
      wall_ns: trace?.total ?? (elapsed ?? 0) * 1e6,
      live: !!live,
      skipped,
      cpu: cpu
        ? {
            sampled_ns: cpu.total,
            samples: cpu.samples,
            hotspots: hotspots(cpu)
              .filter((f) => f.self)
              .slice(0, 20)
              .map(({ frame, self, total }) => ({
                name: frame.name,
                file: frame.file,
                lines: frame.lines,
                self_ns: self,
                total_ns: total,
                path: pathTo(cpu, frame)
                  .slice(1)
                  .map((n) => n.name),
              })),
          }
        : undefined,
      trace: trace
        ? flatten(trace).map((f) => ({
            id: f.id,
            name: f.name,
            kind: f.kind,
            file: f.file,
            lines: f.lines,
            start_ns: f.offset - trace.offset,
            total_ns: f.total,
            self_ns: f.self,
            status: f.status,
            next_calls: f.next,
            next_timing: f.timing,
          }))
        : undefined,
    };
    try {
      await navigator.clipboard.writeText(JSON.stringify(report, null, 2));
      copyState("Copied");
    } catch {
      copyState("Copy failed");
    }
    clearTimeout(timer.current);
    timer.current = window.setTimeout(() => copyState(""), 2000);
  }
  return (
    <div class="fg-shell">
      {standalone && (
        <div class="fg-summary">
          <div class="fg-modes">
            <button aria-pressed={mode === "cpu"} onClick={() => choose("cpu")}>
              <Flame size={16} /> CPU flame
            </button>
            <button
              aria-pressed={mode === "timeline"}
              onClick={() => choose("timeline")}
            >
              <Activity size={16} /> Timeline
            </button>
          </div>
          <div class="fg-stats">
            <span>
              <b>{time(trace?.total ?? (elapsed ?? 0) * 1e6)}</b> elapsed
            </span>
            {cpu && (
              <Fragment>
                <span>
                  <b>{time(cpu.total)}</b> CPU
                </span>
                <span>
                  <b>{cpu.samples}</b> samples
                </span>
              </Fragment>
            )}
            {trace && (
              <span>
                <b>{flatten(trace).length}</b> spans
              </span>
            )}
          </div>
          {(cpu || trace) && (
            <button
              class="fg-btn fg-copy"
              onClick={copy}
              aria-label={copied || "Copy for agent"}
              title="Copy CPU hotspots and execution spans as JSON"
            >
              <Clipboard size={14} />
              <span role="status">{copied || "Copy for agent"}</span>
            </button>
          )}
        </div>
      )}
      {skipped ? (
        <p class="fg-failed">
          {skipped} entries omitted at the trace limit. Self times may include
          unrecorded work.
        </p>
      ) : null}
      {root ? (
        <Explorer key={mode} root={root} mode={mode} />
      ) : (
        <div class="fg-empty">
          <b>
            {mode === "cpu" || !standalone
              ? "No CPU samples for this request"
              : "No execution timeline recorded"}
          </b>
          <p>
            {live ? (
              "The request is still running. CPU samples become available after it finishes."
            ) : mode === "cpu" || !standalone ? (
              <>
                Use <code>govisual.WithProfiling(true)</code> with{" "}
                <code>govisual.ProfileCPU</code>. Short or idle requests can
                miss the sampler. Only one CPU capture can run at a time.
              </>
            ) : (
              <>
                Enable <code>govisual.WithTracing(true)</code> and wrap calls
                with <code>TraceMiddleware</code>, <code>TraceHandler</code> or{" "}
                <code>TraceFunc</code>.
              </>
            )}
          </p>
        </div>
      )}
    </div>
  );
}

function Explorer({ root, mode }: { root: Frame; mode: Mode }) {
  const cpu = mode === "cpu";
  const [expanded, setExpanded] = useState(false);
  const [focus, setFocus] = useState("");
  const [hover, setHover] = useState("");
  const [point, setPoint] = useState<{
    x: number;
    y: number;
    above: boolean;
  } | null>(null);
  const [query, setQuery] = useState("");
  const container = useRef<HTMLDivElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const frames = useMemo(() => flatten(root), [root]);
  const index = useMemo(() => new Map(frames.map((f) => [f.id, f])), [frames]);
  const base = cpu && !expanded ? fork(root) : root;
  const zoom = index.get(focus) || base;
  const selection = index.get(hover) || zoom;
  const trail = useMemo(
    () =>
      pathTo(root, zoom).filter((f) => expanded || f === zoom || !wrapper(f)),
    [root, zoom, expanded],
  );
  const parents = useMemo(
    () =>
      pathTo(root, selection)
        .slice(0, -1)
        .filter((f) => expanded || !wrapper(f)),
    [root, selection, expanded],
  );
  const ancestry = useMemo(() => new Set(parents), [parents]);
  const caller = parents.at(-1);
  const start = trail.indexOf(base);
  const crumbs = trail.slice(Math.max(start, trail.length - 3, 0));
  const { cells, levels } = useMemo(
    () => layout(zoom, mode, !expanded),
    [zoom, mode, expanded],
  );
  const q = query.toLowerCase().trim();
  const matches = useMemo(
    () =>
      q
        ? frames.filter((f) =>
            [f.name, f.file || "", f.kind, f.status || ""].some((s) =>
              s.toLowerCase().includes(q),
            ),
          )
        : [],
    [q, frames],
  );
  const match = matches.indexOf(zoom);
  const hit = useMemo(() => new Set(matches), [matches]);
  const stopped = frames.find((f) => f.status === "Stopped here");
  const delegates = frames.filter((f) => f.next != null);
  const rows = useMemo(
    () =>
      cpu
        ? hotspots(root).filter((r) => r.self > 0)
        : frames
            .slice()
            .sort((a, b) => a.offset - b.offset)
            .map((frame) => ({
              frame,
              self: frame.self,
              total: frame.total,
              sites: 1,
            })),
    [frames, root, cpu],
  );
  const visible = rows.filter(({ frame }) => !q || hit.has(frame));
  function go(frame?: Frame) {
    setPoint(null);
    setHover("");
    setFocus(frame?.id || "");
  }
  function cycle(delta: number) {
    if (!matches.length) return;
    go(
      matches[
        (match < 0
          ? delta === 1
            ? 0
            : matches.length - 1
          : match + delta + matches.length) % matches.length
      ],
    );
  }
  function reset() {
    setQuery("");
    go();
  }
  useEffect(() => {
    const el = container.current;
    if (el) el.scrollTop = cpu ? el.scrollHeight : 0;
  }, [expanded, focus, cpu]);
  useEffect(() => {
    if (!point) return;
    const dismiss = () => setPoint(null);
    window.addEventListener("scroll", dismiss, true);
    return () => window.removeEventListener("scroll", dismiss, true);
  }, [point]);
  function gotoRow(frame: Frame) {
    go(frame);
    container.current?.scrollIntoView({ block: "nearest" });
  }
  return (
    <section
      class="fg-explorer"
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          setPoint(null);
          if (query) setQuery("");
          else go();
        }
        if (e.key === "/" && e.target !== search.current) {
          e.preventDefault();
          search.current?.focus();
        }
      }}
    >
      {point && hover && (
        <aside
          class="fg-tooltip"
          role="tooltip"
          style={{
            left: point.x + "px",
            top: point.y + "px",
            transform: point.above ? "translateY(-100%)" : "none",
          }}
        >
          <div>
            <i style={{ background: paint(selection) }} />
            <strong>{selection.name}</strong>
          </div>
          {selection.file && <p>{source(selection)}</p>}
          {caller && (
            <p>
              Called by <b>{shortName(caller.name)}</b>
            </p>
          )}
          <div class="fg-tip-stats">
            <span>
              Total<b>{time(selection.total)}</b>
            </span>
            <span>
              Self<b>{time(selection.self)}</b>
            </span>
            <span>
              {cpu ? "Samples" : "Start"}
              <b>
                {cpu ? selection.samples : time(selection.offset - root.offset)}
              </b>
            </span>
          </div>
          {!cpu && (
            <p class={attention(selection) ? "fg-failed" : ""}>
              {selection.kind} · {outcome(selection)}
            </p>
          )}
        </aside>
      )}
      <div class="fg-chart">
        <div class="fg-tools">
          <div class="fg-search">
            <Search size={15} />
            <input
              ref={search}
              aria-label="Search functions"
              placeholder="Search functions…"
              value={query}
              onInput={(e) => setQuery(e.currentTarget.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  cycle(e.shiftKey ? -1 : 1);
                }
              }}
            />
            {q && (
              <Fragment>
                <small role="status">
                  {match >= 0 ? match + 1 + "/" : ""}
                  {matches.length}
                </small>
                <button
                  aria-label="Previous match"
                  disabled={!matches.length}
                  onClick={() => cycle(-1)}
                >
                  <ChevronUp size={15} />
                </button>
                <button
                  aria-label="Next match"
                  disabled={!matches.length}
                  onClick={() => cycle(1)}
                >
                  <ChevronDown size={15} />
                </button>
                <button aria-label="Clear search" onClick={() => setQuery("")}>
                  <X size={14} />
                </button>
              </Fragment>
            )}
          </div>
          {cpu ? (
            <button
              class="fg-check"
              aria-pressed={expanded}
              onClick={() => {
                setExpanded(!expanded);
                go();
              }}
            >
              <i />
              Full stack
            </button>
          ) : (
            <div class="fg-key">
              {Object.entries(colors)
                .filter(([k]) => frames.some((f) => f.kind === k))
                .map(([k, c]) => (
                  <span key={k}>
                    <i style={{ background: c }} />
                    {k === "http" || k === "sql" ? k.toUpperCase() : k}
                  </span>
                ))}
            </div>
          )}
          <button class="fg-reset" disabled={!focus && !q} onClick={reset}>
            <RotateCcw size={14} /> Reset zoom
          </button>
        </div>
        {stopped && (
          <button class="fg-denied" onClick={() => go(stopped)}>
            <b>{stopped.name}</b> stopped the chain without calling next.{" "}
            <ChevronRight size={14} />
          </button>
        )}
        {focus && (
          <div class="fg-path">
            <button
              aria-label="Zoom out"
              onClick={() =>
                go(zoom === base ? undefined : trail[trail.length - 2])
              }
            >
              <ArrowLeft size={15} />
            </button>
            {start >= 0 && crumbs[0] !== base && (
              <button onClick={() => go()}>…</button>
            )}
            {crumbs.map((f) => (
              <button key={f.id} onClick={() => go(f)} title={f.name}>
                <ChevronRight size={13} />
                <span>{shortName(f.name)}</span>
              </button>
            ))}
          </div>
        )}
        <div class="fg-plot">
          <div class="fg-scale">
            {[0, 0.25, 0.5, 0.75, 1].map((p) => (
              <span key={p}>
                {cpu
                  ? p * 100 + "%"
                  : time(zoom.offset - root.offset + p * zoom.total)}
              </span>
            ))}
          </div>
          <div class="fg-scroll" ref={container}>
            <div
              class="fg-cells"
              style={{ height: Math.max(cpu ? 4 : 1, levels) * 30 + "px" }}
            >
              {[0.25, 0.5, 0.75].map((x) => (
                <i style={{ left: x * 100 + "%" }} key={x} />
              ))}
              {cells.map(({ frame: f, row, x, width }) => {
                const name = shortName(f.name);
                const desc =
                  f.name +
                  " · " +
                  time(f.total) +
                  " total · " +
                  time(f.self) +
                  " self" +
                  (f.file ? " · " + source(f) : "");
                return (
                  <button
                    key={f.id}
                    class={
                      "fg-cell" +
                      (q && !hit.has(f) ? " fg-dim" : "") +
                      (hover === f.id
                        ? " fg-over"
                        : hover && ancestry.has(f)
                          ? " fg-ancestor"
                          : "")
                    }
                    aria-label={"Zoom into " + desc}
                    onPointerEnter={(e) => {
                      if (e.pointerType === "touch") return;
                      const rect = e.currentTarget.getBoundingClientRect();
                      const x = Math.min(
                        window.innerWidth - 322,
                        Math.max(10, e.clientX - 152),
                      );
                      const y = rect.top > 216 ? rect.top - 8 : rect.bottom + 8;
                      setPoint({ x, y, above: rect.top > 216 });
                      setHover(f.id);
                    }}
                    onPointerLeave={() => {
                      setPoint(null);
                      setHover("");
                    }}
                    onFocus={() => setHover(f.id)}
                    onBlur={() => {
                      setPoint(null);
                      setHover("");
                    }}
                    onClick={() => go(f)}
                    style={{
                      left: "min(calc(100% - 3px), " + 100 * x + "%)",
                      width: "max(3px, calc(" + 100 * width + "% - 1.5px))",
                      [cpu ? "bottom" : "top"]: row * 30 + "px",
                      backgroundColor: paint(f),
                    }}
                  >
                    <span>{name}</span>
                    <small>{attention(f) ? f.status : time(f.total)}</small>
                  </button>
                );
              })}
            </div>
          </div>
        </div>
        <div class="fg-inspect">
          <div class="fg-location">
            <i style={{ background: paint(selection) }} />
            <strong title={selection.name}>{shortName(selection.name)}</strong>
            {selection.file && (
              <span title={source(selection)}>{source(selection)}</span>
            )}
          </div>
          <div class="fg-measures">
            {!cpu && (
              <span class={attention(selection) ? "fg-failed" : ""}>
                {outcome(selection)}
              </span>
            )}
            <span>
              Self <b>{time(selection.self)}</b>
            </span>
            <span>
              Total <b>{time(selection.total)}</b>
            </span>
            <span>
              <b>{percent(selection.total, root.total)}</b> of{" "}
              {cpu ? "CPU" : "request"}
            </span>
          </div>
        </div>
      </div>
      {!cpu && frames.length === 1 && (
        <p class="fg-hint">
          Only the handler was recorded. Add <code>TraceMiddleware</code> and{" "}
          <code>TraceFunc</code> to see nested calls.
        </p>
      )}
      {!cpu && delegates.length > 0 && (
        <Fragment>
          <div class="fg-table-title">
            <h3>
              Middleware <span>{delegates.length}</span>
            </h3>
            <span>Each row includes the time spent downstream.</span>
          </div>
          <div class="fg-table">
            <div class="fg-line fg-mw">
              <span>Middleware</span>
              <span>Before next</span>
              <span>In next</span>
              <span>After next</span>
              <span>Total</span>
            </div>
            {delegates.map((f) => (
              <button
                key={f.id}
                class="fg-line fg-mw"
                onClick={() => gotoRow(f)}
              >
                <span class="fg-fn">
                  <i style={{ background: paint(f) }} />
                  <b>{f.name}</b>
                </span>
                {f.timing ? (
                  <Fragment>
                    <span>{time(f.timing.before_ns)}</span>
                    <span>{time(f.timing.inside_ns)}</span>
                    <span>{time(f.timing.after_ns)}</span>
                  </Fragment>
                ) : (
                  <span
                    class={"fg-no-next" + (attention(f) ? " fg-failed" : "")}
                  >
                    {outcome(f)}
                  </span>
                )}
                <span>{time(f.total)}</span>
              </button>
            ))}
          </div>
        </Fragment>
      )}
      <div class="fg-table-title">
        <h3>
          {cpu ? "Hot functions" : "Execution order"}{" "}
          <span>{visible.length}</span>
        </h3>
        <span>
          {cpu
            ? "Width shows sampled CPU. Click a frame to zoom."
            : "Start time runs left to right. Click a call to inspect it."}
        </span>
      </div>
      <div class={"fg-table" + (cpu ? " fg-cpu" : "")}>
        <div class="fg-line fg-thead">
          <span>{cpu ? "Function" : "Call"}</span>
          <span>{cpu ? "Stack paths" : "Outcome"}</span>
          <span>Self</span>
          <span>Total</span>
          <span>{cpu ? "Self / CPU" : "Start"}</span>
        </div>
        {visible.map(({ frame: f, self, total, sites }) => (
          <button
            key={f.id}
            class={"fg-line" + (zoom === f ? " fg-chosen" : "")}
            title={f.name + " · " + (f.file ? source(f) : f.kind)}
            onClick={() => gotoRow(f)}
            onMouseEnter={() => setHover(f.id)}
            onMouseLeave={() => setHover("")}
          >
            <span class="fg-fn">
              <i style={{ background: paint(f) }} />
              <b>{shortName(f.name)}</b>
              <small>{cpu ? f.file : f.kind}</small>
              {!cpu && f !== root && (
                <small class="fg-parent">
                  from{" "}
                  {index.get(f.id.slice(0, f.id.lastIndexOf(".")))?.name ??
                    root.name}
                </small>
              )}
            </span>
            <span class={attention(f) ? "fg-failed" : ""}>
              {cpu ? sites : outcome(f)}
            </span>
            <span>{time(self)}</span>
            <span>{time(total)}</span>
            <span class="fg-share">
              {cpu ? (
                <Fragment>
                  <i>
                    <em
                      style={{
                        width: percent(self, root.total),
                        background: paint(f),
                      }}
                    />
                  </i>
                  {percent(self, root.total)}
                </Fragment>
              ) : (
                time(f.offset - root.offset)
              )}
            </span>
          </button>
        ))}
        {!visible.length && (
          <p class="fg-nohits">
            {matches.length
              ? "Press Enter to focus the matching stack frame."
              : "No matching calls."}
          </p>
        )}
      </div>
    </section>
  );
}
