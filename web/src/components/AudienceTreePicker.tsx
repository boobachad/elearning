import { ChevronDown, ChevronRight, Search, X } from "lucide-react";
import { useMemo, useState } from "react";
import type {
  AcademicGroup,
  AcademicSubBatch,
  SessionAcademicAudienceInput,
  TeachingSessionSummary,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { Checkbox } from "@/components/ui/checkbox";

export interface AudienceLiveConflictMap {
  /** Keyed by `academicGroupId` for whole-cohort conflict reason. */
  wholeByGroup: Record<string, string>;
  /** Keyed by `${academicGroupId}:${subBatchId}` for sub-batch conflict reason. */
  bySubBatch: Record<string, string>;
}

/**
 * Computes exact live-session conflicts per SSOT §4.2:
 * - If whole cohort A is live -> whole A AND every sub-batch of A conflict.
 * - If sub-batch A1 is live -> whole A AND A1 conflict (A2 remains free).
 */
export function buildAudienceLiveConflicts(
  liveSessions: readonly TeachingSessionSummary[],
): AudienceLiveConflictMap {
  const wholeByGroup: Record<string, string> = {};
  const bySubBatch: Record<string, string> = {};
  const wholeLiveGroups = new Set<string>();

  for (const sess of liveSessions) {
    if (sess.lifecycle_state !== "LIVE" || sess.group_type !== "ACADEMIC") {
      continue;
    }
    const label = sess.subject_code
      ? `Live in ${sess.subject_code}`
      : `Live in ${sess.title}`;
    for (const grp of sess.groups) {
      if (grp.group_type !== "ACADEMIC") {
        continue;
      }
      if (!grp.sub_batch) {
        wholeLiveGroups.add(grp.id);
        wholeByGroup[grp.id] = label;
      } else {
        wholeByGroup[grp.id] = wholeByGroup[grp.id] ?? label;
        bySubBatch[`${grp.id}:${grp.sub_batch.id}`] = label;
      }
    }
  }

  return {
    wholeByGroup,
    bySubBatch: new Proxy(bySubBatch, {
      get(target, prop: string) {
        if (prop in target) {
          return target[prop];
        }
        const colonIdx = prop.indexOf(":");
        if (colonIdx > 0) {
          const gid = prop.slice(0, colonIdx);
          if (wholeLiveGroups.has(gid)) {
            return wholeByGroup[gid];
          }
        }
        return undefined;
      },
    }),
  };
}

interface AudienceTreePickerProps {
  groups: readonly AcademicGroup[];
  knownGroupsById: Readonly<Record<string, AcademicGroup>>;
  fallbackGroupLabels?: Readonly<Record<string, string>>;
  subBatchesByGroup: Readonly<Record<string, readonly AcademicSubBatch[]>>;
  loadingSubBatchesByGroup: Readonly<Record<string, boolean>>;
  subBatchErrorsByGroup?: Readonly<Record<string, string>>;
  value: readonly SessionAcademicAudienceInput[];
  onChange: (next: SessionAcademicAudienceInput[]) => void;
  onExpandGroup: (group: AcademicGroup) => void;
  searchQuery: string;
  onSearchQueryChange: (q: string) => void;
  liveSessions: readonly TeachingSessionSummary[];
  isLoading?: boolean;
  disabled?: boolean;
}

const MAX_VISIBLE_CHIPS = 5;

/**
 * Modern hierarchical Cohort -> Sub-batch audience picker (SSOT §7).
 * - Tri-state Radix Checkbox on parent cohorts
 * - Selected items surfaced first (`showSelectedOptionsFirst`)
 * - Live-conflicting items marked `aria-disabled="true"` (keyboard-focusable) with inline reason badge
 * - Inline `Unassigned (N)` badge + warning `AlertBanner` when bifurcated cohorts have unbatched students
 */
export function AudienceTreePicker({
  groups,
  knownGroupsById,
  fallbackGroupLabels,
  subBatchesByGroup,
  loadingSubBatchesByGroup,
  subBatchErrorsByGroup,
  value,
  onChange,
  onExpandGroup,
  searchQuery,
  onSearchQueryChange,
  liveSessions,
  isLoading = false,
  disabled = false,
}: AudienceTreePickerProps) {
  const [expandedIds, setExpandedIds] = useState<Set<string>>(() => new Set());
  const [chipsExpanded, setChipsExpanded] = useState(false);

  const conflicts = useMemo(
    () => buildAudienceLiveConflicts(liveSessions),
    [liveSessions],
  );

  const wholeSelectedSet = useMemo(() => {
    const s = new Set<string>();
    for (const item of value) {
      if (!item.sub_batch_id) {
        s.add(item.academic_group_id);
      }
    }
    return s;
  }, [value]);

  const subBatchSelectedByGroup = useMemo(() => {
    const map = new Map<string, Set<string>>();
    for (const item of value) {
      if (item.sub_batch_id) {
        let set = map.get(item.academic_group_id);
        if (!set) {
          set = new Set<string>();
          map.set(item.academic_group_id, set);
        }
        set.add(item.sub_batch_id);
      }
    }
    return map;
  }, [value]);

  const selectedGroupIds = useMemo(() => {
    const s = new Set<string>();
    for (const item of value) {
      s.add(item.academic_group_id);
    }
    return s;
  }, [value]);

  const sortedGroups = useMemo(() => {
    return [...groups].sort((a, b) => {
      const aSel = selectedGroupIds.has(a.id) ? 0 : 1;
      const bSel = selectedGroupIds.has(b.id) ? 0 : 1;
      if (aSel !== bSel) {
        return aSel - bSel;
      }
      return a.label.localeCompare(b.label, undefined, { sensitivity: "base" });
    });
  }, [groups, selectedGroupIds]);

  const bifurcatedUnassignedGroups = useMemo(() => {
    const list: Array<{ label: string; count: number }> = [];
    for (const [gid, sbSet] of subBatchSelectedByGroup.entries()) {
      if (sbSet.size === 0 || wholeSelectedSet.has(gid)) {
        continue;
      }
      const grp =
        groups.find((g) => g.id === gid) ?? knownGroupsById[gid] ?? null;
      if (grp && grp.unassigned_student_count > 0) {
        list.push({ label: grp.label, count: grp.unassigned_student_count });
      }
    }
    return list;
  }, [groups, knownGroupsById, subBatchSelectedByGroup, wholeSelectedSet]);

  const selectedChips = useMemo(() => {
    return value.map((aud) => {
      const grp =
        groups.find((g) => g.id === aud.academic_group_id) ??
        knownGroupsById[aud.academic_group_id];
      const grpLabel =
        grp?.label ??
        fallbackGroupLabels?.[aud.academic_group_id] ??
        aud.academic_group_id;
      if (!aud.sub_batch_id) {
        return {
          key: `${aud.academic_group_id}:whole`,
          label: grpLabel,
          audience: aud,
        };
      }
      const sb = (subBatchesByGroup[aud.academic_group_id] ?? []).find(
        (s) => s.id === aud.sub_batch_id,
      );
      return {
        key: `${aud.academic_group_id}:${aud.sub_batch_id}`,
        label: sb ? `${grpLabel} · ${sb.name}` : `${grpLabel} · Sub-batch`,
        audience: aud,
      };
    });
  }, [fallbackGroupLabels, groups, knownGroupsById, subBatchesByGroup, value]);

  const visibleChips = chipsExpanded
    ? selectedChips
    : selectedChips.slice(0, MAX_VISIBLE_CHIPS);
  const hiddenChipCount = Math.max(
    0,
    selectedChips.length - visibleChips.length,
  );

  const toggleExpand = (group: AcademicGroup) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(group.id)) {
        next.delete(group.id);
      } else {
        next.add(group.id);
        onExpandGroup(group);
      }
      return next;
    });
  };

  const toggleWholeGroup = (group: AcademicGroup) => {
    if (disabled || conflicts.wholeByGroup[group.id]) {
      return;
    }
    const isWhole = wholeSelectedSet.has(group.id);
    const hasSubBatches =
      (subBatchSelectedByGroup.get(group.id)?.size ?? 0) > 0;
    const withoutGroup = value.filter((a) => a.academic_group_id !== group.id);
    if (isWhole || hasSubBatches) {
      onChange(withoutGroup);
    } else {
      onChange([
        ...withoutGroup,
        { academic_group_id: group.id, sub_batch_id: null },
      ]);
    }
  };

  const toggleSubBatch = (group: AcademicGroup, subBatch: AcademicSubBatch) => {
    const conflictKey = `${group.id}:${subBatch.id}`;
    if (disabled || conflicts.bySubBatch[conflictKey]) {
      return;
    }
    const groupSubs = subBatchesByGroup[group.id] ?? [];
    const currentlyWhole = wholeSelectedSet.has(group.id);
    const withoutGroup = value.filter((a) => a.academic_group_id !== group.id);

    if (currentlyWhole) {
      // Unchecking one sub-batch from a whole cohort leaves all other non-conflicting sub-batches selected
      const remaining = groupSubs
        .filter(
          (sb) =>
            sb.id !== subBatch.id &&
            !conflicts.bySubBatch[`${group.id}:${sb.id}`],
        )
        .map((sb) => ({
          academic_group_id: group.id,
          sub_batch_id: sb.id,
        }));
      onChange([...withoutGroup, ...remaining]);
      return;
    }

    const currentSubs = new Set(subBatchSelectedByGroup.get(group.id) ?? []);
    if (currentSubs.has(subBatch.id)) {
      currentSubs.delete(subBatch.id);
    } else {
      currentSubs.add(subBatch.id);
    }

    const nextForGroup: SessionAcademicAudienceInput[] = Array.from(
      currentSubs,
    ).map((sbId) => ({
      academic_group_id: group.id,
      sub_batch_id: sbId,
    }));
    onChange([...withoutGroup, ...nextForGroup]);
  };

  const removeAudience = (target: SessionAcademicAudienceInput) => {
    onChange(
      value.filter(
        (a) =>
          !(
            a.academic_group_id === target.academic_group_id &&
            (a.sub_batch_id ?? null) === (target.sub_batch_id ?? null)
          ),
      ),
    );
  };

  return (
    <div className="space-y-2.5">
      <div className="flex items-center justify-between gap-2">
        <span className="block text-sm font-medium text-ink-strong">
          Participating OPEN cohorts &amp; sub-batches
        </span>
        {value.length > 0 ? (
          <button
            type="button"
            disabled={disabled}
            onClick={() => onChange([])}
            className="text-xs font-medium text-ink-muted hover:text-ink-strong disabled:opacity-50"
          >
            Clear selection ({value.length})
          </button>
        ) : null}
      </div>

      {bifurcatedUnassignedGroups.length > 0 ? (
        <AlertBanner
          variant="warning"
          message={bifurcatedUnassignedGroups
            .map(
              (g) =>
                `${g.label} has ${g.count} unassigned ${g.count === 1 ? "student" : "students"} who will not be included in sub-batch sessions.`,
            )
            .join(" ")}
        />
      ) : null}

      {selectedChips.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1.5">
          {visibleChips.map((chip) => (
            <span
              key={chip.key}
              className="inline-flex items-center gap-1.5 rounded-sm border border-primary/40 bg-surface-tint px-2.5 py-1 text-xs font-medium text-primary-hover"
            >
              <span>{chip.label}</span>
              <button
                type="button"
                disabled={disabled}
                aria-label={`Remove ${chip.label}`}
                onClick={() => removeAudience(chip.audience)}
                className="inline-flex h-4 w-4 items-center justify-center rounded-xs text-ink-muted hover:text-status-red-text disabled:opacity-40"
              >
                <X className="h-3 w-3" aria-hidden="true" />
              </button>
            </span>
          ))}
          {hiddenChipCount > 0 ? (
            <button
              type="button"
              onClick={() => setChipsExpanded(true)}
              className="inline-flex items-center rounded-sm border border-border-hairline bg-surface-muted px-2 py-1 text-xs font-medium text-ink-strong tabular-nums hover:bg-rail-hover"
            >
              +{hiddenChipCount}
            </button>
          ) : chipsExpanded && selectedChips.length > MAX_VISIBLE_CHIPS ? (
            <button
              type="button"
              onClick={() => setChipsExpanded(false)}
              className="text-xs font-medium text-ink-muted hover:text-ink-strong"
            >
              Show less
            </button>
          ) : null}
        </div>
      ) : null}

      <div className="rounded-md border border-border-control bg-surface">
        <div className="flex items-center gap-2 border-b border-border-hairline px-3 py-2">
          <Search
            className="h-4 w-4 shrink-0 text-ink-muted"
            aria-hidden="true"
          />
          <input
            type="search"
            value={searchQuery}
            onChange={(event) => onSearchQueryChange(event.target.value)}
            placeholder="Search open cohorts..."
            aria-label="Search open cohorts"
            className="h-7 w-full bg-transparent text-sm text-ink-strong placeholder:text-ink-muted focus:outline-none"
          />
        </div>

        <div className="max-h-72 overflow-y-auto divide-y divide-border-hairline">
          {isLoading && sortedGroups.length === 0 ? (
            <p className="px-3 py-4 text-sm text-ink-muted">
              Loading OPEN cohorts...
            </p>
          ) : sortedGroups.length === 0 ? (
            <p className="px-3 py-4 text-sm text-ink-muted">
              No OPEN academic cohorts match this filter.
            </p>
          ) : (
            sortedGroups.map((group) => {
              const isExpanded = expandedIds.has(group.id);
              const isWhole = wholeSelectedSet.has(group.id);
              const selectedSubs = subBatchSelectedByGroup.get(group.id);
              const someSelected = (selectedSubs?.size ?? 0) > 0;
              const checkState: boolean | "indeterminate" = isWhole
                ? true
                : someSelected
                  ? "indeterminate"
                  : false;
              const wholeConflict = conflicts.wholeByGroup[group.id];
              const subBatches = subBatchesByGroup[group.id] ?? [];
              const loadingSubs = Boolean(loadingSubBatchesByGroup[group.id]);
              const subBatchError = subBatchErrorsByGroup?.[group.id];

              return (
                <div key={group.id} className="bg-surface">
                  <div className="flex items-center gap-2 px-3 py-2.5 hover:bg-canvas/50">
                    <button
                      type="button"
                      onClick={() => toggleExpand(group)}
                      aria-expanded={isExpanded}
                      aria-label={`${isExpanded ? "Collapse" : "Expand"} sub-batches for ${group.label}`}
                      className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-ink-strong pointer-coarse:min-h-11 pointer-coarse:min-w-11"
                    >
                      {isExpanded ? (
                        <ChevronDown className="h-4 w-4" aria-hidden="true" />
                      ) : (
                        <ChevronRight className="h-4 w-4" aria-hidden="true" />
                      )}
                    </button>

                    <div
                      aria-disabled={wholeConflict ? "true" : undefined}
                      className={`flex min-w-0 flex-1 items-center gap-2.5 ${wholeConflict ? "opacity-60" : ""}`}
                    >
                      <Checkbox
                        id={`aud-grp-${group.id}`}
                        checked={checkState}
                        aria-disabled={wholeConflict ? "true" : undefined}
                        onCheckedChange={() => toggleWholeGroup(group)}
                      />
                      <label
                        htmlFor={`aud-grp-${group.id}`}
                        className={`min-w-0 flex-1 select-none ${wholeConflict ? "cursor-not-allowed" : "cursor-pointer"}`}
                      >
                        <span className="block truncate text-sm font-medium text-ink-strong">
                          {group.label}
                        </span>
                        <span className="mono-id block truncate text-xs text-ink-muted tabular-nums">
                          {group.anchor_id} · {group.active_student_count}{" "}
                          active
                        </span>
                      </label>
                    </div>

                    <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                      {group.unassigned_student_count > 0 ? (
                        <span className="inline-flex items-center rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-medium text-status-amber-text tabular-nums">
                          Unassigned ({group.unassigned_student_count})
                        </span>
                      ) : null}
                      {wholeConflict ? (
                        <span className="inline-flex items-center rounded-xs border border-status-red-border bg-status-red-soft px-2 py-0.5 text-xs font-medium text-status-red-text">
                          {wholeConflict}
                        </span>
                      ) : null}
                    </div>
                  </div>

                  {isExpanded ? (
                    <div className="border-t border-border-hairline bg-canvas-well/60 py-1.5 pl-11 pr-3">
                      {loadingSubs ? (
                        <p className="py-1.5 text-xs text-ink-muted">
                          Loading sub-batches...
                        </p>
                      ) : subBatchError ? (
                        <p className="py-1.5 text-xs text-status-red-text">
                          {subBatchError}
                        </p>
                      ) : subBatches.length === 0 ? (
                        <p className="py-1.5 text-xs text-ink-muted">
                          No sub-batches defined — select the cohort above to
                          include all students.
                        </p>
                      ) : (
                        <ul className="space-y-1">
                          {subBatches.map((sb) => {
                            const sbConflict =
                              conflicts.bySubBatch[`${group.id}:${sb.id}`];
                            const sbChecked =
                              isWhole || Boolean(selectedSubs?.has(sb.id));
                            return (
                              <li
                                key={sb.id}
                                aria-disabled={sbConflict ? "true" : undefined}
                                className={`flex items-center justify-between gap-2 rounded-xs px-2 py-1.5 hover:bg-surface/80 ${sbConflict ? "opacity-60" : ""}`}
                              >
                                <div className="flex min-w-0 items-center gap-2.5">
                                  <Checkbox
                                    id={`aud-sb-${sb.id}`}
                                    checked={sbChecked}
                                    aria-disabled={
                                      sbConflict ? "true" : undefined
                                    }
                                    onCheckedChange={() =>
                                      toggleSubBatch(group, sb)
                                    }
                                  />
                                  <label
                                    htmlFor={`aud-sb-${sb.id}`}
                                    className={`min-w-0 select-none text-sm text-ink-strong ${sbConflict ? "cursor-not-allowed" : "cursor-pointer"}`}
                                  >
                                    <span>{sb.name}</span>
                                    <span className="ml-2 text-xs text-ink-muted tabular-nums">
                                      {sb.active_student_count} active
                                    </span>
                                  </label>
                                </div>
                                {sbConflict ? (
                                  <span className="inline-flex shrink-0 items-center rounded-xs border border-status-red-border bg-status-red-soft px-2 py-0.5 text-xs font-medium text-status-red-text">
                                    {sbConflict}
                                  </span>
                                ) : null}
                              </li>
                            );
                          })}
                        </ul>
                      )}
                    </div>
                  ) : null}
                </div>
              );
            })
          )}
        </div>
      </div>
    </div>
  );
}
