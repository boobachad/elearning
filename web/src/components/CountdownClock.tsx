import { Clock } from "lucide-react";
import { useEffect, useState } from "react";

export interface CountdownClockProps {
  mode: "elapsed" | "remaining";
  startedAt?: string | null;
  editableUntil?: string | null;
  variant?: "compact" | "banner";
}

function formatTimestamp(iso: string | null | undefined): string {
  if (!iso) {
    return "—";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return date.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function formatElapsed(
  startedAt: string | null | undefined,
  nowMs: number,
): string {
  if (!startedAt) {
    return "—";
  }
  const startMs = new Date(startedAt).getTime();
  if (Number.isNaN(startMs)) {
    return "—";
  }
  const totalSeconds = Math.max(0, Math.floor((nowMs - startMs) / 1000));
  const hours = String(Math.floor(totalSeconds / 3600)).padStart(2, "0");
  const minutes = String(Math.floor((totalSeconds % 3600) / 60)).padStart(
    2,
    "0",
  );
  const seconds = String(totalSeconds % 60).padStart(2, "0");
  return `${hours}:${minutes}:${seconds}`;
}

function formatRemaining(
  editableUntil: string | null | undefined,
  nowMs: number,
): string {
  if (!editableUntil) {
    return "window expired";
  }
  const targetMs = new Date(editableUntil).getTime();
  if (Number.isNaN(targetMs)) {
    return "window expired";
  }
  const diffMs = Math.max(0, targetMs - nowMs);
  if (diffMs === 0) {
    return "0m remaining";
  }
  const totalMinutes = Math.floor(diffMs / 60_000);
  const hours = Math.floor(totalMinutes / 60);
  const minutes = totalMinutes % 60;
  if (hours > 0) {
    return `${hours}h ${minutes}m remaining`;
  }
  const seconds = Math.floor((diffMs % 60_000) / 1000);
  if (minutes > 0) {
    return `${minutes}m remaining`;
  }
  return `${seconds}s remaining`;
}

/** Isolated 1-second timer leaf for LIVE elapsed and ENDED 24h edit countdowns. */
export function CountdownClock({
  mode,
  startedAt,
  editableUntil,
  variant = "compact",
}: CountdownClockProps) {
  const [nowMs, setNowMs] = useState(() => Date.now());

  useEffect(() => {
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, []);

  if (mode === "elapsed") {
    return (
      <span className="mono-id inline-flex items-center gap-1 rounded-xs border border-status-green-border/40 bg-status-green-soft px-2 py-0.5 text-xs font-medium text-status-green-text tabular-nums">
        <Clock className="h-3 w-3" aria-hidden="true" />
        <span>{formatElapsed(startedAt, nowMs)}</span>
      </span>
    );
  }

  const remaining = formatRemaining(editableUntil, nowMs);
  if (variant === "banner") {
    return (
      <span className="tabular-nums">
        Editable until {formatTimestamp(editableUntil)} ({remaining}).
      </span>
    );
  }

  return (
    <span className="mono-id inline-flex items-center gap-1 rounded-xs border border-status-amber-border/50 bg-status-amber-soft px-2 py-0.5 text-xs font-medium text-status-amber-text tabular-nums">
      <Clock className="h-3 w-3" aria-hidden="true" />
      <span>{remaining}</span>
    </span>
  );
}
