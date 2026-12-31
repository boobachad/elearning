import { X } from "lucide-react";
import { Link } from "react-router-dom";
import type { SessionGroupSummary } from "../api/client";

/** Renders session participating group chips with per-audience sub-batch pills. */
export function ParticipatingGroups({
  groups,
  size = "compact",
  linkable = false,
  canRemove = false,
  busy = false,
  onRemove,
}: {
  groups: readonly SessionGroupSummary[];
  size?: "compact" | "detail";
  linkable?: boolean;
  canRemove?: boolean;
  busy?: boolean;
  onRemove?: (groupId: string, subBatchId?: string | null) => void;
}) {
  if (groups.length === 0) {
    return null;
  }

  const isSingle = groups.length === 1;
  const isLastGroup = groups.length <= 1;

  const chipClasses = isSingle
    ? size === "detail"
      ? "inline-flex items-center gap-2 rounded-sm border border-primary bg-surface-tint px-4 py-2 text-base font-semibold text-primary-hover"
      : "inline-flex items-center gap-1.5 rounded-sm border border-primary bg-surface-tint px-3.5 py-1.5 text-sm font-semibold text-primary-hover"
    : size === "detail"
      ? "inline-flex items-center gap-2 rounded-sm border border-border-control/50 bg-surface px-3.5 py-1.5 text-sm font-medium text-ink-strong"
      : "inline-flex items-center gap-1.5 rounded-sm border border-border-hairline bg-surface-muted px-3 py-1 text-sm font-medium text-ink-strong";

  return (
    <>
      {groups.map((grp) => (
        <span
          key={`${grp.id}:${grp.sub_batch?.id ?? "whole"}`}
          className={chipClasses}
        >
          {linkable ? (
            <Link
              to={
                grp.group_type === "ACADEMIC"
                  ? `/groups/${grp.slug}`
                  : `/special-groups/${grp.slug}`
              }
              className={
                isSingle
                  ? "text-primary-hover hover:underline"
                  : "hover:text-primary hover:underline"
              }
            >
              {grp.name}
            </Link>
          ) : (
            <span>{grp.name}</span>
          )}
          {grp.sub_batch ? (
            <span className="inline-flex items-center rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 text-xs font-medium text-ink-muted">
              {grp.sub_batch.name}
            </span>
          ) : null}
          {canRemove && onRemove ? (
            <button
              type="button"
              disabled={isLastGroup || busy}
              aria-label={`Remove ${grp.sub_batch ? `${grp.name} (${grp.sub_batch.name})` : grp.name}`}
              title={
                isLastGroup
                  ? "Cannot remove the last participating group"
                  : `Remove ${grp.name}`
              }
              onClick={() => {
                onRemove(grp.id, grp.sub_batch?.id ?? null);
              }}
              className="inline-flex h-5 w-5 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-status-red-text disabled:cursor-not-allowed disabled:opacity-40"
            >
              <X className="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          ) : null}
        </span>
      ))}
    </>
  );
}
