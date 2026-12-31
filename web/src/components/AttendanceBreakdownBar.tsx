import type { AttendanceStatusCount, AttendanceStatusTone } from "@/api/client";
import { cn } from "@/lib/utils";

const TONE_SEGMENT_CLASS: Record<AttendanceStatusTone, string> = {
  positive: "bg-status-green-text",
  negative: "bg-status-red-text",
  warning: "bg-status-amber-text",
  neutral: "bg-border-control",
};

const TONE_DOT_CLASS: Record<AttendanceStatusTone, string> = {
  positive: "bg-status-green-text",
  negative: "bg-status-red-text",
  warning: "bg-status-amber-text",
  neutral: "bg-ink-muted",
};

export const TONE_BADGE_CLASS: Record<AttendanceStatusTone, string> = {
  positive:
    "border-status-green-border bg-status-green-soft text-status-green-text",
  negative: "border-status-red-border bg-status-red-soft text-status-red-text",
  warning:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  neutral: "border-border-hairline bg-surface-muted text-ink-strong",
};

interface AttendanceBreakdownBarProps {
  sessionsConducted: number;
  statusCounts: readonly AttendanceStatusCount[];
  totalLabel?: string;
  compact?: boolean;
  className?: string;
}

/**
 * Calm, neutral proportional attendance breakdown bar (SSOT §7 Tremor CategoryBar pattern).
 * Renders visual segments with `aria-hidden="true"` paired with exact `tabular-nums` HTML text.
 */
export function AttendanceBreakdownBar({
  sessionsConducted,
  statusCounts,
  totalLabel = "Conducted",
  compact = false,
  className,
}: AttendanceBreakdownBarProps) {
  const visible = statusCounts.filter((s) => s.count > 0);

  if (sessionsConducted === 0) {
    return (
      <p className={cn("text-xs text-ink-muted tabular-nums", className)}>
        No attendance taken yet
      </p>
    );
  }

  return (
    <div className={cn("space-y-2", className)}>
      <div
        aria-hidden="true"
        className={cn(
          "flex w-full overflow-hidden rounded-pill bg-surface-muted gap-0.5",
          compact ? "h-1.5" : "h-2",
        )}
      >
        {visible.map((bucket) => (
          <div
            key={bucket.status_id}
            style={{ width: `${Math.max(bucket.percentage, 1)}%` }}
            className={cn(
              "h-full first:rounded-l-pill last:rounded-r-pill transition-[width] duration-200 ease-[var(--ease-out)]",
              TONE_SEGMENT_CLASS[bucket.tone],
            )}
          />
        ))}
      </div>

      <div
        className={cn(
          "flex flex-wrap items-center gap-x-3 gap-y-1 tabular-nums",
          compact ? "text-xs" : "text-xs sm:text-sm",
        )}
      >
        <span className="font-medium text-ink-strong">
          {totalLabel}: {sessionsConducted}
        </span>
        {visible.map((bucket) => (
          <span
            key={bucket.status_id}
            className="inline-flex items-center gap-1.5 text-ink-muted"
          >
            <span
              aria-hidden="true"
              className={cn(
                "h-2 w-2 shrink-0 rounded-pill",
                TONE_DOT_CLASS[bucket.tone],
              )}
            />
            <span>
              {bucket.label}:{" "}
              <strong className="font-medium text-ink-strong">
                {bucket.count}
              </strong>{" "}
              ({bucket.percentage}%)
            </span>
          </span>
        ))}
      </div>
    </div>
  );
}
