import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import type { GroupLifecycleState } from "../api/client";

export const LIFECYCLE_BADGE_CLASSES: Record<GroupLifecycleState, string> = {
  OPEN: "border-status-green-border bg-status-green-soft text-status-green-text",
  NOT_STARTED:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  CLOSED:
    "border-status-slate-border bg-status-slate-soft text-status-slate-text",
};

const LIFECYCLE_BADGE_VARIANTS = {
  OPEN: "success",
  NOT_STARTED: "warning",
  CLOSED: "muted",
} as const;

const LIFECYCLE_LABELS: Record<GroupLifecycleState, string> = {
  OPEN: "OPEN",
  NOT_STARTED: "NOT STARTED",
  CLOSED: "CLOSED",
};

/** Shared editorial status badge for group lifecycle states wrapping shadcn/ui Badge. */
export function LifecycleBadge({
  state,
  compact = false,
  className = "",
}: {
  state: GroupLifecycleState;
  compact?: boolean;
  className?: string;
}) {
  return (
    <Badge
      variant={LIFECYCLE_BADGE_VARIANTS[state]}
      className={cn(
        "rounded-xs font-medium",
        compact ? "px-1.5 py-0.5" : "px-2 py-0.5",
        className,
      )}
    >
      {state === "NOT_STARTED" ? LIFECYCLE_LABELS[state] : state}
    </Badge>
  );
}
