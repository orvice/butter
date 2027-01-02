import { cn } from "@/lib/utils";
import { Signal, type SignalState } from "@/components/chat/motion";
import type { ReactNode } from "react";

/* --------------------------------- Status -------------------------------- */

export type RunStatus =
  | "running"
  | "success"
  | "failed"
  | "waiting"
  | "disabled"
  | "never";

const statusConfig: Record<RunStatus, { label: string; signal: SignalState }> = {
  running: { label: "Running", signal: "running" },
  success: { label: "Success", signal: "done" },
  failed: { label: "Failed", signal: "failed" },
  waiting: { label: "Waiting for input", signal: "waiting" },
  disabled: { label: "Disabled", signal: "off" },
  never: { label: "Never run", signal: "off" },
};

// StatusBadge says how something stands: the signal in the colour of its
// state, and a word for it. Every list uses it, so that a state looks the same
// everywhere.
export function StatusBadge({
  status,
  label,
  title,
  className,
}: {
  status: RunStatus;
  label?: string;
  title?: string;
  className?: string;
}) {
  const cfg = statusConfig[status];
  return (
    <span
      title={title}
      className={cn(
        "inline-flex min-w-0 items-center gap-2 text-[0.8rem] whitespace-nowrap",
        className,
      )}
    >
      <Signal state={cfg.signal} />
      <span className="truncate">{label ?? cfg.label}</span>
    </span>
  );
}

// StatusPending stands in for a state that is still being asked for.
export function StatusPending() {
  return (
    <span className="text-[0.8rem] text-muted-foreground">
      <span aria-hidden>…</span>
      <span className="sr-only">Checking</span>
    </span>
  );
}

/* ----------------------------- Agent avatar ------------------------------ */

const avatarTints = [
  "bg-running-muted text-running-foreground",
  "bg-success-muted text-success-foreground",
  "bg-warning-muted text-warning-foreground",
  "bg-[oklch(0.94_0.06_75)] text-[oklch(0.45_0.1_65)] dark:bg-[oklch(0.34_0.06_75)] dark:text-[oklch(0.82_0.12_78)]",
  "bg-danger-muted text-danger-foreground",
];

function tintFor(name: string) {
  let hash = 0;
  for (let i = 0; i < name.length; i += 1) {
    hash = (hash * 31 + name.charCodeAt(i)) | 0;
  }
  return avatarTints[Math.abs(hash) % avatarTints.length];
}

export function AgentAvatar({
  name,
  iconUrl,
  size = "md",
  className,
}: {
  name: string;
  iconUrl?: string;
  size?: "sm" | "md" | "lg";
  className?: string;
}) {
  const sizes = {
    sm: "size-6 text-xs rounded-md",
    md: "size-8 text-sm rounded-md",
    lg: "size-10 text-base rounded-lg",
  };
  if (iconUrl) {
    return (
      <img
        src={iconUrl}
        alt=""
        aria-hidden
        className={cn(
          "shrink-0 object-cover outline outline-1 -outline-offset-1 outline-black/10 dark:outline-white/10",
          sizes[size],
          className,
        )}
      />
    );
  }
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center justify-center font-semibold uppercase",
        sizes[size],
        tintFor(name),
        className,
      )}
      aria-hidden
    >
      {name.trim().charAt(0) || "?"}
    </span>
  );
}

/* ------------------------------ Section label ---------------------------- */

export function SectionLabel({
  children,
  className,
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "px-2 text-[0.7rem] font-medium uppercase tracking-wide text-muted-foreground",
        className,
      )}
    >
      {children}
    </div>
  );
}
