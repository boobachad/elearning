import { Clock } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { formatTimestamp } from "@/lib/date";

export type CountdownClockProps =
  | {
      mode: "elapsed";
      startedAt: string;
      variant?: "compact" | "banner";
      serverOffsetMs?: number;
    }
  | {
      mode: "remaining";
      editableUntil: string | null;
      variant?: "compact" | "banner";
      serverOffsetMs?: number;
      onExpire?: () => void;
    };

function formatElapsed(startedAt: string, nowMs: number): string {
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

function formatRemaining(editableUntil: string | null, nowMs: number): string {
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

/** Isolated 1-second timer leaf for LIVE elapsed and ENDED 24h edit countdowns with visibility/online re-sync and expiry callback. */
export function CountdownClock(props: CountdownClockProps) {
  const { mode, variant = "compact", serverOffsetMs = 0 } = props;
  const startedAt = mode === "elapsed" ? props.startedAt : undefined;
  const editableUntil = mode === "remaining" ? props.editableUntil : undefined;
  const onExpire = mode === "remaining" ? props.onExpire : undefined;
  const onExpireRef = useRef(onExpire);
  useEffect(() => {
    onExpireRef.current = onExpire;
  }, [onExpire]);
  const expiredFiredRef = useRef(false);

  const [nowMs, setNowMs] = useState(() => Date.now() + serverOffsetMs);

  useEffect(() => {
    expiredFiredRef.current = false;
    const readNow = () => Date.now() + serverOffsetMs;

    if (mode === "elapsed") {
      if (!startedAt || Number.isNaN(Date.parse(startedAt))) {
        return;
      }
      const syncNow = () => setNowMs(readNow());
      let timer: number | null = null;
      const startTimer = () => {
        if (timer === null) {
          timer = window.setInterval(syncNow, 1000);
        }
      };
      const stopTimer = () => {
        if (timer !== null) {
          window.clearInterval(timer);
          timer = null;
        }
      };
      if (document.visibilityState === "visible") {
        startTimer();
      }
      const handleVisibility = () => {
        if (document.visibilityState === "visible") {
          syncNow();
          startTimer();
        } else {
          stopTimer();
        }
      };
      document.addEventListener("visibilitychange", handleVisibility);
      window.addEventListener("online", syncNow);
      return () => {
        stopTimer();
        document.removeEventListener("visibilitychange", handleVisibility);
        window.removeEventListener("online", syncNow);
      };
    }

    const targetMs = editableUntil ? Date.parse(editableUntil) : Number.NaN;
    if (Number.isNaN(targetMs)) {
      return;
    }

    const checkTick = (): boolean => {
      const nextNow = readNow();
      setNowMs(nextNow);
      if (nextNow >= targetMs) {
        if (!expiredFiredRef.current) {
          expiredFiredRef.current = true;
          onExpireRef.current?.();
        }
        return true;
      }
      return false;
    };

    if (checkTick()) {
      return;
    }

    const timer = window.setInterval(() => {
      if (checkTick()) {
        window.clearInterval(timer);
      }
    }, 1000);

    const handleResync = () => {
      if (document.visibilityState === "hidden") {
        return;
      }
      if (checkTick()) {
        window.clearInterval(timer);
      }
    };

    document.addEventListener("visibilitychange", handleResync);
    window.addEventListener("online", handleResync);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", handleResync);
      window.removeEventListener("online", handleResync);
    };
  }, [mode, startedAt, editableUntil, serverOffsetMs]);

  if (mode === "elapsed") {
    return (
      <span className="mono-id inline-flex items-center gap-1 rounded-xs border border-status-green-border/40 bg-status-green-soft px-2 py-0.5 text-xs font-medium text-status-green-text tabular-nums">
        <Clock className="h-3 w-3" aria-hidden="true" />
        <span>{formatElapsed(props.startedAt, nowMs)}</span>
      </span>
    );
  }

  const remaining = formatRemaining(props.editableUntil, nowMs);
  if (variant === "banner") {
    return (
      <span className="tabular-nums">
        Editable until {formatTimestamp(props.editableUntil)} ({remaining}).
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
