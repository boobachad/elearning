import { ShoppingBasket, X } from "lucide-react";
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
import {
  type AcademicGroup,
  ApiRequestError,
  apiClient,
  type GroupLifecycleState,
  toApiRequestError,
} from "../api/client";
import {
  type BulkActionMode,
  type BulkCompletionDetails,
  SummaryGateModal,
} from "./SummaryGateModal";

function triggerCsvDownload(filename: string, blob: Blob): void {
  if (typeof URL.createObjectURL !== "function") {
    return;
  }
  const objectUrl = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = objectUrl;
  link.download = filename;
  link.style.display = "none";
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  if (typeof URL.revokeObjectURL === "function") {
    URL.revokeObjectURL(objectUrl);
  }
}

function parseDownloadFilename(
  headerValue: string | null,
  fallback: string,
): string {
  if (!headerValue) {
    return fallback;
  }
  const match = /filename="?([^";]+)"?/i.exec(headerValue);
  return match?.[1] ? match[1] : fallback;
}

export const SELECTION_BASKET_STORAGE_KEY = "newelearn_selection_basket";
const BASKET_SYNC_EVENT = "newelearn:basket-sync";

function toMinimalStubGroup(id: string): AcademicGroup {
  return {
    id,
    anchor_id: "",
    slug: id,
    label: id,
    canonical_key: id,
    tiers: {},
    effective_from: "",
    effective_to: null,
    closed_at: null,
    active_student_count: 0,
    lifecycle_state: "OPEN",
    created_at: "",
    updated_at: "",
  };
}

function isLegacyGroupObject(item: unknown): item is AcademicGroup {
  return (
    typeof item === "object" &&
    item !== null &&
    typeof (item as AcademicGroup).id === "string" &&
    typeof (item as AcademicGroup).label === "string"
  );
}

/** Reads staged AcademicGroup IDs from sessionStorage, migrating legacy full-object entries to IDs. */
export function readStagedBasketIds(): string[] {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return [];
  }
  try {
    const raw = window.sessionStorage.getItem(SELECTION_BASKET_STORAGE_KEY);
    if (!raw) {
      return [];
    }
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) {
      return [];
    }
    const seen = new Set<string>();
    const ids: string[] = [];
    let hadLegacyObjects = false;
    for (const item of parsed) {
      if (typeof item === "string" && item.length > 0) {
        if (!seen.has(item)) {
          seen.add(item);
          ids.push(item);
        }
      } else if (isLegacyGroupObject(item)) {
        hadLegacyObjects = true;
        if (!seen.has(item.id)) {
          seen.add(item.id);
          ids.push(item.id);
        }
      }
    }
    if (hadLegacyObjects) {
      writeStagedBasketIds(ids);
    }
    return ids;
  } catch {
    return [];
  }
}

/** Persists staged Selection Basket IDs only into sessionStorage. */
export function writeStagedBasketIds(ids: readonly string[]): void {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return;
  }
  try {
    if (ids.length === 0) {
      window.sessionStorage.removeItem(SELECTION_BASKET_STORAGE_KEY);
      return;
    }
    window.sessionStorage.setItem(
      SELECTION_BASKET_STORAGE_KEY,
      JSON.stringify(ids),
    );
  } catch {
    // Ignore storage quota errors in restricted browser contexts.
  }
}

/** Reads persisted Selection Basket AcademicGroups from sessionStorage (migrating legacy entries). */
export function readStagedBasketGroups(): AcademicGroup[] {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return [];
  }
  try {
    const raw = window.sessionStorage.getItem(SELECTION_BASKET_STORAGE_KEY);
    if (!raw) {
      return [];
    }
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) {
      return [];
    }
    const seen = new Set<string>();
    const groups: AcademicGroup[] = [];
    let hadLegacyObjects = false;
    for (const item of parsed) {
      if (typeof item === "string" && item.length > 0) {
        if (!seen.has(item)) {
          seen.add(item);
          groups.push(toMinimalStubGroup(item));
        }
      } else if (isLegacyGroupObject(item)) {
        hadLegacyObjects = true;
        if (!seen.has(item.id)) {
          seen.add(item.id);
          groups.push(item);
        }
      }
    }
    if (hadLegacyObjects) {
      writeStagedBasketIds(groups.map((g) => g.id));
    }
    return groups;
  } catch {
    return [];
  }
}

/** Persists staged Selection Basket AcademicGroup IDs into sessionStorage. */
export function writeStagedBasketGroups(
  groups: readonly AcademicGroup[],
): void {
  writeStagedBasketIds(groups.map((g) => g.id));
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
  applyBulkClose: (
    closedIds: readonly string[],
    effectiveTo: string,
    deriveLifecycle: (
      effectiveFrom: string,
      effectiveTo: string | null | undefined,
    ) => GroupLifecycleState,
  ) => void;
}

/** O(1) Set<string> selector store with Shift+Click contiguous range selection and sessionStorage persistence. */
export function createSelectionBasketStore(
  initialGroups: readonly AcademicGroup[] = [],
): SelectionBasketStore {
  const itemsMap = new Map<string, AcademicGroup>();
  const selectedIds = new Set<string>();
  for (const grp of initialGroups) {
    itemsMap.set(grp.id, grp);
    selectedIds.add(grp.id);
  }
  let cachedItems: AcademicGroup[] = [...itemsMap.values()];
  let lastAnchorId: string | null = null;
  const listeners = new Set<() => void>();

  const commit = (persist = true) => {
    cachedItems = [...itemsMap.values()];
    if (persist) {
      writeStagedBasketGroups(cachedItems);
    }
    for (const listener of listeners) {
      listener();
    }
  };

  return {
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    getItems() {
      return cachedItems;
    },
    isSelected(groupId) {
      return selectedIds.has(groupId);
    },
    toggleRow(group, orderedRows, shiftKey) {
      if (shiftKey && lastAnchorId) {
        const anchorIdx = orderedRows.findIndex((r) => r.id === lastAnchorId);
        const targetIdx = orderedRows.findIndex((r) => r.id === group.id);
        if (anchorIdx !== -1 && targetIdx !== -1) {
          const start = Math.min(anchorIdx, targetIdx);
          const end = Math.max(anchorIdx, targetIdx);
          for (const row of orderedRows.slice(start, end + 1)) {
            itemsMap.set(row.id, row);
            selectedIds.add(row.id);
          }
          lastAnchorId = group.id;
          commit();
          return;
        }
      }

      if (selectedIds.has(group.id)) {
        itemsMap.delete(group.id);
        selectedIds.delete(group.id);
      } else {
        itemsMap.set(group.id, group);
        selectedIds.add(group.id);
      }
      lastAnchorId = group.id;
      commit();
    },
    add(group) {
      itemsMap.set(group.id, group);
      selectedIds.add(group.id);
      lastAnchorId = group.id;
      commit();
    },
    remove(groupId) {
      if (!selectedIds.has(groupId)) {
        return;
      }
      itemsMap.delete(groupId);
      selectedIds.delete(groupId);
      if (lastAnchorId === groupId) {
        lastAnchorId = null;
      }
      commit();
    },
    addAll(groups) {
      if (groups.length === 0) {
        return;
      }
      for (const group of groups) {
        itemsMap.set(group.id, group);
        selectedIds.add(group.id);
      }
      commit();
    },
    clear() {
      if (itemsMap.size === 0) {
        return;
      }
      itemsMap.clear();
      selectedIds.clear();
      lastAnchorId = null;
      commit();
    },
    syncFresh(groups) {
      if (itemsMap.size === 0 || groups.length === 0) {
        return;
      }
      const freshById = new Map(groups.map((g) => [g.id, g]));
      let changed = false;
      for (const [id, current] of itemsMap) {
        const fresh = freshById.get(id);
        if (
          fresh &&
          (fresh.lifecycle_state !== current.lifecycle_state ||
            fresh.effective_to !== current.effective_to ||
            fresh.label !== current.label)
        ) {
          changed = true;
          itemsMap.set(id, fresh);
        }
      }
      if (changed) {
        commit();
      }
    },
    syncResolved(groups, persist = true) {
      itemsMap.clear();
      selectedIds.clear();
      for (const group of groups) {
        itemsMap.set(group.id, group);
        selectedIds.add(group.id);
      }
      if (lastAnchorId && !selectedIds.has(lastAnchorId)) {
        lastAnchorId = null;
      }
      commit(persist);
    },
    applyBulkClose(closedIds, effectiveTo, deriveLifecycle) {
      if (closedIds.length === 0) {
        return;
      }
      const closedSet = new Set(closedIds);
      let changed = false;
      for (const [id, group] of itemsMap) {
        if (closedSet.has(id)) {
          changed = true;
          itemsMap.set(id, {
            ...group,
            effective_to: effectiveTo,
            lifecycle_state: deriveLifecycle(group.effective_from, effectiveTo),
          });
        }
      }
      if (changed) {
        commit();
      }
    },
  };
}

/** Instantiates a persistent SelectionBasketStore backed by ID-only sessionStorage and /resolve hydration. */
export function useSelectionBasketStore(): {
  store: SelectionBasketStore;
  items: AcademicGroup[];
} {
  const storeRef = useRef<SelectionBasketStore | null>(null);
  if (!storeRef.current) {
    storeRef.current = createSelectionBasketStore(readStagedBasketGroups());
  }
  const store = storeRef.current;
  const items = useSyncExternalStore(
    store.subscribe,
    store.getItems,
    store.getItems,
  );

  useEffect(() => {
    if (typeof window === "undefined") {
      return;
    }
    const handleSync = (event: Event) => {
      const customEvent = event as CustomEvent<AcademicGroup[]>;
      if (Array.isArray(customEvent.detail)) {
        store.syncResolved(customEvent.detail, false);
      }
    };
    window.addEventListener(BASKET_SYNC_EVENT, handleSync);
    return () => {
      window.removeEventListener(BASKET_SYNC_EVENT, handleSync);
    };
  }, [store]);

  useEffect(() => {
    const ids = readStagedBasketIds();
    if (ids.length === 0) {
      return;
    }
    let cancelled = false;
    void apiClient
      .POST("/api/v1/academic-groups/resolve", {
        body: { academic_group_ids: ids },
      })
      .then((res) => {
        if (cancelled || res.error || !res.data) {
          return;
        }
        store.syncResolved(res.data.items);
      })
      .catch(() => {
        // Keep current staged items when resolve endpoint is unreachable.
      });
    return () => {
      cancelled = true;
    };
  }, [store]);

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
  intakeTierKey?: string;
  onRemoveItem: (groupId: string) => void;
  onClearBasket: () => void;
  onBulkComplete: (details?: BulkCompletionDetails) => Promise<void>;
  onStageTargetGroups?: (groups: AcademicGroup[]) => void;
}

const LIFECYCLE_BADGE_CLASSES: Record<GroupLifecycleState, string> = {
  OPEN: "border-status-green-border bg-status-green-soft text-status-green-text",
  NOT_STARTED:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  CLOSED:
    "border-status-slate-border bg-status-slate-soft text-status-slate-text",
};

interface FormattedBasketLabel {
  leafLabel: string;
  upperPrefix: string;
  intakeValue: string | null;
}

function formatBasketGroupLabel(
  group: AcademicGroup,
  intakeTierKey?: string,
): FormattedBasketLabel {
  const segments = group.label
    .split(" / ")
    .map((s) => s.trim())
    .filter(Boolean);
  let leafLabel = group.label;
  let upperPrefix = "";
  if (segments.length >= 3) {
    leafLabel = segments.slice(-2).join(" / ");
    upperPrefix = segments.slice(0, -2).join(" / ");
  } else if (segments.length === 2) {
    leafLabel = segments[1];
    upperPrefix = segments[0];
  }

  const tiers = group.tiers ?? {};
  const rawIntake = intakeTierKey
    ? tiers[intakeTierKey]
    : (tiers.intake ??
      tiers.batch ??
      tiers.intake_year ??
      tiers.admission_year ??
      null);
  const intakeValue =
    typeof rawIntake === "string" && rawIntake.trim().length > 0
      ? rawIntake.trim()
      : null;

  return { leafLabel, upperPrefix, intakeValue };
}

function BasketItemRow({
  group,
  intakeTierKey,
  onRemoveItem,
}: {
  group: AcademicGroup;
  intakeTierKey?: string;
  onRemoveItem: (groupId: string) => void;
}) {
  const { leafLabel, upperPrefix, intakeValue } = formatBasketGroupLabel(
    group,
    intakeTierKey,
  );
  return (
    <li className="flex items-start justify-between gap-2 rounded-sm border border-border-hairline bg-canvas p-2.5">
      <div className="min-w-0 space-y-1">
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
        <div className="flex items-center gap-2">
          <span
            className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 text-xs font-medium ${LIFECYCLE_BADGE_CLASSES[group.lifecycle_state]}`}
          >
            {group.lifecycle_state}
          </span>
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
        aria-label={`Remove ${group.label} from basket`}
        className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
      >
        <X className="h-3.5 w-3.5" aria-hidden="true" />
      </button>
    </li>
  );
}

function BasketContents({
  items,
  intakeTierKey,
  onRemoveItem,
  onClearBasket,
  onOpenAction,
  onExportRosterCsv,
  exportingCsv,
  onNavigateCsv,
}: {
  items: AcademicGroup[];
  intakeTierKey?: string;
  onRemoveItem: (groupId: string) => void;
  onClearBasket: () => void;
  onOpenAction: (mode: BulkActionMode) => void;
  onExportRosterCsv: () => void;
  exportingCsv: boolean;
  onNavigateCsv?: () => void;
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

  const showSearch = items.length > 10;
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
    <div className="flex h-full flex-col gap-3">
      <div className="flex items-center justify-between gap-2 border-b border-border-hairline pb-3">
        <div className="flex items-center gap-2">
          <ShoppingBasket className="h-4 w-4 text-primary" aria-hidden="true" />
          <h2 className="text-base font-semibold text-ink-strong">
            Selection basket
          </h2>
          <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium tabular-nums text-ink-strong">
            {items.length}
          </span>
        </div>

        {items.length > 0 ? (
          <button
            type="button"
            onClick={onClearBasket}
            className="text-xs font-medium text-primary hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            Clear basket
          </button>
        ) : null}
      </div>

      {items.length > 0 ? (
        <section
          aria-label="Lifecycle summary"
          className="flex flex-wrap items-center gap-1.5 text-xs tabular-nums"
        >
          <span
            className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 font-medium ${LIFECYCLE_BADGE_CLASSES.OPEN}`}
          >
            {lifecycleCounts.open} OPEN
          </span>
          <span
            className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 font-medium ${LIFECYCLE_BADGE_CLASSES.NOT_STARTED}`}
          >
            {lifecycleCounts.notStarted} NOT_STARTED
          </span>
          <span
            className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 font-medium ${LIFECYCLE_BADGE_CLASSES.CLOSED}`}
          >
            {lifecycleCounts.closed} CLOSED
          </span>
        </section>
      ) : null}

      {showSearch ? (
        <input
          type="search"
          aria-label="Filter staged cohorts"
          value={searchQuery}
          onChange={(event) => setSearchQuery(event.target.value)}
          placeholder="Filter staged cohorts..."
          className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        />
      ) : null}

      {items.length === 0 ? (
        <p className="text-sm text-ink-muted">
          Stage cohorts from filtered results to close terms, map subjects, or
          assign guest instructors across queries.
        </p>
      ) : filteredItems.length === 0 ? (
        <p className="text-sm text-ink-muted">
          No staged cohorts match your filter.
        </p>
      ) : groupedByPrefix ? (
        <div className="max-h-80 space-y-3 overflow-y-auto pr-1">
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
              <ul className="space-y-2">
                {groupItems.map((group) => (
                  <BasketItemRow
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
        <ul className="max-h-80 space-y-2 overflow-y-auto pr-1">
          {filteredItems.map((group) => (
            <BasketItemRow
              key={group.id}
              group={group}
              intakeTierKey={intakeTierKey}
              onRemoveItem={onRemoveItem}
            />
          ))}
        </ul>
      )}

      <div className="mt-auto space-y-3 border-t border-border-hairline pt-3">
        <div className="space-y-2">
          <p className="text-xs font-semibold uppercase tracking-[0.06em] text-ink-muted">
            Curriculum & Staffing
          </p>
          <button
            type="button"
            disabled={items.length === 0}
            onClick={() => onOpenAction("map-subjects")}
            className="inline-flex h-9 w-full items-center justify-center rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
          >
            Map subjects
          </button>
          {items.length === 0 ? (
            <button
              type="button"
              disabled
              className="inline-flex h-9 w-full items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong opacity-50"
            >
              Subject CSV assignment
            </button>
          ) : inRouter ? (
            <Link
              to={csvTarget}
              onClick={onNavigateCsv}
              className="inline-flex h-9 w-full items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Subject CSV assignment
            </Link>
          ) : (
            <a
              href={csvTarget}
              onClick={onNavigateCsv}
              className="inline-flex h-9 w-full items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Subject CSV assignment
            </a>
          )}
          <button
            type="button"
            disabled={items.length === 0}
            onClick={() => onOpenAction("assign-instructors")}
            className="inline-flex h-9 w-full items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
          >
            Assign guest instructors
          </button>
        </div>

        <div className="space-y-2 border-t border-border-hairline pt-2.5">
          <p className="text-xs font-semibold uppercase tracking-[0.06em] text-ink-muted">
            Term Lifecycle
          </p>
          <button
            type="button"
            disabled={items.length === 0}
            onClick={() => onOpenAction("promote-cohorts")}
            className="inline-flex h-9 w-full items-center justify-center rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
          >
            Promote cohorts
          </button>
          <button
            type="button"
            disabled={items.length === 0}
            onClick={() => onOpenAction("conclude-cohorts")}
            className="inline-flex h-9 w-full items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
          >
            Conclude cohorts
          </button>
          <button
            type="button"
            disabled={items.length === 0}
            onClick={() => onOpenAction("close-terms")}
            className="inline-flex h-9 w-full items-center justify-center rounded-sm border border-status-red-border bg-surface px-3 text-sm font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
          >
            Close terms
          </button>
          <button
            type="button"
            disabled={items.length === 0 || exportingCsv}
            onClick={onExportRosterCsv}
            className="inline-flex h-9 w-full items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
          >
            {exportingCsv ? "Exporting CSV..." : "Export combined roster CSV"}
          </button>
        </div>
      </div>
    </div>
  );
}

/** Persistent multi-query selection basket (340px desktop rail + collapsible mobile summary sheet). */
export function SelectionBasket({
  items,
  intakeTierKey,
  onRemoveItem,
  onClearBasket,
  onBulkComplete,
  onStageTargetGroups,
}: SelectionBasketProps) {
  const [activeGate, setActiveGate] = useState<BulkActionMode | null>(null);
  const [resolvedGateItems, setResolvedGateItems] = useState<
    AcademicGroup[] | null
  >(null);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [exportingCsv, setExportingCsv] = useState(false);
  const itemsRef = useRef(items);
  itemsRef.current = items;

  const mobileSheetRef = useCallback((dialog: HTMLDialogElement | null) => {
    if (!dialog) {
      return;
    }
    if (!dialog.open) {
      if (typeof dialog.showModal === "function") {
        dialog.showModal();
      } else {
        dialog.setAttribute("open", "");
      }
    }
    return () => {
      if (dialog.open) {
        if (typeof dialog.close === "function") {
          dialog.close();
        } else {
          dialog.removeAttribute("open");
        }
      }
    };
  }, []);

  const openAction = (mode: BulkActionMode) => {
    setMobileOpen(false);
    setResolvedGateItems(null);
    setActiveGate(mode);
  };

  const handleExportCombinedRosterCsv = async () => {
    if (items.length === 0) {
      return;
    }
    setExportingCsv(true);
    try {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/roster-export.csv",
        {
          body: { academic_group_ids: items.map((g) => g.id) },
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
      triggerCsvDownload(filename, blob);
      toast.success("Combined roster CSV downloaded.");
    } catch (err) {
      toast.error(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to export combined roster CSV.",
      );
    } finally {
      setExportingCsv(false);
    }
  };

  useEffect(() => {
    const currentItems = itemsRef.current;
    if (!activeGate || currentItems.length === 0) {
      return;
    }
    let cancelled = false;
    const ids = currentItems.map((g) => g.id);
    void apiClient
      .POST("/api/v1/academic-groups/resolve", {
        body: { academic_group_ids: ids },
      })
      .then((res) => {
        if (cancelled || res.error || !res.data) {
          return;
        }
        for (const missingId of res.data.missing_ids) {
          onRemoveItem(missingId);
        }
        setResolvedGateItems(res.data.items);
      })
      .catch(() => {
        // Fall back to current items prop if resolve endpoint is unreachable.
      });
    return () => {
      cancelled = true;
    };
  }, [activeGate, onRemoveItem]);

  return (
    <>
      <aside
        aria-label="Selection basket"
        className="hidden lg:flex lg:w-[340px] lg:shrink-0 lg:flex-col rounded-md border border-border-hairline bg-surface p-4 self-start sticky top-20"
      >
        <BasketContents
          items={items}
          intakeTierKey={intakeTierKey}
          onRemoveItem={onRemoveItem}
          onClearBasket={onClearBasket}
          onOpenAction={openAction}
          onExportRosterCsv={() => {
            void handleExportCombinedRosterCsv();
          }}
          exportingCsv={exportingCsv}
        />
      </aside>

      <div className="fixed inset-x-0 bottom-14 z-20 flex items-center justify-between gap-3 border-t border-border-hairline bg-surface px-4 py-2.5 shadow-popover md:bottom-0 md:py-3 lg:hidden">
        <div className="flex items-center gap-2">
          <ShoppingBasket className="h-4 w-4 text-primary" aria-hidden="true" />
          <span className="text-sm font-medium tabular-nums text-ink-strong">
            {items.length} {items.length === 1 ? "group" : "groups"} staged
          </span>
        </div>
        <button
          type="button"
          onClick={() => setMobileOpen(true)}
          className="inline-flex h-9 items-center rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
        >
          Open basket
        </button>
      </div>

      {mobileOpen ? (
        <dialog
          ref={mobileSheetRef}
          aria-label="Mobile selection basket"
          onCancel={(event) => {
            event.preventDefault();
            setMobileOpen(false);
          }}
          className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-5 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain lg:hidden"
        >
          <div className="space-y-4">
            <div className="flex justify-end">
              <button
                type="button"
                onClick={() => setMobileOpen(false)}
                aria-label="Close mobile basket"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </button>
            </div>
            <BasketContents
              items={items}
              intakeTierKey={intakeTierKey}
              onRemoveItem={onRemoveItem}
              onClearBasket={onClearBasket}
              onOpenAction={openAction}
              onExportRosterCsv={() => {
                void handleExportCombinedRosterCsv();
              }}
              exportingCsv={exportingCsv}
              onNavigateCsv={() => setMobileOpen(false)}
            />
          </div>
        </dialog>
      ) : null}

      {activeGate ? (
        <SummaryGateModal
          mode={activeGate}
          items={resolvedGateItems ?? items}
          onClose={() => {
            setActiveGate(null);
            setResolvedGateItems(null);
          }}
          onSuccess={onBulkComplete}
          onStageTargetGroups={(targetGroups) => {
            if (onStageTargetGroups) {
              onStageTargetGroups(targetGroups);
            } else {
              writeStagedBasketGroups(targetGroups);
              if (typeof window !== "undefined") {
                window.dispatchEvent(
                  new CustomEvent<AcademicGroup[]>(BASKET_SYNC_EVENT, {
                    detail: targetGroups,
                  }),
                );
              }
            }
          }}
        />
      ) : null}
    </>
  );
}
