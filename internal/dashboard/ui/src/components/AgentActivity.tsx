import { h } from "preact";
import { ArrowUpRight, Check, Copy, Terminal, Plug } from "lucide-preact";
import { useEffect, useState } from "preact/hooks";
import { AgentActivity as Entry, api } from "@/lib/api";
import { cn } from "@/lib/utils";

// AgentActivity shows what a coding agent has done through the MCP endpoint.
// Empty state means either no agent connected yet, or the host didn't wire
// govisual.WithActivityLog + mcp.WithActivityLog through — we show a hint.
export function AgentActivity({ demo }: { demo: boolean }) {
  const [unavailable, setUnavailable] = useState(false);
  const [entries, setEntries] = useState<Entry[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let alive = true;
    const load = () => {
      api
        .getAgentActivity()
        .then((data) => {
          if (alive) {
            setUnavailable(false);
            setEntries(data || []);
            setLoading(false);
          }
        })
        .catch(() => {
          if (alive) {
            setUnavailable(true);
            setLoading(false);
          }
        });
    };
    load();
    const t = setInterval(load, 3000);
    return () => {
      alive = false;
      clearInterval(t);
    };
  }, []);

  return (
    <main class="flex-1 flex flex-col bg-white overflow-hidden">
      <header class="px-4 sm:px-8 pt-6 pb-4 border-b border-zinc-200">
        <h1 class="text-2xl font-semibold tracking-tight">Agent activity</h1>
        <p class="text-sm text-zinc-500 mt-1">
          Recent MCP tool calls, newest first. Refreshes every 3 seconds.
        </p>
      </header>
      <div class="flex-1 overflow-auto p-4 sm:p-8">
        {unavailable && (
          <p role="status" class="gv-stream-error">
            Unable to refresh activity. Retrying in 3 seconds.
          </p>
        )}
        {loading ? (
          <div class="text-xs text-zinc-500 text-center py-8">Loading…</div>
        ) : entries.length === 0 ? (
          <EmptyState demo={demo} unavailable={unavailable} />
        ) : (
          <ul class="border border-zinc-200 rounded-lg divide-y divide-zinc-100">
            {entries.map((e, i) => (
              <li key={i} class="px-4 py-3 text-xs">
                <div class="flex items-baseline gap-2 flex-wrap">
                  <span class="text-zinc-400 font-mono shrink-0">
                    {formatTime(e.time)}
                  </span>
                  <span
                    class={cn(
                      "px-1.5 py-0.5 rounded font-mono text-[11px]",
                      e.mutating
                        ? "bg-amber-50 text-amber-700"
                        : "bg-blue-50 text-blue-700",
                    )}
                  >
                    {e.tool}
                  </span>
                  <span class="text-zinc-500 font-mono">
                    {formatDuration(e.duration)}
                  </span>
                  {e.error && (
                    <span class="text-red-600 font-mono truncate">
                      {e.error}
                    </span>
                  )}
                </div>
                {e.args && Object.keys(e.args).length > 0 && (
                  <div class="mt-1 pl-4 flex flex-wrap gap-x-3 gap-y-0.5 text-[11px] font-mono text-zinc-500">
                    {Object.entries(e.args).map(([k, v]) => (
                      <span key={k}>
                        <span class="text-zinc-400">{k}=</span>
                        <span class="text-zinc-700 break-all">{v}</span>
                      </span>
                    ))}
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </main>
  );
}

const mcpExample = `log := store.NewActivityLog(200)
app := govisual.Wrap(mux,
    govisual.WithStore(st),
    govisual.WithActivityLog(log),
)
root.Handle("/mcp", gvmcp.Handler(st,
    gvmcp.WithActivityLog(log),
))
root.Handle("/", app)`;

function EmptyState({
  demo,
  unavailable,
}: {
  demo: boolean;
  unavailable: boolean;
}) {
  const [mcp, setMCP] = useState(false);
  const [copied, setCopied] = useState(false);
  const example = mcp
    ? mcpExample
    : demo
      ? `govisual verify -demo -variant retry
govisual verify -demo -variant stable-key`
      : `go install github.com/doganarif/govisual/v3/cmd/govisual@v3.1.0
govisual skill`;
  const choose = (isMcp: boolean) => {
    setMCP(isMcp);
    setCopied(false);
  };
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(example);
      setCopied(true);
    } catch {
      window.prompt("Copy the example", example);
    }
  };
  return (
    <section class="gv-setup">
      <h2>
        {demo
          ? "Try the workflow with a coding agent"
          : "Connect your coding agent"}
      </h2>
      <p>
        {demo
          ? "The demo runs locally with simulated payments. It does not start an MCP server."
          : unavailable
            ? "Set up a terminal workflow or connect an MCP client."
            : "No MCP calls have been recorded yet. You can also use GoVisual from a terminal."}
      </p>
      <div role="group" aria-label="Integration">
        <button aria-pressed={!mcp} onClick={() => choose(false)}>
          <Terminal size={16} />
          Terminal
        </button>
        <button aria-pressed={mcp} onClick={() => choose(true)}>
          <Plug size={16} />
          MCP
        </button>
      </div>
      <p>
        {mcp
          ? "Share a store and activity log between your Go handler and MCP endpoint. Mount both on your local server."
          : demo
            ? "With the CLI installed, run each check separately. The first exits with code 1. The second passes with one simulated write."
            : "Install the CLI and print the project instructions. Give those instructions to your coding agent alongside a request or a reviewed case."}
      </p>
      <pre>
        <code>{example}</code>
      </pre>
      <footer>
        <button onClick={copy}>
          {copied ? <Check size={15} /> : <Copy size={15} />}
          {copied ? "Copied" : mcp ? "Copy Go snippet" : "Copy commands"}
        </button>
        <a
          href="https://github.com/doganarif/GoVisual/blob/main/docs/claude-code.md"
          target="_blank"
          rel="noopener noreferrer"
        >
          Setup guide <ArrowUpRight size={15} />
        </a>
      </footer>
      <p>
        {mcp
          ? "To run behavior checks over MCP, also pass the same review suite to both handlers."
          : "Use Agent brief in Behavior review to share the failing check and call sequence. Only MCP activity appears in this log."}
      </p>
    </section>
  );
}

function formatTime(iso: string): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return "";
  return (
    d.toLocaleTimeString("en-US", { hour12: false }) +
    "." +
    String(d.getMilliseconds()).padStart(3, "0")
  );
}

function formatDuration(ns: number): string {
  if (!ns) return "0ms";
  const ms = ns / 1_000_000;
  if (ms < 1) return Math.round(ns / 1000) + "μs";
  if (ms < 1000) return ms.toFixed(1) + "ms";
  return (ms / 1000).toFixed(2) + "s";
}
