import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  createColumnHelper,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ArrowDown, ArrowUp, Plus, SlidersHorizontal, X } from "lucide-react";
import {
  type FormEvent,
  useCallback,
  useDeferredValue,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { Link } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicHierarchyLevelInput,
  type AcademicHierarchyResponse,
  ApiRequestError,
  apiClient,
  type GroupLifecycleFilter,
  type GroupLifecycleState,
  NONE_TIER_VALUE,
  type TierLevelOptions,
  type TierValueMap,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { canManageAcademic } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";
import { Combobox, type ComboboxOption } from "../components/Combobox";
import {
  PrefixFilterBar,
  reconcileCompatibleTiers,
  type TierSelectionMap,
} from "../components/PrefixFilterBar";
import {
  SelectionBasket,
  type SelectionBasketStore,
  useIsGroupSelected,
  useSelectionBasketStore,
} from "../components/SelectionBasket";
import type { BulkCompletionDetails } from "../components/SummaryGateModal";

function deriveLifecycleState(
  effectiveFrom: string,
  effectiveTo: string | null | undefined,
): GroupLifecycleState {
  const now = new Date();
  const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
  if (today < effectiveFrom) {
    return "NOT_STARTED";
  }
  if (effectiveTo && today > effectiveTo) {
    return "CLOSED";
  }
  return "OPEN";
}

const tableConfigFeatures = tableFeatures({});
const columnHelper = createColumnHelper<
  typeof tableConfigFeatures,
  AcademicGroup
>();

const LIFECYCLE_BADGE_CLASSES: Record<GroupLifecycleState, string> = {
  OPEN: "border-status-green-border bg-status-green-soft text-status-green-text",
  NOT_STARTED:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  CLOSED:
    "border-status-slate-border bg-status-slate-soft text-status-slate-text",
};

const EMPTY_GROUPS: AcademicGroup[] = [];

function modalDialogRef(dialog: HTMLDialogElement | null) {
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
}

function toTierParams(tiers: TierSelectionMap): string[] {
  return Object.entries(tiers)
    .filter(([, value]) => value !== "")
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([key, value]) => `${key}:${value}`);
}

function todayDateString(): string {
  return new Date().toISOString().slice(0, 10);
}

interface EditableHierarchyRow extends AcademicHierarchyLevelInput {
  clientId: string;
}

function ConfigureHierarchyDialog({
  hierarchy,
  onClose,
  onSuccess,
}: {
  hierarchy: AcademicHierarchyResponse;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [rows, setRows] = useState<EditableHierarchyRow[]>(() =>
    [...hierarchy.levels]
      .sort((a, b) => a.position - b.position)
      .map((lvl, idx) => ({
        clientId: lvl.id,
        position: idx + 1,
        key: lvl.key,
        label: lvl.label,
        is_required: lvl.is_required,
      })),
  );
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const locked = hierarchy.locked;

  const updateRow = (
    index: number,
    patch: Partial<AcademicHierarchyLevelInput>,
  ) => {
    setRows((prev) =>
      prev.map((row, idx) => (idx === index ? { ...row, ...patch } : row)),
    );
  };

  const moveRow = (index: number, direction: -1 | 1) => {
    if (locked) {
      return;
    }
    const target = index + direction;
    if (target < 0 || target >= rows.length) {
      return;
    }
    setRows((prev) => {
      const next = [...prev];
      const temp = next[index];
      next[index] = next[target];
      next[target] = temp;
      return next.map((row, idx) => ({ ...row, position: idx + 1 }));
    });
  };

  const addRow = () => {
    if (locked) {
      return;
    }
    setRows((prev) => [
      ...prev,
      {
        clientId: `new-${Date.now()}-${prev.length}`,
        position: prev.length + 1,
        key: "",
        label: "",
        is_required: false,
      },
    ]);
  };

  const removeRow = (index: number) => {
    if (locked) {
      return;
    }
    setRows((prev) =>
      prev
        .filter((_, idx) => idx !== index)
        .map((row, idx) => ({ ...row, position: idx + 1 })),
    );
  };

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (rows.length === 0) {
      setErrorMessage("At least one hierarchy level is required.");
      return;
    }

    const normalized: AcademicHierarchyLevelInput[] = rows.map((row, idx) => ({
      position: idx + 1,
      key: row.key.trim().toLowerCase(),
      label: row.label.trim(),
      is_required: row.is_required,
    }));

    for (const row of normalized) {
      if (!row.key || !row.label) {
        setErrorMessage("Every tier needs both a key and a display label.");
        return;
      }
    }

    const hasBatch = normalized.some(
      (row) => row.key === "batch" && row.is_required,
    );
    if (!hasBatch) {
      setErrorMessage("The required 'batch' tier must remain configured.");
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.PUT("/api/v1/academic-hierarchy", {
        body: { levels: normalized },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update academic hierarchy.",
        );
      }
      toast.success("Academic hierarchy saved.");
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update academic hierarchy.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="configure-hierarchy-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-2xl rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="configure-hierarchy-title"
            className="text-lg font-semibold text-ink-strong"
          >
            Configure academic hierarchy
          </h2>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close dialog"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        {locked ? (
          <AlertBanner
            variant="info"
            message="Structural hierarchy is locked because academic groups already exist. You can rename tier labels without changing keys or order."
          />
        ) : null}

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-3">
            {rows.map((row, idx) => (
              <div
                key={row.clientId}
                className="grid grid-cols-1 gap-3 rounded-sm border border-border-hairline bg-canvas p-3 sm:grid-cols-12 sm:items-end"
              >
                <div className="sm:col-span-4 space-y-1">
                  <label
                    htmlFor={`hier-key-${idx}`}
                    className="block text-xs font-medium text-ink-strong"
                  >
                    Tier key
                  </label>
                  <input
                    id={`hier-key-${idx}`}
                    type="text"
                    disabled={locked}
                    value={row.key}
                    onChange={(event) =>
                      updateRow(idx, { key: event.target.value })
                    }
                    className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 font-mono text-sm text-ink-strong disabled:bg-surface-muted disabled:text-ink-muted"
                  />
                </div>

                <div className="sm:col-span-4 space-y-1">
                  <label
                    htmlFor={`hier-label-${idx}`}
                    className="block text-xs font-medium text-ink-strong"
                  >
                    Display label
                  </label>
                  <input
                    id={`hier-label-${idx}`}
                    type="text"
                    value={row.label}
                    onChange={(event) =>
                      updateRow(idx, { label: event.target.value })
                    }
                    className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                  />
                </div>

                <div className="sm:col-span-2 flex items-center gap-2 pb-1.5">
                  <input
                    id={`hier-req-${idx}`}
                    type="checkbox"
                    disabled={
                      locked || row.key.trim().toLowerCase() === "batch"
                    }
                    checked={row.is_required}
                    onChange={(event) =>
                      updateRow(idx, { is_required: event.target.checked })
                    }
                    className="h-4 w-4 accent-primary"
                  />
                  <label
                    htmlFor={`hier-req-${idx}`}
                    className="text-xs font-medium text-ink-strong"
                  >
                    Required
                  </label>
                </div>

                {!locked ? (
                  <div className="sm:col-span-2 flex items-center justify-end gap-1">
                    <button
                      type="button"
                      disabled={idx === 0}
                      onClick={() => moveRow(idx, -1)}
                      aria-label={`Move ${row.label || row.key} up`}
                      className="inline-flex h-8 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-ink-strong hover:bg-surface-muted disabled:opacity-40"
                    >
                      <ArrowUp className="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                    <button
                      type="button"
                      disabled={idx === rows.length - 1}
                      onClick={() => moveRow(idx, 1)}
                      aria-label={`Move ${row.label || row.key} down`}
                      className="inline-flex h-8 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-ink-strong hover:bg-surface-muted disabled:opacity-40"
                    >
                      <ArrowDown className="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                    <button
                      type="button"
                      disabled={row.key.trim().toLowerCase() === "batch"}
                      onClick={() => removeRow(idx)}
                      aria-label={`Remove ${row.label || row.key}`}
                      className="inline-flex h-8 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-status-red-text hover:bg-status-red-soft disabled:opacity-40"
                    >
                      <X className="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                  </div>
                ) : null}
              </div>
            ))}
          </div>

          {!locked ? (
            <button
              type="button"
              onClick={addRow}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Add tier level</span>
            </button>
          ) : null}

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            <button
              type="button"
              disabled={submitting}
              onClick={onClose}
              className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
            >
              Save hierarchy
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function CreateGroupDialog({
  levels,
  tierOptions,
  onClose,
  onSuccess,
}: {
  levels: AcademicHierarchyResponse["levels"];
  tierOptions: TierLevelOptions[];
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const orderedLevels = useMemo(
    () => [...levels].sort((a, b) => a.position - b.position),
    [levels],
  );
  const optionsByKey = useMemo(
    () => new Map(tierOptions.map((opt) => [opt.key, opt])),
    [tierOptions],
  );

  const [tierValues, setTierValues] = useState<Record<string, string>>({});
  const [effectiveFrom, setEffectiveFrom] = useState(todayDateString);
  const [effectiveTo, setEffectiveTo] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const payloadTiers: TierValueMap = {};
    for (const lvl of orderedLevels) {
      const raw = (tierValues[lvl.key] ?? "").trim();
      if (lvl.is_required && !raw) {
        setErrorMessage(`${lvl.label} is required.`);
        return;
      }
      payloadTiers[lvl.key] = raw ? raw : null;
    }

    if (!effectiveFrom) {
      setErrorMessage("Effective start date is required.");
      return;
    }
    if (effectiveTo && effectiveTo < effectiveFrom) {
      setErrorMessage("Effective end date cannot precede start date.");
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/academic-groups", {
        body: {
          tiers: payloadTiers,
          effective_from: effectiveFrom,
          effective_to: effectiveTo ? effectiveTo : null,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create academic group.",
        );
      }
      toast.success(`Created ${res.data.label}.`);
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create academic group.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="create-group-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="create-group-title"
            className="text-lg font-semibold text-ink-strong"
          >
            Create academic group
          </h2>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close dialog"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            {orderedLevels.map((lvl) => {
              const existing = optionsByKey.get(lvl.key)?.values ?? [];
              const options: ComboboxOption[] = existing.map((v) => ({
                value: v,
                label: v,
              }));
              return (
                <Combobox
                  key={lvl.key}
                  id={`create-group-tier-${lvl.key}`}
                  label={
                    lvl.is_required ? lvl.label : `${lvl.label} (optional)`
                  }
                  value={tierValues[lvl.key] ?? ""}
                  options={options}
                  required={lvl.is_required}
                  allowCustomValue={true}
                  placeholder={lvl.is_required ? "Required" : "Optional"}
                  onChange={(val) =>
                    setTierValues((prev) => ({
                      ...prev,
                      [lvl.key]: val === NONE_TIER_VALUE ? "" : val,
                    }))
                  }
                />
              );
            })}
          </div>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <label
                htmlFor="create-group-from"
                className="block text-sm font-medium text-ink-strong"
              >
                Effective from
              </label>
              <input
                id="create-group-from"
                type="date"
                required
                value={effectiveFrom}
                onChange={(event) => setEffectiveFrom(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
              />
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="create-group-to"
                className="block text-sm font-medium text-ink-strong"
              >
                Effective to (optional)
              </label>
              <input
                id="create-group-to"
                type="date"
                value={effectiveTo}
                onChange={(event) => setEffectiveTo(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
              />
            </div>
          </div>

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            <button
              type="button"
              disabled={submitting}
              onClick={onClose}
              className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
            >
              Save group
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function GroupBasketCell({
  group,
  store,
  getOrderedRows,
}: {
  group: AcademicGroup;
  store: SelectionBasketStore;
  getOrderedRows: () => readonly AcademicGroup[];
}) {
  const inBasket = useIsGroupSelected(store, group.id);

  return (
    <div className="flex items-center gap-2">
      <input
        type="checkbox"
        aria-label={`Select ${group.label}`}
        checked={inBasket}
        onChange={() => {}}
        onClick={(event) => {
          store.toggleRow(group, getOrderedRows(), event.shiftKey);
        }}
        className="h-4 w-4 shrink-0 rounded-xs border-border-control accent-primary"
      />
      {inBasket ? (
        <>
          <span className="inline-flex items-center rounded-xs border border-status-teal-text/30 bg-status-teal-soft px-2 py-0.5 text-xs font-medium text-status-teal-text">
            In basket
          </span>
          <button
            type="button"
            aria-label={`Remove ${group.label} from basket`}
            onClick={() => store.remove(group.id)}
            className="text-xs font-medium text-ink-muted hover:text-ink-strong hover:underline"
          >
            Remove
          </button>
        </>
      ) : (
        <button
          type="button"
          aria-label={`Add ${group.label} to basket`}
          onClick={(event) => {
            store.toggleRow(group, getOrderedRows(), event.shiftKey);
          }}
          className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
        >
          Add to basket
        </button>
      )}
    </div>
  );
}

/** Academic groups directory with faceted prefix comboboxes and persistent Selection Basket. */
export function GroupsPage() {
  const { person } = useAuth();
  const queryClient = useQueryClient();

  const [selectedTiers, setSelectedTiers] = useState<TierSelectionMap>({});
  const [lifecycle, setLifecycle] = useState<GroupLifecycleFilter>("ALL");
  const [searchQuery, setSearchQuery] = useState("");
  const deferredSearch = useDeferredValue(searchQuery);
  const [density, setDensity] = useState<"comfortable" | "compact">(
    "comfortable",
  );
  const [compatNotice, setCompatNotice] = useState<string | null>(null);
  const { store: basketStore, items: basketItems } = useSelectionBasketStore();
  const [hierarchyModalOpen, setHierarchyModalOpen] = useState(false);
  const [createGroupOpen, setCreateGroupOpen] = useState(false);

  const canManage = person ? canManageAcademic(person.active_role) : false;
  const pageTitle =
    person?.active_role === "STUDENT" ? "Academic cohort" : "Academic groups";

  const tierParams = useMemo(
    () => toTierParams(selectedTiers),
    [selectedTiers],
  );
  const trimmedSearch = deferredSearch.trim();

  const hierarchyQuery = useQuery({
    queryKey: ["academic-hierarchy"],
    queryFn: async (): Promise<AcademicHierarchyResponse> => {
      const res = await apiClient.GET("/api/v1/academic-hierarchy");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic hierarchy.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const tierOptionsQuery = useQuery({
    queryKey: ["academic-groups", "tier-options", tierParams, lifecycle],
    queryFn: async (): Promise<TierLevelOptions[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups/tier-options", {
        params: {
          query: {
            tier: tierParams.length > 0 ? tierParams : undefined,
            lifecycle: lifecycle === "ALL" ? undefined : lifecycle,
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load tier options.",
        );
      }
      return res.data.levels;
    },
    retry: false,
  });

  const groupsQuery = useQuery({
    queryKey: ["academic-groups", "list", tierParams, lifecycle, trimmedSearch],
    queryFn: async (): Promise<AcademicGroup[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: {
          query: {
            tier: tierParams.length > 0 ? tierParams : undefined,
            lifecycle: lifecycle === "ALL" ? undefined : lifecycle,
            q: trimmedSearch || undefined,
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic groups.",
        );
      }
      return res.data.items;
    },
    placeholderData: keepPreviousData,
    retry: false,
  });

  const handleTierChange = async (
    nextTiers: TierSelectionMap,
    changedKey?: string,
  ) => {
    setSelectedTiers(nextTiers);
    setCompatNotice(null);

    const levels = hierarchyQuery.data?.levels ?? [];
    if (!changedKey || levels.length === 0) {
      return;
    }
    const changedLevel = levels.find((l) => l.key === changedKey);
    if (!changedLevel) {
      return;
    }

    const hasLowerSelection = levels.some(
      (l) => l.position > changedLevel.position && Boolean(nextTiers[l.key]),
    );
    if (!hasLowerSelection) {
      return;
    }

    const prefixTiers: TierSelectionMap = {};
    for (const lvl of levels) {
      if (lvl.position <= changedLevel.position && nextTiers[lvl.key]) {
        prefixTiers[lvl.key] = nextTiers[lvl.key];
      }
    }

    const prefixParams = toTierParams(prefixTiers);
    const res = await apiClient.GET("/api/v1/academic-groups/tier-options", {
      params: {
        query: {
          tier: prefixParams.length > 0 ? prefixParams : undefined,
          lifecycle: lifecycle === "ALL" ? undefined : lifecycle,
        },
      },
    });
    if (res.error || !res.data) {
      return;
    }

    const { nextTiers: reconciled, clearedLabels } = reconcileCompatibleTiers(
      levels,
      res.data.levels,
      nextTiers,
      changedLevel.position,
    );
    if (clearedLabels.length > 0) {
      setSelectedTiers(reconciled);
      setCompatNotice(
        `Cleared incompatible filter: ${clearedLabels.join(", ")}.`,
      );
    }
  };

  const removeFromBasket = useCallback(
    (groupId: string) => {
      basketStore.remove(groupId);
    },
    [basketStore],
  );

  const addAllMatching = () => {
    basketStore.addAll(groupsQuery.data ?? EMPTY_GROUPS);
  };

  const handleResetFilters = () => {
    setSelectedTiers({});
    setLifecycle("ALL");
    setSearchQuery("");
    setCompatNotice(null);
  };

  const hasActiveFilters =
    Object.keys(selectedTiers).length > 0 ||
    lifecycle !== "ALL" ||
    searchQuery.trim() !== "";

  const invalidateAcademicQueries = async (details?: BulkCompletionDetails) => {
    if (
      details?.mode === "close-terms" &&
      details.closedIds &&
      details.closedIds.length > 0 &&
      details.effectiveTo
    ) {
      basketStore.applyBulkClose(
        details.closedIds,
        details.effectiveTo,
        deriveLifecycleState,
      );
    }
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["academic-hierarchy"] }),
      queryClient.invalidateQueries({ queryKey: ["academic-groups"] }),
      queryClient.invalidateQueries({ queryKey: ["academic-group"] }),
      queryClient.invalidateQueries({ queryKey: ["subjects"] }),
    ]);
  };

  const groups = groupsQuery.data ?? EMPTY_GROUPS;
  const orderedGroupsRef = useRef<AcademicGroup[]>(groups);
  orderedGroupsRef.current = groups;
  const getOrderedRows = useCallback(() => orderedGroupsRef.current, []);

  useEffect(() => {
    if (groupsQuery.data && groupsQuery.data.length > 0) {
      basketStore.syncFresh(groupsQuery.data);
    }
  }, [basketStore, groupsQuery.data]);

  const columns = useMemo(() => {
    const baseCols = [
      columnHelper.accessor("label", {
        header: "Academic group",
        cell: (info) => (
          <div className="space-y-0.5">
            <Link
              to={`/groups/${info.row.original.slug}`}
              className="font-medium text-primary hover:text-primary-hover hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              {info.getValue()}
            </Link>
            <p className="font-mono text-xs text-ink-muted">
              {info.row.original.anchor_id}
            </p>
          </div>
        ),
      }),
      columnHelper.display({
        id: "window",
        header: "Effective window",
        cell: (info) => (
          <span className="tabular-nums text-ink-body">
            {info.row.original.effective_from} –{" "}
            {info.row.original.effective_to ?? "Ongoing"}
          </span>
        ),
      }),
      columnHelper.accessor("lifecycle_state", {
        header: "Lifecycle",
        cell: (info) => {
          const state = info.getValue();
          return (
            <span
              className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${LIFECYCLE_BADGE_CLASSES[state]}`}
            >
              {state}
            </span>
          );
        },
      }),
    ];

    if (canManage) {
      baseCols.push(
        columnHelper.display({
          id: "basket",
          header: "Basket",
          cell: (info) => (
            <GroupBasketCell
              group={info.row.original}
              store={basketStore}
              getOrderedRows={getOrderedRows}
            />
          ),
        }),
      );
    }

    return columnHelper.columns(baseCols);
  }, [basketStore, canManage, getOrderedRows]);

  const table = useTable({
    features: tableConfigFeatures,
    columns,
    data: groups,
  });

  const tableRows = table.getRowModel().rows;
  const scrollParentRef = useRef<HTMLDivElement | null>(null);
  const rowVirtualizer = useVirtualizer({
    count: tableRows.length,
    getScrollElement: () => scrollParentRef.current,
    estimateSize: () => (density === "compact" ? 36 : 44),
    overscan: 8,
    initialRect: { width: 1000, height: 600 },
    observeElementRect: (instance, cb) => {
      const el = instance.scrollElement;
      if (!el) {
        return;
      }
      const measure = () => {
        const rect = el.getBoundingClientRect();
        cb({
          width: rect.width > 0 ? rect.width : 1000,
          height: rect.height > 0 ? rect.height : 600,
        });
      };
      measure();
      if (typeof ResizeObserver === "undefined") {
        return;
      }
      const ro = new ResizeObserver(measure);
      ro.observe(el);
      return () => ro.disconnect();
    },
  });
  const virtualRows = rowVirtualizer.getVirtualItems();
  const totalSize = rowVirtualizer.getTotalSize();
  const paddingTop = virtualRows.length > 0 ? virtualRows[0].start : 0;
  const paddingBottom =
    virtualRows.length > 0
      ? totalSize - virtualRows[virtualRows.length - 1].end
      : 0;

  const hierarchyError =
    hierarchyQuery.error instanceof ApiRequestError
      ? hierarchyQuery.error.message
      : hierarchyQuery.error
        ? "Unable to load academic hierarchy."
        : null;
  const groupsError =
    groupsQuery.error instanceof ApiRequestError
      ? groupsQuery.error.message
      : groupsQuery.error
        ? "Unable to load academic groups."
        : null;

  return (
    <div className="space-y-6 pb-20 lg:pb-0">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
          {pageTitle}
        </h1>

        {canManage ? (
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={!hierarchyQuery.data}
              onClick={() => setHierarchyModalOpen(true)}
              className="inline-flex h-10 items-center gap-2 rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
            >
              <SlidersHorizontal className="h-4 w-4" aria-hidden="true" />
              <span>Configure hierarchy</span>
            </button>

            <button
              type="button"
              disabled={!hierarchyQuery.data}
              onClick={() => setCreateGroupOpen(true)}
              className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Create group</span>
            </button>
          </div>
        ) : null}
      </header>

      {hierarchyError ? (
        <AlertBanner variant="error" message={hierarchyError} />
      ) : null}
      {groupsError ? (
        <AlertBanner variant="error" message={groupsError} />
      ) : null}

      {(hierarchyQuery.isPending && !hierarchyQuery.data) ||
      (groupsQuery.isPending && !groupsQuery.data) ? null : (
        <div className="flex flex-col gap-6 lg:flex-row lg:items-start">
          <div className="min-w-0 flex-1 space-y-4">
            {hierarchyQuery.data ? (
              <PrefixFilterBar
                levels={hierarchyQuery.data.levels}
                tierOptions={tierOptionsQuery.data ?? []}
                selectedTiers={selectedTiers}
                onTierChange={(next, changedKey) => {
                  void handleTierChange(next, changedKey);
                }}
                lifecycle={lifecycle}
                onLifecycleChange={setLifecycle}
                searchQuery={searchQuery}
                onSearchQueryChange={setSearchQuery}
                totalResults={groupsQuery.isPending ? undefined : groups.length}
                isLoading={groupsQuery.isPending}
                noticeMessage={compatNotice}
                onDismissNotice={() => setCompatNotice(null)}
              />
            ) : null}

            <section
              aria-label="Academic groups results"
              className="rounded-md border border-border-hairline bg-surface"
            >
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
                <p className="text-sm font-medium tabular-nums text-ink-strong">
                  {groupsQuery.isPending
                    ? "Loading academic groups..."
                    : `${groups.length} ${groups.length === 1 ? "group" : "groups"}`}
                </p>

                <div className="flex flex-wrap items-center gap-2">
                  <fieldset
                    aria-label="Row density"
                    className="inline-flex rounded-sm border border-border-control bg-surface-muted p-0.5"
                  >
                    <legend className="sr-only">Row density</legend>
                    <button
                      type="button"
                      aria-pressed={density === "compact"}
                      onClick={() => setDensity("compact")}
                      className={`rounded-xs px-2 py-1 text-xs font-medium transition-colors duration-150 ${
                        density === "compact"
                          ? "bg-surface text-ink-strong shadow-control"
                          : "text-ink-muted hover:text-ink-strong"
                      }`}
                    >
                      Compact
                    </button>
                    <button
                      type="button"
                      aria-pressed={density === "comfortable"}
                      onClick={() => setDensity("comfortable")}
                      className={`rounded-xs px-2 py-1 text-xs font-medium transition-colors duration-150 ${
                        density === "comfortable"
                          ? "bg-surface text-ink-strong shadow-control"
                          : "text-ink-muted hover:text-ink-strong"
                      }`}
                    >
                      Comfortable
                    </button>
                  </fieldset>

                  {canManage && groups.length > 0 ? (
                    <button
                      type="button"
                      onClick={addAllMatching}
                      className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                    >
                      Add all matching
                    </button>
                  ) : null}
                </div>
              </div>

              {groupsQuery.isPending ? (
                <div className="space-y-3 p-4" aria-busy="true">
                  <div className="h-5 w-1/3 rounded-xs bg-surface-muted animate-pulse" />
                  <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse" />
                  <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse" />
                </div>
              ) : groups.length === 0 ? (
                <div className="flex flex-wrap items-center justify-between gap-3 p-6 text-sm text-ink-muted">
                  <span>
                    Adjust filters above or create an academic group to get
                    started.
                  </span>
                  {hasActiveFilters ? (
                    <button
                      type="button"
                      onClick={handleResetFilters}
                      className="inline-flex h-8 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface shadow-primary hover:bg-primary-hover"
                    >
                      Reset filters
                    </button>
                  ) : null}
                </div>
              ) : (
                <div className="relative">
                  <div
                    ref={scrollParentRef}
                    className="max-h-[600px] overflow-auto overscroll-contain"
                  >
                    <table className="w-full border-collapse text-left text-sm">
                      <thead className="sticky top-0 z-10 bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                        {table.getHeaderGroups().map((headerGroup) => (
                          <tr
                            key={headerGroup.id}
                            className="border-b border-border-hairline"
                          >
                            {headerGroup.headers.map((header) => (
                              <th
                                key={header.id}
                                scope="col"
                                className="px-4 py-3 font-semibold"
                              >
                                {header.isPlaceholder ? null : (
                                  <table.FlexRender header={header} />
                                )}
                              </th>
                            ))}
                          </tr>
                        ))}
                      </thead>
                      <tbody className="divide-y divide-border-hairline">
                        {paddingTop > 0 ? (
                          <tr>
                            <td
                              colSpan={columns.length}
                              style={{ height: `${paddingTop}px` }}
                            />
                          </tr>
                        ) : null}
                        {virtualRows.map((virtualRow) => {
                          const row = tableRows[virtualRow.index];
                          if (!row) {
                            return null;
                          }
                          return (
                            <tr
                              key={row.id}
                              data-index={virtualRow.index}
                              className="hover:bg-canvas"
                            >
                              {row.getAllCells().map((cell) => (
                                <td
                                  key={cell.id}
                                  className={`px-4 align-middle ${
                                    density === "compact" ? "py-1.5" : "py-3"
                                  }`}
                                >
                                  <table.FlexRender cell={cell} />
                                </td>
                              ))}
                            </tr>
                          );
                        })}
                        {paddingBottom > 0 ? (
                          <tr>
                            <td
                              colSpan={columns.length}
                              style={{ height: `${paddingBottom}px` }}
                            />
                          </tr>
                        ) : null}
                      </tbody>
                    </table>
                  </div>
                  <div
                    aria-hidden="true"
                    className="pointer-events-none absolute inset-y-0 right-0 w-4 bg-gradient-to-l from-surface to-transparent"
                  />
                </div>
              )}
            </section>
          </div>

          {canManage ? (
            <SelectionBasket
              items={basketItems}
              onRemoveItem={removeFromBasket}
              onClearBasket={() => basketStore.clear()}
              onBulkComplete={invalidateAcademicQueries}
            />
          ) : null}
        </div>
      )}

      {hierarchyModalOpen && hierarchyQuery.data ? (
        <ConfigureHierarchyDialog
          hierarchy={hierarchyQuery.data}
          onClose={() => setHierarchyModalOpen(false)}
          onSuccess={invalidateAcademicQueries}
        />
      ) : null}

      {createGroupOpen && hierarchyQuery.data ? (
        <CreateGroupDialog
          levels={hierarchyQuery.data.levels}
          tierOptions={tierOptionsQuery.data ?? []}
          onClose={() => setCreateGroupOpen(false)}
          onSuccess={invalidateAcademicQueries}
        />
      ) : null}
    </div>
  );
}
