import { h } from "preact";
import { useState, useRef, useEffect } from "preact/hooks";
import {
  Bot,
  ChartNoAxesColumn,
  ChevronDown,
  CircleAlert,
  Clock3,
  Flame,
  Github,
  GitCompare,
  Inbox,
  Monitor,
  Moon,
  Sun,
} from "lucide-preact";
import { useTheme } from "@/hooks/useTheme";

const pages = [
  { id: "inbox", label: "Inbox", Icon: Inbox },
  { id: "errors", label: "Errors", Icon: CircleAlert },
  { id: "slow", label: "Slow", Icon: Clock3 },
  { id: "flame", label: "Flame graph", Icon: Flame },
  { id: "review", label: "Behavior review", Icon: GitCompare },
  { id: "analytics", label: "Analytics", Icon: ChartNoAxesColumn },
  { id: "agents", label: "Agents", Icon: Bot },
  { id: "environment", label: "Environment", Icon: Monitor },
] as const;

export type View = (typeof pages)[number]["id"];
export function currentView(): View {
  return pages.find((p) => "#" + p.id === location.hash)?.id ?? "inbox";
}

interface Props {
  active: View;
  onChange: (view: View) => void;
  errorCount: number;
  connected: boolean;
}

export function Navigation({ active, onChange, errorCount, connected }: Props) {
  const [theme, toggleTheme] = useTheme();
  const [open, setOpen] = useState(false);
  const container = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const section = pages.find((p) => p.id === active)!;
  const themeAction =
    theme === "dark" ? "Switch to light theme" : "Switch to dark theme";
  useEffect(() => {
    if (!open) return;
    const dismiss = (e: Event) => {
      if (!container.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("focusin", dismiss);
    return () => {
      document.removeEventListener("pointerdown", dismiss);
      document.removeEventListener("focusin", dismiss);
    };
  }, [open]);
  return (
    <header class="gv-header">
      <a
        class="gv-brand"
        href="https://github.com/doganarif/GoVisual"
        target="_blank"
        rel="noopener noreferrer"
        aria-label="GoVisual on GitHub"
      >
        <svg viewBox="0 0 32 32" width={30} height={30} aria-hidden="true">
          <rect width="32" height="32" rx="8" fill="var(--gv-accent)" />
          <path
            d="M22 11a8 8 0 1 0 1 10v-5h-7"
            fill="none"
            stroke="var(--gv-on-accent)"
            stroke-width="3"
            stroke-linecap="round"
          />
        </svg>
        <span>GoVisual</span>
      </a>
      <div
        class="gv-switch"
        ref={container}
        onKeyDown={(e) => {
          if (open && e.key === "Escape") {
            setOpen(false);
            trigger.current?.focus();
          }
        }}
      >
        <button
          ref={trigger}
          class="gv-picker"
          aria-expanded={open}
          aria-controls="sections"
          onClick={() => setOpen(!open)}
        >
          {section.label}
          <ChevronDown size={16} />
        </button>
        <nav
          id="sections"
          aria-label="Dashboard"
          class={open ? "gv-expanded" : ""}
        >
          {pages.map(({ id, Icon, label }) => (
            <button
              key={id}
              aria-label={label}
              aria-current={active === id ? "page" : undefined}
              onClick={() => {
                if (open) trigger.current?.focus();
                setOpen(false);
                onChange(id);
              }}
            >
              <Icon size={16} aria-hidden="true" />
              {label}
              {id === "errors" && errorCount > 0 && (
                <span class="gv-error-count">
                  {errorCount > 99 ? "99+" : errorCount}
                </span>
              )}
            </button>
          ))}
        </nav>
      </div>
      <div class="gv-actions">
        <div
          class="gv-connection"
          title={
            connected ? "Receiving requests" : "Waiting for the event stream"
          }
          role="status"
        >
          <i class={connected ? "gv-connected" : ""} />
          <span>{connected ? "Live" : "Connecting"}</span>
        </div>
        <button
          aria-label={themeAction}
          title={themeAction}
          onClick={toggleTheme}
        >
          {theme === "dark" ? <Sun size={18} /> : <Moon size={18} />}
        </button>
        <a
          href="https://github.com/doganarif/GoVisual"
          target="_blank"
          rel="noopener noreferrer"
          aria-label="View source"
          title="View source"
        >
          <Github size={18} />
        </a>
      </div>
    </header>
  );
}
