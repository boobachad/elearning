import { ShoppingBasket, X } from "lucide-react";
import { useCallback, useState } from "react";
import { Link, useInRouterContext } from "react-router-dom";
import type { AcademicGroup, GroupLifecycleState } from "../api/client";
import {
  type BulkActionMode,
  type BulkCompletionDetails,
  SummaryGateModal,
} from "./SummaryGateModal";

export const SELECTION_BASKET_STORAGE_KEY = "newelearn_selection_basket";

/** Reads persisted Selection Basket AcademicGroups from sessionStorage. */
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
    return parsed.filter(
      (item): item is AcademicGroup =>
        typeof item === "object" &&
        item !== null &&
        typeof (item as AcademicGroup).id === "string" &&
        typeof (item as AcademicGroup).label === "string",
    );
  } catch {
    return [];
  }
}

/** Persists staged Selection Basket AcademicGroups into sessionStorage. */
export function writeStagedBasketGroups(groups: AcademicGroup[]): void {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return;
  }
  try {
    if (groups.length === 0) {
      window.sessionStorage.removeItem(SELECTION_BASKET_STORAGE_KEY);
      return;
    }
    window.sessionStorage.setItem(
      SELECTION_BASKET_STORAGE_KEY,
      JSON.stringify(groups),
    );
  } catch {
    // Ignore storage quota errors in restricted browser contexts.
  }
}

export interface SelectionBasketProps {
  items: AcademicGroup[];
  onRemoveItem: (groupId: string) => void;
  onClearBasket: () => void;
  onBulkComplete: (details?: BulkCompletionDetails) => Promise<void>;
}

const LIFECYCLE_BADGE_CLASSES: Record<GroupLifecycleState, string> = {
  OPEN: "border-status-green-border bg-status-green-soft text-status-green-text",
  NOT_STARTED:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  CLOSED:
    "border-status-slate-border bg-status-slate-soft text-status-slate-text",
};

function BasketContents({
  items,
  onRemoveItem,
  onClearBasket,
  onOpenAction,
  onNavigateCsv,
}: {
  items: AcademicGroup[];
  onRemoveItem: (groupId: string) => void;
  onClearBasket: () => void;
  onOpenAction: (mode: BulkActionMode) => void;
  onNavigateCsv?: () => void;
}) {
  const inRouter = useInRouterContext();
  const csvTarget = "/imports?operation=SUBJECT_CONTEXT_ASSIGNMENT";
  return (
    <div className="flex h-full flex-col gap-4">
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

      {items.length === 0 ? (
        <p className="text-sm text-ink-muted">
          Stage cohorts from filtered results to close terms, map subjects, or
          assign guest instructors across queries.
        </p>
      ) : (
        <ul className="max-h-80 space-y-2 overflow-y-auto pr-1">
          {items.map((group) => (
            <li
              key={group.id}
              className="flex items-start justify-between gap-2 rounded-sm border border-border-hairline bg-canvas p-2.5"
            >
              <div className="min-w-0 space-y-1">
                <p className="truncate text-sm font-medium text-ink-strong">
                  {group.label}
                </p>
                <div className="flex items-center gap-2">
                  <span
                    className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 text-xs font-medium ${LIFECYCLE_BADGE_CLASSES[group.lifecycle_state]}`}
                  >
                    {group.lifecycle_state}
                  </span>
                  <span className="font-mono text-xs text-ink-muted">
                    {group.anchor_id}
                  </span>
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
          ))}
        </ul>
      )}

      <div className="mt-auto space-y-2 border-t border-border-hairline pt-3">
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
        <button
          type="button"
          disabled={items.length === 0}
          onClick={() => onOpenAction("close-terms")}
          className="inline-flex h-9 w-full items-center justify-center rounded-sm border border-status-red-border bg-surface px-3 text-sm font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
        >
          Close terms
        </button>
      </div>
    </div>
  );
}

/** Persistent multi-query selection basket (340px desktop rail + collapsible mobile summary sheet). */
export function SelectionBasket({
  items,
  onRemoveItem,
  onClearBasket,
  onBulkComplete,
}: SelectionBasketProps) {
  const [activeGate, setActiveGate] = useState<BulkActionMode | null>(null);
  const [mobileOpen, setMobileOpen] = useState(false);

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
    setActiveGate(mode);
  };

  return (
    <>
      <aside
        aria-label="Selection basket"
        className="hidden lg:flex lg:w-[340px] lg:shrink-0 lg:flex-col rounded-md border border-border-hairline bg-surface p-4 self-start sticky top-20"
      >
        <BasketContents
          items={items}
          onRemoveItem={onRemoveItem}
          onClearBasket={onClearBasket}
          onOpenAction={openAction}
        />
      </aside>

      <div className="fixed inset-x-0 bottom-0 z-20 flex items-center justify-between gap-3 border-t border-border-hairline bg-surface px-4 py-3 shadow-popover lg:hidden">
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
              onRemoveItem={onRemoveItem}
              onClearBasket={onClearBasket}
              onOpenAction={openAction}
              onNavigateCsv={() => setMobileOpen(false)}
            />
          </div>
        </dialog>
      ) : null}

      {activeGate ? (
        <SummaryGateModal
          mode={activeGate}
          items={items}
          onClose={() => setActiveGate(null)}
          onSuccess={onBulkComplete}
        />
      ) : null}
    </>
  );
}
