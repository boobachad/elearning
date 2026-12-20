import { Lock, X } from "lucide-react";
import { Link } from "react-router-dom";
import type { SessionGroupSummary, SubBatchRef } from "../api/client";

/** Renders session participating group chips without type badges, emphasizing a single group and sizing up multi-group chips. */
export function ParticipatingGroups({
  groups,
  size = "compact",
  linkable = false,
  canRemove = false,
  busy = false,
  subBatch = null,
  onRemove,
}: {
  groups: readonly SessionGroupSummary[];
  size?: "compact" | "detail";
  linkable?: boolean;
  canRemove?: boolean;
  busy?: boolean;
  subBatch?: SubBatchRef | null | undefined;
  onRemove?: (groupId: string) => void;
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
        <span key={grp.id} className={chipClasses}>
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
          {canRemove && onRemove ? (
            <button
              type="button"
              disabled={isLastGroup || busy}
              aria-label={`Remove ${grp.name}`}
              title={
                isLastGroup
                  ? "Cannot remove the last participating group"
                  : `Remove ${grp.name}`
              }
              onClick={() => {
                onRemove(grp.id);
              }}
              className="inline-flex h-5 w-5 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-status-red-text disabled:cursor-not-allowed disabled:opacity-40"
            >
              <X className="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          ) : null}
        </span>
      ))}
      {subBatch ? (
        <span className="inline-flex items-center gap-1 rounded-xs border border-status-slate-border bg-status-slate-soft px-2.5 py-1 text-xs font-medium text-status-slate-text">
          <Lock className="h-3 w-3" aria-hidden="true" />
          <span>Locked to sub-batch {subBatch.name}</span>
        </span>
      ) : null}
    </>
  );
}
