import type { FlameGraphNode } from "./api";

export type NextTiming = {
  before_ns: number;
  inside_ns: number;
  after_ns: number;
};
export type Span = {
  name: string;
  type: string;
  status: string;
  duration: number;
  duration_ns?: number;
  start_ns?: number;
  start_time?: string;
  file?: string;
  line?: number;
  next_calls?: number;
  skipped?: number;
  next_timing?: NextTiming;
  children?: Span[];
  details?: { status?: number };
};

export type Frame = {
  id: string;
  name: string;
  kind: string;
  file?: string;
  lines: number[];
  total: number;
  self: number;
  offset: number;
  samples?: number;
  status?: string;
  next?: number;
  timing?: NextTiming;
  children: Frame[];
};
export type Mode = "cpu" | "timeline";

export function time(ns: number): string {
  if (!ns) return "0 ms";
  if (ns < 1000) return Math.round(ns) + " ns";
  if (ns < 1e6) return +(ns / 1000).toFixed(1) + " µs";
  if (ns < 1e9) return +(ns / 1e6).toFixed(2) + " ms";
  return +(ns / 1e9).toFixed(2) + " s";
}

export function percent(n: number, denom: number) {
  return (denom ? (100 * n) / denom : 0).toFixed(1) + "%";
}

export const shortName = (name: string) =>
  name.slice(name.lastIndexOf("/") + 1);

// pprof values already include descendants. Group sibling call sites of the
// same function without merging distinct caller paths or recursive invocations.
export function cpuTree(root: FlameGraphNode): Frame {
  function fold(nodes: FlameGraphNode[], id: string, offset: number): Frame {
    const first = nodes[0];
    const total = nodes.reduce((sum, n) => sum + n.value, 0);
    const branches = new Map<string, FlameGraphNode[]>();
    for (const node of nodes)
      for (const child of node.children || []) {
        const key = child.name + "\0" + (child.file || "");
        if (!branches.has(key)) branches.set(key, []);
        branches.get(key)!.push(child);
      }
    let pos = offset;
    const children = Array.from(branches.values(), (group, i) => {
      const child = fold(group, id + "." + i, pos);
      pos += child.total;
      return child;
    });
    return {
      id,
      name: first.name === "root" ? "All samples" : first.name,
      kind: "cpu",
      file: first.file,
      lines: [...new Set(nodes.map((n) => n.line || 0).filter(Boolean))].sort(
        (a, b) => a - b,
      ),
      total,
      self: Math.max(0, total - (pos - offset)),
      offset,
      children,
      samples: nodes.reduce((sum, n) => sum + (n.samples || 0), 0),
    };
  }
  return fold([root], "0", 0);
}

export function timelineTree(spans: Span[]): Frame | undefined {
  if (!spans.length) return;
  const origin = Date.parse(spans[0].start_time || "");
  function from(s: Span, id: string, top: boolean): Frame {
    const stamp = Date.parse(s.start_time || "");
    const offset =
      s.start_ns ??
      (Number.isFinite(stamp - origin) ? (stamp - origin) * 1e6 : 0);
    const total = Math.max(
      0,
      s.duration_ns ?? (s.duration || 0) * (top ? 1e6 : 1),
    );
    const children = (s.children || [])
      .map((child, i) => from(child, id + "." + i, false))
      .sort((a, b) => a.offset - b.offset);
    // Subtract the union of child intervals. Parallel work covers time once.
    let covered = 0,
      end = offset;
    for (const c of children) {
      const stop = Math.min(offset + total, c.offset + c.total);
      covered += Math.max(0, stop - Math.max(end, c.offset));
      end = Math.max(end, stop);
    }
    return {
      id,
      name: s.name || "Unnamed",
      kind: s.type || "custom",
      file: s.file,
      lines: s.line ? [s.line] : [],
      offset,
      total,
      self: Math.max(0, total - covered),
      next: s.next_calls,
      timing: s.next_timing,
      status:
        s.next_calls === 0 && s.status === "completed"
          ? "Stopped here"
          : s.type === "http" && s.details?.status
            ? "HTTP " + s.details.status
            : s.status,
      children,
    };
  }
  const roots = spans.map((s, i) => from(s, String(i), true));
  if (roots.length === 1) return roots[0];
  const total = Math.max(...roots.map((n) => n.offset + n.total));
  return {
    id: "root",
    name: "Request",
    kind: "handler",
    lines: [],
    total,
    self: 0,
    offset: 0,
    children: roots,
  };
}

export function flatten(f: Frame): Frame[] {
  const result: Frame[] = [];
  function visit(n: Frame) {
    result.push(n);
    n.children.forEach(visit);
  }
  visit(f);
  return result;
}

export function pathTo(root: Frame, target: Frame) {
  const path: Frame[] = [];
  function visit(n: Frame): boolean {
    path.push(n);
    if (n === target || n.children.some(visit)) return true;
    path.pop();
    return false;
  }
  visit(root);
  return path;
}

export function wrapper(frame: Frame) {
  return (
    frame.kind === "cpu" &&
    frame.self === 0 &&
    (frame.name === "github.com/doganarif/govisual/v3.TraceFunc" ||
      /\.func\d+(?:\.\d+)*$/.test(frame.name))
  );
}

// Concentrate on the first branching stack without discarding its ancestors.
// If the fork is an instrumentation wrapper, start at its named caller.
export function fork(root: Frame) {
  let n = root,
    caller = root;
  while (n.children.length === 1 && !n.self && n.children[0].children.length) {
    if (!wrapper(n)) caller = n;
    n = n.children[0];
  }
  return wrapper(n) ? caller : n;
}
export interface Cell {
  frame: Frame;
  row: number;
  x: number;
  width: number;
}

// A level can contain concurrent siblings. Pack them into non-overlapping
// lanes; all positions remain relative to the selected interval.
export function layout(root: Frame, mode: Mode, compact: boolean) {
  const cells: Cell[] = [];
  const ends: number[] = [];
  const base = Math.max(1, root.total);
  function visit(frame: Frame, row: number) {
    const x = Math.max(0, (frame.offset - root.offset) / base);
    const width = Math.max(0, Math.min(1 - x, frame.total / base));
    const hide = compact && frame !== root && mode === "cpu" && wrapper(frame);
    if (!hide) {
      while ((ends[row] ?? -1) > x + 1e-10) row++;
      ends[row] = x + width;
      cells.push({ frame, row, x, width });
      row++;
    }
    for (const child of frame.children) visit(child, row);
  }
  visit(root, 0);
  return { cells, levels: ends.length };
}

// Group self time across callers. A recursive function's inclusive weight
// counts each incoming sample at most once.
export function hotspots(root: Frame) {
  const rows = new Map<
    string,
    { frame: Frame; self: number; total: number; sites: number }
  >();
  const seen = new Set<string>();
  function visit(f: Frame) {
    const key = f.name + "\0" + (f.file || "");
    const row = rows.get(key) || { frame: f, self: 0, total: 0, sites: 0 };
    row.self += f.self;
    row.sites++;
    if (f.self > row.frame.self) row.frame = f;
    const repeat = seen.has(key);
    if (!repeat) row.total += f.total;
    rows.set(key, row);
    seen.add(key);
    f.children.forEach(visit);
    if (!repeat) seen.delete(key);
  }
  visit(root);
  return Array.from(rows.values()).sort(
    (a, b) => b.self - a.self || b.total - a.total,
  );
}
