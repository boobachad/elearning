import { useMutation, useQuery } from "@tanstack/react-query";
import { CheckSquare, Download, X } from "lucide-react";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { Link, useInRouterContext } from "react-router-dom";
import { toast } from "sonner";
import { useShallow } from "zustand/shallow";
import {
  type AcademicGroup,
  ApiRequestError,
  apiClient,
  toApiRequestError,
} from "@/api/client";
import { useOptionalPersonId } from "@/auth/AuthProvider";
import { LIFECYCLE_BADGE_CLASSES } from "@/components/LifecycleBadge";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { formatBasketGroupLabel } from "@/lib/academicGroups";
import { parseDownloadFilename, triggerBlobDownload } from "@/lib/download";
import { useSelectionBasketStore as useZustandSelectionBasketStore } from "@/stores/useSelectionBasketStore";

/** Stages AcademicGroup records into the shared Zustand selection store. */
export function writeStagedBasketGroups(
  groups: readonly AcademicGroup[],
): void {
  useZustandSelectionBasketStore.getState().syncResolved([...groups]);
}

export interface SelectionBasketStore {
  subscribe: (listener: () => void) => () => void;
  getItems: () => AcademicGroup[];
  isSelected: (groupId: string) => boolean;
  toggleRow: (
    group: AcademicGroup,
    orderedRows: readonly AcademicGroup[],
    shiftKey: boolean,
  ) => void;
  add: (group: AcademicGroup) => void;
  remove: (groupId: string) => void;
  addAll: (groups: readonly AcademicGroup[]) => void;
  clear: () => void;
  syncFresh: (groups: readonly AcademicGroup[]) => void;
  syncResolved: (groups: readonly AcademicGroup[], persist?: boolean) => void;
}

/**
 * Returns a SelectionBasketStore adapter backed by the shared Zustand v5
 * `@/stores/useSelectionBasketStore` store (persisted via Zustand middleware),
 * with live server hydration so staged cohorts always reflect current lifecycle
 * state and active student counts.
 */
export function useSelectionBasketStore(): {
  store: SelectionBasketStore;
  items: AcademicGroup[];
} {
  const personId = useOptionalPersonId();
  const lastAnchorIdRef = useRef<string | null>(null);

  useEffect(() => {
    useZustandSelectionBasketStore.getState().setOwner(personId ?? null);
  }, [personId]);

  const items = useZustandSelectionBasketStore(
    useShallow((state) => Object.values(state.groupsById)),
  );

  const store = useMemo<SelectionBasketStore>(
    () => ({
      subscribe(listener) {
        return useZustandSelectionBasketStore.subscribe(listener);
      },
      getItems() {
        return Object.values(
          useZustandSelectionBasketStore.getState().groupsById,
        );
      },
      isSelected(groupId) {
        return Boolean(
          useZustandSelectionBasketStore.getState().groupsById[groupId],
        );
      },
      toggleRow(group, orderedRows, shiftKey) {
        const zState = useZustandSelectionBasketStore.getState();
        const anchorId = lastAnchorIdRef.current;
        if (shiftKey && anchorId) {
          const anchorIdx = orderedRows.findIndex((r) => r.id === anchorId);
          const targetIdx = orderedRows.findIndex((r) => r.id === group.id);
          if (anchorIdx !== -1 && targetIdx !== -1) {
            const start = Math.min(anchorIdx, targetIdx);
            const end = Math.max(anchorIdx, targetIdx);
            const slice = orderedRows.slice(start, end + 1);
            const targetWasSelected = Boolean(zState.groupsById[group.id]);
            if (targetWasSelected) {
              for (const row of slice) {
                zState.removeGroup(row.id);
              }
            } else {
              zState.addGroups(slice);
            }
            lastAnchorIdRef.current = group.id;
            return;
          }
        }
        zState.toggleGroup(group);
        lastAnchorIdRef.current = group.id;
      },
      add(group) {
        useZustandSelectionBasketStore.getState().addGroups([group]);
        lastAnchorIdRef.current = group.id;
      },
      remove(groupId) {
        useZustandSelectionBasketStore.getState().removeGroup(groupId);
        if (lastAnchorIdRef.current === groupId) {
          lastAnchorIdRef.current = null;
        }
      },
      addAll(groups) {
        if (groups.length === 0) {
          return;
        }
        useZustandSelectionBasketStore.getState().addGroups([...groups]);
      },
      clear() {
        useZustandSelectionBasketStore.getState().clear();
        lastAnchorIdRef.current = null;
      },
      syncFresh(groups) {
        const currentById =
          useZustandSelectionBasketStore.getState().groupsById;
        const currentIds = Object.keys(currentById);
        if (currentIds.length === 0 || groups.length === 0) {
          return;
        }
        const freshById = new Map(groups.map((g) => [g.id, g]));
        const next: AcademicGroup[] = [];
        let changed = false;
        for (const id of currentIds) {
          const current = currentById[id];
          if (!current) {
            continue;
          }
          const fresh = freshById.get(id);
          if (
            fresh &&
            (fresh.lifecycle_state !== current.lifecycle_state ||
              fresh.effective_from !== current.effective_from ||
              fresh.effective_to !== current.effective_to ||
              fresh.closed_at !== current.closed_at ||
              fresh.active_student_count !== current.active_student_count ||
              fresh.label !== current.label)
          ) {
            changed = true;
            next.push(fresh);
          } else {
            next.push(current);
          }
        }
        if (changed) {
          useZustandSelectionBasketStore.getState().syncResolved(next);
        }
      },
      syncResolved(groups) {
        useZustandSelectionBasketStore.getState().syncResolved([...groups]);
        const anchorId = lastAnchorIdRef.current;
        if (
          anchorId &&
          !useZustandSelectionBasketStore.getState().groupsById[anchorId]
        ) {
          lastAnchorIdRef.current = null;
        }
      },
    }),
    [],
  );

  const stagedIds = useMemo(
    () => items.map((g) => g.id).sort((a, b) => a.localeCompare(b)),
    [items],
  );
  const stagedIdsKey = stagedIds.join(",");

  useQuery({
    queryKey: ["academic-groups", "selection-resolve", personId, stagedIdsKey],
    enabled: stagedIds.length > 0,
    staleTime: 30_000,
    queryFn: async ({ signal }): Promise<AcademicGroup[] | null> => {
      try {
        const res = await apiClient.POST("/api/v1/academic-groups/resolve", {
          body: { academic_group_ids: stagedIds },
          signal,
        });
        if (res.error || !res.data) {
          return null;
        }
        const currentById =
          useZustandSelectionBasketStore.getState().groupsById;
        const resolvedById = new Map(res.data.items.map((g) => [g.id, g]));
        const missingSet = new Set(res.data.missing_ids);
        const merged: AcademicGroup[] = [];
        let changed = missingSet.size > 0;

        for (const [id, current] of Object.entries(currentById)) {
          if (missingSet.has(id)) {
            changed = true;
            continue;
          }
          const fresh = resolvedById.get(id);
          if (
            fresh &&
            (fresh.lifecycle_state !== current.lifecycle_state ||
              fresh.effective_from !== current.effective_from ||
              fresh.effective_to !== current.effective_to ||
              fresh.closed_at !== current.closed_at ||
              fresh.active_student_count !== current.active_student_count ||
              fresh.label !== current.label)
          ) {
            changed = true;
            merged.push(fresh);
          } else {
            merged.push(current);
          }
        }
        if (changed) {
          useZustandSelectionBasketStore.getState().syncResolved(merged);
        }
        return res.data.items;
      } catch {
        // Keep current staged items when resolve endpoint is unreachable.
        return null;
      }
    },
  });

  return { store, items };
}

/** Subscribes a single row/cell to O(1) scalar membership without rebuilding table columns. */
export function useIsGroupSelected(
  store: SelectionBasketStore,
  groupId: string,
): boolean {
  const subscribe = store.subscribe;
  const getSnapshot = useCallback(
    () => store.isSelected(groupId),
    [store, groupId],
  );
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

export interface SelectionBasketProps {
  items: AcademicGroup[];
  intakeTierKey?: string | undefined;
  onRemoveItem: (groupId: string) => void;
  onClearBasket: () => void;
}

function SelectedGroupRow({
  group,
  intakeTierKey,
  onRemoveItem,
}: {
  group: AcademicGroup;
  intakeTierKey?: string | undefined;
  onRemoveItem: (groupId: string) => void;
}) {
  const { leafLabel, upperPrefix, intakeValue } = formatBasketGroupLabel(
    group,
    intakeTierKey,
  );
  return (
    <li className="flex items-start justify-between gap-2 rounded-sm border border-border-hairline bg-canvas px-3 py-2">
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-sm font-medium text-ink-strong break-words">
            {leafLabel}
          </span>
          {intakeValue ? (
            <span className="inline-flex shrink-0 items-center rounded-xs border border-border-hairline bg-surface-muted px-1.5 py-0.5 text-xs font-medium text-ink-body">
              {intakeValue}
            </span>
          ) : null}
        </div>
        {upperPrefix ? (
          <p className="text-xs text-ink-muted break-words">{upperPrefix}</p>
        ) : null}
        <div className="flex flex-wrap items-center gap-1.5">
          <span
            className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 text-xs font-medium ${LIFECYCLE_BADGE_CLASSES[group.lifecycle_state]}`}
          >
            {group.lifecycle_state}
          </span>
          {group.lifecycle_state === "CLOSED" &&
          group.active_student_count > 0 ? (
            <span className="inline-flex items-center rounded-xs border border-status-amber-border bg-status-amber-soft px-1.5 py-0.5 text-xs font-medium tabular-nums text-status-amber-text">
              {group.active_student_count} active
            </span>
          ) : null}
          {group.anchor_id ? (
            <span className="font-mono text-xs text-ink-muted">
              {group.anchor_id}
            </span>
          ) : null}
        </div>
      </div>

      <button
        type="button"
        onClick={() => onRemoveItem(group.id)}
        aria-label={`Remove ${group.label} from selection`}
        className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
      >
        <X className="h-3.5 w-3.5" aria-hidden="true" />
      </button>
    </li>
  );
}

const QUICK_BULK_ACTIONS = [
  {
    mode: "map-subjects",
    label: "Map subjects",
    tone: "default" as const,
  },
  {
    mode: "assign-instructors",
    label: "Assign instructors",
    tone: "default" as const,
  },
  {
    mode: "promote-cohorts",
    label: "Promote cohorts",
    tone: "default" as const,
  },
  {
    mode: "conclude-cohorts",
    label: "Conclude cohorts",
    tone: "default" as const,
  },
  {
    mode: "close-terms",
    label: "Close terms",
    tone: "danger" as const,
  },
] as const;

function SelectedGroupsDialogBody({
  items,
  intakeTierKey,
  onRemoveItem,
  onClearBasket,
  onClose,
  onExportRosterCsv,
  exportingCsv,
}: {
  items: AcademicGroup[];
  intakeTierKey?: string | undefined;
  onRemoveItem: (groupId: string) => void;
  onClearBasket: () => void;
  onClose: () => void;
  onExportRosterCsv: () => void;
  exportingCsv: boolean;
}) {
  const inRouter = useInRouterContext();
  const csvTarget = "/imports?operation=SUBJECT_CONTEXT_ASSIGNMENT";
  const [searchQuery, setSearchQuery] = useState("");

  const lifecycleCounts = useMemo(() => {
    let open = 0;
    let notStarted = 0;
    let closed = 0;
    for (const item of items) {
      if (item.lifecycle_state === "OPEN") {
        open += 1;
      } else if (item.lifecycle_state === "NOT_STARTED") {
        notStarted += 1;
      } else {
        closed += 1;
      }
    }
    return { open, notStarted, closed };
  }, [items]);

  const showSearch = items.length > 8;
  const showPrefixGroups = items.length > 8;

  const filteredItems = useMemo(() => {
    if (!showSearch) {
      return items;
    }
    const q = searchQuery.trim().toLowerCase();
    if (!q) {
      return items;
    }
    return items.filter(
      (group) =>
        group.label.toLowerCase().includes(q) ||
        group.anchor_id.toLowerCase().includes(q) ||
        Object.values(group.tiers ?? {}).some(
          (v) => typeof v === "string" && v.toLowerCase().includes(q),
        ),
    );
  }, [items, searchQuery, showSearch]);

  const groupedByPrefix = useMemo(() => {
    if (!showPrefixGroups) {
      return null;
    }
    const groups = new Map<string, AcademicGroup[]>();
    for (const item of filteredItems) {
      const { upperPrefix } = formatBasketGroupLabel(item, intakeTierKey);
      const key = upperPrefix || "Other";
      const existing = groups.get(key);
      if (existing) {
        existing.push(item);
      } else {
        groups.set(key, [item]);
      }
    }
    return [...groups.entries()];
  }, [filteredItems, intakeTierKey, showPrefixGroups]);

  return (
    <div className="flex max-h-[82dvh] flex-col gap-3.5">
      <div className="flex items-center justify-between gap-2 border-b border-border-hairline pb-3">
        <div className="flex items-center gap-2">
          <CheckSquare className="h-4 w-4 text-primary" aria-hidden="true" />
          <h2 className="text-base font-semibold text-ink-strong">
            Selected groups
          </h2>
          <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium tabular-nums text-ink-strong">
            {items.length}
          </span>
        </div>

        <div className="flex items-center gap-1.5">
          {items.length > 0 ? (
            <button
              type="button"
              onClick={() => {
                onClearBasket();
                onClose();
              }}
              className="inline-flex h-8 items-center rounded-sm px-2.5 text-xs font-medium text-ink-muted hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Clear all
            </button>
          ) : null}
          <button
            type="button"
            onClick={onClose}
            aria-label="Close selected groups"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
      </div>

      {items.length > 0 ? (
        <section
          aria-label="Lifecycle summary"
          className="flex flex-wrap items-center gap-1.5 text-xs tabular-nums"
        >
          {lifecycleCounts.open > 0 ? (
            <span
              className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 font-medium ${LIFECYCLE_BADGE_CLASSES.OPEN}`}
            >
              {lifecycleCounts.open} open
            </span>
          ) : null}
          {lifecycleCounts.notStarted > 0 ? (
            <span
              className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 font-medium ${LIFECYCLE_BADGE_CLASSES.NOT_STARTED}`}
            >
              {lifecycleCounts.notStarted} upcoming
            </span>
          ) : null}
          {lifecycleCounts.closed > 0 ? (
            <span
              className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 font-medium ${LIFECYCLE_BADGE_CLASSES.CLOSED}`}
            >
              {lifecycleCounts.closed} closed
            </span>
          ) : null}
        </section>
      ) : null}

      {showSearch ? (
        <input
          type="search"
          aria-label="Filter selected groups"
          value={searchQuery}
          onChange={(event) => setSearchQuery(event.target.value)}
          placeholder="Filter selected groups..."
          className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        />
      ) : null}

      {filteredItems.length === 0 ? (
        <p className="text-sm text-ink-muted">
          No selected groups match your filter.
        </p>
      ) : groupedByPrefix ? (
        <div className="scrollbar-stable min-h-0 flex-1 space-y-3 overflow-y-auto pr-1">
          {groupedByPrefix.map(([prefix, groupItems]) => (
            <div key={prefix} className="space-y-1.5">
              <div className="flex items-center justify-between gap-2 px-0.5">
                <span className="text-xs font-semibold text-ink-muted">
                  {prefix}
                </span>
                <span className="text-xs font-medium tabular-nums text-ink-muted">
                  {groupItems.length}
                </span>
              </div>
              <ul className="space-y-1.5">
                {groupItems.map((group) => (
                  <SelectedGroupRow
                    key={group.id}
                    group={group}
                    intakeTierKey={intakeTierKey}
                    onRemoveItem={onRemoveItem}
                  />
                ))}
              </ul>
            </div>
          ))}
        </div>
      ) : (
        <ul className="scrollbar-stable min-h-0 flex-1 space-y-1.5 overflow-y-auto pr-1">
          {filteredItems.map((group) => (
            <SelectedGroupRow
              key={group.id}
              group={group}
              intakeTierKey={intakeTierKey}
              onRemoveItem={onRemoveItem}
            />
          ))}
        </ul>
      )}

      <div className="space-y-2.5 border-t border-border-hairline pt-3">
        <p className="eyebrow-label">Bulk actions</p>
        <div className="grid grid-cols-2 gap-2">
          {QUICK_BULK_ACTIONS.map((action) => {
            const target = `/groups/bulk-actions?mode=${action.mode}`;
            const cls =
              action.tone === "danger"
                ? "inline-flex h-9 items-center justify-center rounded-sm border border-status-red-border bg-surface px-3 text-xs font-medium text-status-red-text hover:bg-status-red-soft focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                : "inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary";
            return inRouter ? (
              <Link
                key={action.mode}
                to={target}
                onClick={onClose}
                className={cls}
              >
                {action.label}
              </Link>
            ) : (
              <a
                key={action.mode}
                href={target}
                onClick={onClose}
                className={cls}
              >
                {action.label}
              </a>
            );
          })}
          {inRouter ? (
            <Link
              to={csvTarget}
              onClick={onClose}
              className="inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Subject CSV import
            </Link>
          ) : (
            <a
              href={csvTarget}
              onClick={onClose}
              className="inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Subject CSV import
            </a>
          )}
        </div>

        <button
          type="button"
          disabled={items.length === 0 || exportingCsv}
          onClick={onExportRosterCsv}
          className="inline-flex h-9 w-full items-center justify-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        >
          <Download className="h-3.5 w-3.5" aria-hidden="true" />
          <span>
            {exportingCsv ? "Exporting CSV..." : "Export combined roster CSV"}
          </span>
        </button>
      </div>
    </div>
  );
}

/**
 * Floating multi-select action bar backed by Zustand.
 * Hidden when empty; renders a compact dock with selection count, Review dialog,
 * direct `/groups/bulk-actions` CTA, and Clear.
 */
export function SelectionBasket({
  items,
  intakeTierKey,
  onRemoveItem,
  onClearBasket,
}: SelectionBasketProps) {
  const inRouter = useInRouterContext();
  const [reviewOpen, setReviewOpen] = useState(false);

  const exportRosterMutation = useMutation({
    mutationFn: async (academicGroupIds: string[]) => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/roster-export.csv",
        {
          body: { academic_group_ids: academicGroupIds },
          parseAs: "blob",
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to export combined roster CSV.",
        );
      }
      const blob =
        res.data instanceof Blob
          ? res.data
          : new Blob([String(res.data)], { type: "text/csv;charset=utf-8" });
      const filename = parseDownloadFilename(
        res.response.headers.get("Content-Disposition"),
        "combined_roster.csv",
      );
      return { blob, filename };
    },
    onSuccess: ({ blob, filename }) => {
      triggerBlobDownload(filename, blob);
      toast.success("Combined roster CSV downloaded.");
    },
    onError: (err) => {
      toast.error(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to export combined roster CSV.",
      );
    },
  });

  const handleExportCombinedRosterCsv = () => {
    if (items.length === 0 || exportRosterMutation.isPending) {
      return;
    }
    exportRosterMutation.mutate(items.map((g) => g.id));
  };

  if (items.length === 0) {
    return null;
  }

  return (
    <>
      <aside
        aria-label="Selected groups"
        className="fixed inset-x-3 bottom-16 z-20 flex flex-wrap items-center justify-between gap-3 rounded-md border border-border-control bg-surface px-3.5 py-2 pb-safe shadow-popover md:inset-x-auto md:bottom-5 md:left-1/2 md:-translate-x-1/2 md:px-4"
      >
        <div className="flex items-center gap-2">
          <CheckSquare
            className="h-4 w-4 shrink-0 text-primary"
            aria-hidden="true"
          />
          <span className="text-sm font-medium tabular-nums text-ink-strong">
            {items.length} selected
          </span>
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => setReviewOpen(true)}
            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            Review
          </button>

          {inRouter ? (
            <Link
              to="/groups/bulk-actions"
              className="inline-flex h-8 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Bulk actions
            </Link>
          ) : (
            <a
              href="/groups/bulk-actions"
              className="inline-flex h-8 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Bulk actions
            </a>
          )}

          <button
            type="button"
            onClick={onClearBasket}
            aria-label="Clear selection"
            className="inline-flex h-8 items-center rounded-sm px-2.5 text-xs font-medium text-ink-muted hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            Clear
          </button>
        </div>
      </aside>

      <Dialog
        open={reviewOpen && items.length > 0}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            setReviewOpen(false);
          }
        }}
      >
        <DialogContent
          showCloseButton={false}
          aria-label="Selected groups"
          className="w-full sm:max-w-md rounded-md border border-border-hairline bg-surface p-5 text-ink-body shadow-popover"
        >
          <DialogTitle className="sr-only">Selected groups</DialogTitle>
          <DialogDescription className="sr-only">
            Review or clear selected academic groups
          </DialogDescription>
          <SelectedGroupsDialogBody
            items={items}
            intakeTierKey={intakeTierKey}
            onRemoveItem={onRemoveItem}
            onClearBasket={onClearBasket}
            onClose={() => setReviewOpen(false)}
            onExportRosterCsv={handleExportCombinedRosterCsv}
            exportingCsv={exportRosterMutation.isPending}
          />
        </DialogContent>
      </Dialog>
    </>
  );
}
