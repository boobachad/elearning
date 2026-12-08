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
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ChevronLeft,
  ChevronRight,
  Plus,
  SlidersHorizontal,
  X,
} from "lucide-react";
import {
  type FormEvent,
  useCallback,
  useDeferredValue,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { Link, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicHierarchyLevelInput,
  type AcademicHierarchyResponse,
  type AcademicTierRole,
  ApiRequestError,
  apiClient,
  type GroupLifecycleFilter,
  type GroupLifecycleState,
  NONE_TIER_VALUE,
  type TierLevelOptions,
  type TierValueMap,
  toApiRequestError,
} from "../api/client";
import type { components } from "../api/schema";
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
import {
  ACADEMIC_GROUPS_PAGE_SIZE,
  fetchAllAcademicGroups,
} from "../lib/academicGroups";

type WorkspaceSummaryResponse =
  components["schemas"]["WorkspaceSummaryResponse"];
type UpdateAcademicGroupRequest =
  components["schemas"]["UpdateAcademicGroupRequest"];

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

interface EditableHierarchyRow extends AcademicHierarchyLevelInput {
  clientId: string;
  tier_role: AcademicTierRole;
  inUseCount: number;
}

interface HierarchyPreset {
  id: string;
  name: string;
  levels: ReadonlyArray<{
    key: string;
    label: string;
    is_required: boolean;
    tier_role: AcademicTierRole;
  }>;
}

const HIERARCHY_PRESETS: ReadonlyArray<HierarchyPreset> = [
  {
    id: "engineering",
    name: "Standard Engineering / Multi-Campus",
    levels: [
      {
        key: "college",
        label: "College",
        is_required: true,
        tier_role: "STRUCTURAL",
      },
      {
        key: "degree",
        label: "Degree",
        is_required: true,
        tier_role: "STRUCTURAL",
      },
      {
        key: "branch",
        label: "Branch",
        is_required: false,
        tier_role: "STRUCTURAL",
      },
      {
        key: "specialization",
        label: "Specialization",
        is_required: false,
        tier_role: "STRUCTURAL",
      },
      {
        key: "batch",
        label: "Batch",
        is_required: true,
        tier_role: "INTAKE",
      },
      {
        key: "semester",
        label: "Semester",
        is_required: false,
        tier_role: "TERM",
      },
      {
        key: "division",
        label: "Division",
        is_required: false,
        tier_role: "STRUCTURAL",
      },
    ],
  },
  {
    id: "liberal-arts",
    name: "Liberal Arts / Degree-Program",
    levels: [
      {
        key: "college",
        label: "College",
        is_required: true,
        tier_role: "STRUCTURAL",
      },
      {
        key: "program",
        label: "Program",
        is_required: true,
        tier_role: "STRUCTURAL",
      },
      {
        key: "batch",
        label: "Batch",
        is_required: true,
        tier_role: "INTAKE",
      },
      {
        key: "semester",
        label: "Semester",
        is_required: false,
        tier_role: "TERM",
      },
      {
        key: "section",
        label: "Section",
        is_required: false,
        tier_role: "STRUCTURAL",
      },
    ],
  },
  {
    id: "graduate",
    name: "Graduate / Cohort-Only",
    levels: [
      {
        key: "school",
        label: "School",
        is_required: true,
        tier_role: "STRUCTURAL",
      },
      {
        key: "program",
        label: "Program",
        is_required: true,
        tier_role: "STRUCTURAL",
      },
      {
        key: "batch",
        label: "Batch",
        is_required: true,
        tier_role: "INTAKE",
      },
      {
        key: "cohort",
        label: "Cohort",
        is_required: false,
        tier_role: "STRUCTURAL",
      },
    ],
  },
];

const TIER_ROLE_OPTIONS: ReadonlyArray<{
  value: AcademicTierRole;
  label: string;
}> = [
  { value: "STRUCTURAL", label: "Structural" },
  { value: "INTAKE", label: "Intake" },
  { value: "TERM", label: "Term" },
];

const MAX_BATCH_COMBINATIONS = 200;

function parseVaryingValues(raw: string): string[] {
  const seen = new Set<string>();
  const result: string[] = [];
  for (const part of raw.split(/[\n,]+/)) {
    const trimmed = part.trim();
    if (!trimmed || trimmed.toLowerCase() === NONE_TIER_VALUE) {
      continue;
    }
    const lower = trimmed.toLowerCase();
    if (seen.has(lower)) {
      continue;
    }
    seen.add(lower);
    result.push(trimmed);
  }
  return result;
}

function defaultTierRole(
  key: string,
  tierRole?: AcademicTierRole,
): AcademicTierRole {
  if (tierRole) {
    return tierRole;
  }
  return key.trim().toLowerCase() === "batch" ? "INTAKE" : "STRUCTURAL";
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
        tier_role: defaultTierRole(lvl.key, lvl.tier_role),
        inUseCount: lvl.in_use_count ?? 0,
      })),
  );
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const locked = hierarchy.locked;
  const intakeCount = rows.filter((row) => row.tier_role === "INTAKE").length;

  const applyPreset = (preset: HierarchyPreset) => {
    if (locked) {
      return;
    }
    setErrorMessage(null);
    setRows(
      preset.levels.map((lvl, idx) => ({
        clientId: `preset-${preset.id}-${lvl.key}-${Date.now()}-${idx}`,
        position: idx + 1,
        key: lvl.key,
        label: lvl.label,
        is_required: lvl.is_required,
        tier_role: lvl.tier_role,
        inUseCount: 0,
      })),
    );
  };

  const updateRow = (
    index: number,
    patch: Partial<Omit<EditableHierarchyRow, "clientId" | "inUseCount">>,
  ) => {
    setRows((prev) =>
      prev.map((row, idx) => {
        if (idx !== index) {
          return row;
        }
        const next = { ...row, ...patch };
        if (next.tier_role === "INTAKE") {
          next.is_required = true;
        }
        return next;
      }),
    );
  };

  const moveRow = (index: number, direction: -1 | 1) => {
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
    setRows((prev) => [
      ...prev,
      {
        clientId: `new-${Date.now()}-${prev.length}`,
        position: prev.length + 1,
        key: "",
        label: "",
        is_required: false,
        tier_role: "STRUCTURAL",
        inUseCount: 0,
      },
    ]);
  };

  const removeRow = (index: number) => {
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
      is_required: row.tier_role === "INTAKE" ? true : row.is_required,
      tier_role: row.tier_role,
    }));

    const seenKeys = new Set<string>();
    for (const row of normalized) {
      if (!row.key || !row.label) {
        setErrorMessage("Every tier needs both a key and a display label.");
        return;
      }
      if (seenKeys.has(row.key)) {
        setErrorMessage("Hierarchy tier keys must be unique.");
        return;
      }
      seenKeys.add(row.key);
    }

    const intakeTiers = normalized.filter((row) => row.tier_role === "INTAKE");
    if (intakeTiers.length !== 1 || !intakeTiers[0]?.is_required) {
      setErrorMessage("Exactly one required tier must have role INTAKE.");
      return;
    }

    const termTiers = normalized.filter((row) => row.tier_role === "TERM");
    if (termTiers.length > 1) {
      setErrorMessage("At most one tier can have role TERM.");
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
      className="m-auto max-h-[90vh] w-full max-w-4xl overflow-y-auto rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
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
            message="Academic groups exist. You can add optional tiers, relax required tiers, reorder display positions, or set the Term tier. Removing used keys or tightening tiers with empty values is blocked."
          />
        ) : (
          <div className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-3">
            <p className="text-xs font-medium text-ink-strong">Day-0 presets</p>
            <div className="flex flex-wrap gap-2">
              {HIERARCHY_PRESETS.map((preset) => (
                <button
                  key={preset.id}
                  type="button"
                  onClick={() => applyPreset(preset)}
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                >
                  {preset.name}
                </button>
              ))}
            </div>
          </div>
        )}

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-3">
            {rows.map((row, idx) => {
              const isSoleIntake =
                row.tier_role === "INTAKE" && intakeCount <= 1;
              return (
                <div
                  key={row.clientId}
                  className="grid grid-cols-1 gap-3 rounded-sm border border-border-hairline bg-canvas p-3 sm:grid-cols-12 sm:items-end"
                >
                  <div className="space-y-1 sm:col-span-3">
                    <div className="flex items-center justify-between gap-2">
                      <label
                        htmlFor={`hier-key-${idx}`}
                        className="block text-xs font-medium text-ink-strong"
                      >
                        Tier key
                      </label>
                      {row.inUseCount > 0 ? (
                        <span className="inline-flex items-center rounded-pill border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium tabular-nums text-ink-muted">
                          {row.inUseCount}{" "}
                          {row.inUseCount === 1 ? "group" : "groups"}
                        </span>
                      ) : null}
                    </div>
                    <input
                      id={`hier-key-${idx}`}
                      type="text"
                      disabled={row.inUseCount > 0}
                      value={row.key}
                      onChange={(event) =>
                        updateRow(idx, { key: event.target.value })
                      }
                      className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 font-mono text-sm text-ink-strong disabled:bg-surface-muted disabled:text-ink-muted"
                    />
                  </div>

                  <div className="space-y-1 sm:col-span-3">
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

                  <div className="space-y-1 sm:col-span-2">
                    <label
                      htmlFor={`hier-role-${idx}`}
                      className="block text-xs font-medium text-ink-strong"
                    >
                      Tier role
                    </label>
                    <select
                      id={`hier-role-${idx}`}
                      value={row.tier_role}
                      onChange={(event) =>
                        updateRow(idx, {
                          tier_role: event.target.value as AcademicTierRole,
                        })
                      }
                      className="h-9 w-full rounded-sm border border-border-control bg-surface px-2 text-sm text-ink-strong"
                    >
                      {TIER_ROLE_OPTIONS.map((opt) => (
                        <option key={opt.value} value={opt.value}>
                          {opt.label}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="flex items-center gap-2 pb-1.5 sm:col-span-2">
                    <input
                      id={`hier-req-${idx}`}
                      type="checkbox"
                      disabled={row.tier_role === "INTAKE"}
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

                  <div className="flex items-center justify-end gap-1 sm:col-span-2">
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
                      disabled={isSoleIntake}
                      onClick={() => removeRow(idx)}
                      aria-label={`Remove ${row.label || row.key}`}
                      className="inline-flex h-8 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-status-red-text hover:bg-status-red-soft disabled:opacity-40"
                    >
                      <X className="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                  </div>
                </div>
              );
            })}
          </div>

          <button
            type="button"
            onClick={addRow}
            className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            <span>Add tier level</span>
          </button>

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

function buildInitialTierValues(
  levels: AcademicHierarchyResponse["levels"],
  selectedTiers: TierSelectionMap,
): Record<string, string> {
  const initial: Record<string, string> = {};
  for (const lvl of levels) {
    const raw = selectedTiers[lvl.key] ?? "";
    initial[lvl.key] = raw === NONE_TIER_VALUE ? "" : raw;
  }
  return initial;
}

function CreateGroupDialog({
  levels,
  tierOptions,
  selectedTiers,
  businessToday,
  onClose,
  onSuccess,
}: {
  levels: AcademicHierarchyResponse["levels"];
  tierOptions: TierLevelOptions[];
  selectedTiers: TierSelectionMap;
  businessToday?: string;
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

  const [mode, setMode] = useState<"single" | "matrix">("single");
  const [tierValues, setTierValues] = useState<Record<string, string>>(() =>
    buildInitialTierValues(levels, selectedTiers),
  );
  const [tierModes, setTierModes] = useState<
    Record<string, "fixed" | "varying">
  >({});
  const [varyingTexts, setVaryingTexts] = useState<Record<string, string>>({});
  const [effectiveFrom, setEffectiveFrom] = useState(businessToday ?? "");
  const [fromTouched, setFromTouched] = useState(false);
  const [effectiveTo, setEffectiveTo] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  useEffect(() => {
    if (!fromTouched && !effectiveFrom && businessToday) {
      setEffectiveFrom(businessToday);
    }
  }, [businessToday, effectiveFrom, fromTouched]);

  const varyingDimensions = useMemo(
    () =>
      orderedLevels
        .filter((lvl) => (tierModes[lvl.key] ?? "fixed") === "varying")
        .map((lvl) => ({
          level: lvl,
          values: parseVaryingValues(varyingTexts[lvl.key] ?? ""),
        })),
    [orderedLevels, tierModes, varyingTexts],
  );

  const totalCombinations = useMemo(() => {
    if (varyingDimensions.length === 0) {
      return 0;
    }
    return varyingDimensions.reduce((acc, dim) => acc * dim.values.length, 1);
  }, [varyingDimensions]);

  const isOverBatchLimit =
    mode === "matrix" && totalCombinations > MAX_BATCH_COMBINATIONS;

  const removeVaryingChip = (key: string, valueToRemove: string) => {
    const remaining = parseVaryingValues(varyingTexts[key] ?? "").filter(
      (val) => val !== valueToRemove,
    );
    setVaryingTexts((prev) => ({
      ...prev,
      [key]: remaining.join(", "),
    }));
  };

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (!effectiveFrom) {
      setErrorMessage("Effective start date is required.");
      return;
    }
    if (effectiveTo && effectiveTo < effectiveFrom) {
      setErrorMessage("Effective end date cannot precede start date.");
      return;
    }

    if (mode === "single") {
      const payloadTiers: TierValueMap = {};
      for (const lvl of orderedLevels) {
        const raw = (tierValues[lvl.key] ?? "").trim();
        if (lvl.is_required && (!raw || raw === NONE_TIER_VALUE)) {
          setErrorMessage(`${lvl.label} is required.`);
          return;
        }
        payloadTiers[lvl.key] = raw && raw !== NONE_TIER_VALUE ? raw : null;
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
      return;
    }

    if (varyingDimensions.length === 0) {
      setErrorMessage(
        "Set at least one tier to Varying, or switch to Single group mode.",
      );
      return;
    }
    for (const dim of varyingDimensions) {
      if (dim.values.length === 0) {
        setErrorMessage(
          `${dim.level.label} requires at least one value when Varying.`,
        );
        return;
      }
    }
    if (totalCombinations > MAX_BATCH_COMBINATIONS) {
      setErrorMessage(
        `Matrix generator supports at most ${MAX_BATCH_COMBINATIONS} combinations per batch (currently ${totalCombinations}).`,
      );
      return;
    }

    const fixedTiers: TierValueMap = {};
    const varyingTiers: Record<string, string[]> = {};
    for (const lvl of orderedLevels) {
      if ((tierModes[lvl.key] ?? "fixed") === "varying") {
        varyingTiers[lvl.key] = parseVaryingValues(varyingTexts[lvl.key] ?? "");
        continue;
      }
      const raw = (tierValues[lvl.key] ?? "").trim();
      if (lvl.is_required && (!raw || raw === NONE_TIER_VALUE)) {
        setErrorMessage(`${lvl.label} is required.`);
        return;
      }
      fixedTiers[lvl.key] = raw && raw !== NONE_TIER_VALUE ? raw : null;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/academic-groups/batch-create", {
        body: {
          fixed_tiers: fixedTiers,
          varying_tiers: varyingTiers,
          effective_from: effectiveFrom,
          effective_to: effectiveTo ? effectiveTo : null,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to generate academic groups.",
        );
      }
      toast.success(
        `Created ${res.data.created.length} groups (${res.data.existing.length} already existed).`,
      );
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to generate academic groups.",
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
      className="m-auto max-h-[90vh] w-full max-w-2xl overflow-y-auto rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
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

        <fieldset className="inline-flex rounded-sm border border-border-control bg-surface-muted p-0.5">
          <legend className="sr-only">Creation mode</legend>
          <button
            type="button"
            aria-pressed={mode === "single"}
            onClick={() => {
              setMode("single");
              setErrorMessage(null);
            }}
            className={`rounded-xs px-3 py-1.5 text-xs font-medium transition-colors duration-150 ${
              mode === "single"
                ? "bg-surface text-ink-strong shadow-control"
                : "text-ink-muted hover:text-ink-strong"
            }`}
          >
            Single group
          </button>
          <button
            type="button"
            aria-pressed={mode === "matrix"}
            onClick={() => {
              setMode("matrix");
              setErrorMessage(null);
            }}
            className={`rounded-xs px-3 py-1.5 text-xs font-medium transition-colors duration-150 ${
              mode === "matrix"
                ? "bg-surface text-ink-strong shadow-control"
                : "text-ink-muted hover:text-ink-strong"
            }`}
          >
            Matrix generator
          </button>
        </fieldset>

        {isOverBatchLimit ? (
          <AlertBanner
            variant="error"
            message={`Matrix generator supports at most ${MAX_BATCH_COMBINATIONS} combinations per batch (currently ${totalCombinations}).`}
          />
        ) : null}

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          {mode === "single" ? (
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              {orderedLevels.map((lvl) => {
                const existing = optionsByKey.get(lvl.key)?.values ?? [];
                const options: ComboboxOption[] = existing.map((v) => ({
                  value: v,
                  label: v,
                }));
                const currentVal = tierValues[lvl.key] ?? "";
                const pinnedNone =
                  !lvl.is_required &&
                  selectedTiers[lvl.key] === NONE_TIER_VALUE &&
                  currentVal === "";
                return (
                  <Combobox
                    key={lvl.key}
                    id={`create-group-tier-${lvl.key}`}
                    label={
                      lvl.is_required ? lvl.label : `${lvl.label} (optional)`
                    }
                    value={currentVal}
                    options={options}
                    required={lvl.is_required}
                    allowCustomValue={true}
                    placeholder={
                      lvl.is_required
                        ? "Required"
                        : pinnedNone
                          ? "(None)"
                          : "Optional"
                    }
                    helperText={
                      pinnedNone
                        ? "Pinned to (None) from active prefix"
                        : undefined
                    }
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
          ) : (
            <div className="space-y-3">
              {orderedLevels.map((lvl) => {
                const tierMode = tierModes[lvl.key] ?? "fixed";
                const existing = optionsByKey.get(lvl.key)?.values ?? [];
                const options: ComboboxOption[] = existing.map((v) => ({
                  value: v,
                  label: v,
                }));
                const currentVal = tierValues[lvl.key] ?? "";
                const pinnedNone =
                  !lvl.is_required &&
                  selectedTiers[lvl.key] === NONE_TIER_VALUE &&
                  currentVal === "";
                const parsedValues = parseVaryingValues(
                  varyingTexts[lvl.key] ?? "",
                );
                return (
                  <div
                    key={lvl.key}
                    className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-3"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="text-xs font-medium text-ink-strong">
                        {lvl.is_required
                          ? lvl.label
                          : `${lvl.label} (optional)`}
                      </span>
                      <div className="inline-flex rounded-sm border border-border-control bg-surface-muted p-0.5">
                        <button
                          type="button"
                          aria-label={`${lvl.label} fixed`}
                          aria-pressed={tierMode === "fixed"}
                          onClick={() =>
                            setTierModes((prev) => ({
                              ...prev,
                              [lvl.key]: "fixed",
                            }))
                          }
                          className={`rounded-xs px-2 py-0.5 text-xs font-medium ${
                            tierMode === "fixed"
                              ? "bg-surface text-ink-strong shadow-control"
                              : "text-ink-muted hover:text-ink-strong"
                          }`}
                        >
                          Fixed
                        </button>
                        <button
                          type="button"
                          aria-label={`${lvl.label} varying`}
                          aria-pressed={tierMode === "varying"}
                          onClick={() =>
                            setTierModes((prev) => ({
                              ...prev,
                              [lvl.key]: "varying",
                            }))
                          }
                          className={`rounded-xs px-2 py-0.5 text-xs font-medium ${
                            tierMode === "varying"
                              ? "bg-surface text-ink-strong shadow-control"
                              : "text-ink-muted hover:text-ink-strong"
                          }`}
                        >
                          Varying
                        </button>
                      </div>
                    </div>

                    {tierMode === "fixed" ? (
                      <Combobox
                        id={`matrix-fixed-${lvl.key}`}
                        label={lvl.label}
                        value={currentVal}
                        options={options}
                        required={lvl.is_required}
                        allowCustomValue={true}
                        placeholder={
                          lvl.is_required
                            ? "Required"
                            : pinnedNone
                              ? "(None)"
                              : "Optional"
                        }
                        helperText={
                          pinnedNone
                            ? "Pinned to (None) from active prefix"
                            : undefined
                        }
                        onChange={(val) =>
                          setTierValues((prev) => ({
                            ...prev,
                            [lvl.key]: val === NONE_TIER_VALUE ? "" : val,
                          }))
                        }
                      />
                    ) : (
                      <div className="space-y-2">
                        <label
                          htmlFor={`matrix-varying-${lvl.key}`}
                          className="block text-xs font-medium text-ink-strong"
                        >
                          {lvl.label} values (comma or newline separated)
                        </label>
                        <textarea
                          id={`matrix-varying-${lvl.key}`}
                          rows={2}
                          value={varyingTexts[lvl.key] ?? ""}
                          placeholder="e.g. CSE, ECE, ME"
                          onChange={(event) =>
                            setVaryingTexts((prev) => ({
                              ...prev,
                              [lvl.key]: event.target.value,
                            }))
                          }
                          className="w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong placeholder:text-ink-muted"
                        />
                        {parsedValues.length > 0 ? (
                          <div className="flex flex-wrap gap-1.5">
                            {parsedValues.map((val) => (
                              <span
                                key={val}
                                className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-surface px-2 py-0.5 text-xs font-medium text-ink-strong"
                              >
                                <span>{val}</span>
                                <button
                                  type="button"
                                  aria-label={`Remove ${val} from ${lvl.label}`}
                                  onClick={() =>
                                    removeVaryingChip(lvl.key, val)
                                  }
                                  className="inline-flex h-4 w-4 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                                >
                                  <X className="h-3 w-3" aria-hidden="true" />
                                </button>
                              </span>
                            ))}
                          </div>
                        ) : null}
                      </div>
                    )}
                  </div>
                );
              })}

              <div className="flex flex-wrap items-center justify-between gap-2 rounded-sm border border-border-hairline bg-surface-tint px-3 py-2 text-xs text-ink-strong">
                <span>Combination preview</span>
                <span className="font-semibold tabular-nums">
                  {varyingDimensions.length === 0
                    ? "Set at least one tier to Varying"
                    : varyingDimensions.some((d) => d.values.length === 0)
                      ? "Enter values for all Varying tiers"
                      : varyingDimensions.length > 1
                        ? `${varyingDimensions.map((d) => d.values.length).join(" × ")} = ${totalCombinations} ${totalCombinations === 1 ? "cohort" : "cohorts"} to generate`
                        : `${totalCombinations} ${totalCombinations === 1 ? "cohort" : "cohorts"} to generate`}
                </span>
              </div>
            </div>
          )}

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
                onChange={(event) => {
                  setFromTouched(true);
                  setEffectiveFrom(event.target.value);
                }}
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
              disabled={submitting || isOverBatchLimit}
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface tabular-nums hover:bg-primary-hover disabled:opacity-60"
            >
              {mode === "single"
                ? "Save group"
                : totalCombinations > 0
                  ? `Generate ${totalCombinations} ${totalCombinations === 1 ? "group" : "groups"}`
                  : "Generate groups"}
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function EditGroupDialog({
  group,
  businessToday,
  onClose,
  onSuccess,
}: {
  group: AcademicGroup;
  businessToday?: string;
  onClose: () => void;
  onSuccess: (updated: AcademicGroup) => Promise<void>;
}) {
  const isClosed = group.lifecycle_state === "CLOSED";
  const [effectiveFrom, setEffectiveFrom] = useState(group.effective_from);
  const [effectiveTo, setEffectiveTo] = useState(group.effective_to ?? "");
  const [clearEffectiveTo, setClearEffectiveTo] = useState(false);
  const [closeNow, setCloseNow] = useState(false);
  const [reopenGroup, setReopenGroup] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (!effectiveFrom) {
      setErrorMessage("Effective start date is required.");
      return;
    }
    if (!clearEffectiveTo && effectiveTo && effectiveTo < effectiveFrom) {
      setErrorMessage("Effective end date cannot precede start date.");
      return;
    }
    if (
      closeNow &&
      !clearEffectiveTo &&
      effectiveTo !== (group.effective_to ?? "") &&
      effectiveTo &&
      businessToday &&
      effectiveTo > businessToday
    ) {
      setErrorMessage(
        `Close date cannot be in the future when closing immediately (today is ${businessToday}).`,
      );
      return;
    }

    const body: UpdateAcademicGroupRequest = {};
    if (effectiveFrom !== group.effective_from) {
      body.effective_from = effectiveFrom;
    }
    if (clearEffectiveTo) {
      body.clear_effective_to = true;
    } else if (effectiveTo !== (group.effective_to ?? "")) {
      if (effectiveTo) {
        body.effective_to = effectiveTo;
      } else {
        body.clear_effective_to = true;
      }
    }
    if (isClosed && reopenGroup) {
      body.clear_closed_at = true;
    } else if (!isClosed && closeNow) {
      body.close_now = true;
    }

    if (Object.keys(body).length === 0) {
      onClose();
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.PATCH("/api/v1/academic-groups/{slug}", {
        params: { path: { slug: group.slug } },
        body,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update academic group.",
        );
      }
      toast.success(`Updated ${res.data.label}.`);
      await onSuccess(res.data);
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update academic group.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="edit-group-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <div className="min-w-0">
            <h2
              id="edit-group-title"
              className="text-lg font-semibold text-ink-strong"
            >
              Edit group lifecycle
            </h2>
            <p className="truncate text-xs text-ink-muted">{group.label}</p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close dialog"
            className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        {!isClosed && closeNow && group.active_student_count > 0 ? (
          <AlertBanner
            variant="warning"
            title="Active students remain"
            message={`${group.active_student_count} active ${group.active_student_count === 1 ? "student remains" : "students remain"} placed in this cohort. Closing marks the cohort closed without ending student placements.`}
          />
        ) : null}

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <label
                htmlFor="edit-group-from"
                className="block text-sm font-medium text-ink-strong"
              >
                Effective from
              </label>
              <input
                id="edit-group-from"
                type="date"
                required
                value={effectiveFrom}
                onChange={(event) => setEffectiveFrom(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="edit-group-to"
                className="block text-sm font-medium text-ink-strong"
              >
                Effective to (optional)
              </label>
              <input
                id="edit-group-to"
                type="date"
                disabled={clearEffectiveTo}
                value={clearEffectiveTo ? "" : effectiveTo}
                onChange={(event) => {
                  setClearEffectiveTo(false);
                  setEffectiveTo(event.target.value);
                }}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong disabled:bg-surface-muted disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>
          </div>

          <label className="flex items-center gap-2 text-sm text-ink-strong">
            <input
              type="checkbox"
              checked={clearEffectiveTo}
              onChange={(event) => setClearEffectiveTo(event.target.checked)}
              className="h-4 w-4 accent-primary"
            />
            <span>Clear effective end date (set ongoing)</span>
          </label>

          {isClosed ? (
            <label className="flex items-start gap-2 rounded-sm border border-border-hairline bg-canvas-well p-3 text-sm text-ink-strong">
              <input
                type="checkbox"
                checked={reopenGroup}
                onChange={(event) => {
                  const nextReopen = event.target.checked;
                  setReopenGroup(nextReopen);
                  if (
                    nextReopen &&
                    group.effective_to &&
                    businessToday &&
                    group.effective_to <= businessToday
                  ) {
                    setClearEffectiveTo(true);
                  }
                }}
                className="mt-0.5 h-4 w-4 accent-primary"
              />
              <span>
                <span className="font-medium">Reopen group</span>
                <span className="block text-xs text-ink-muted">
                  Reopens the cohort to OPEN (or NOT_STARTED if the start date
                  is in the future).
                </span>
              </span>
            </label>
          ) : (
            <label className="flex items-start gap-2 rounded-sm border border-status-amber-border bg-status-amber-soft p-3 text-sm text-status-amber-text">
              <input
                type="checkbox"
                checked={closeNow}
                onChange={(event) => setCloseNow(event.target.checked)}
                className="mt-0.5 h-4 w-4 accent-primary"
              />
              <span>
                <span className="font-medium">Close immediately</span>
                <span className="block text-xs">
                  Marks this {group.lifecycle_state} cohort CLOSED right now
                  without mutating student placements.
                </span>
              </span>
            </label>
          )}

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
              Save changes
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
          <span className="inline-flex items-center whitespace-nowrap rounded-xs border border-status-teal-text/30 bg-status-teal-soft px-2 py-0.5 text-xs font-medium text-status-teal-text">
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

function parseLifecycleParam(raw: string | null): GroupLifecycleFilter {
  if (
    raw === "ALL" ||
    raw === "OPEN" ||
    raw === "NOT_STARTED" ||
    raw === "CLOSED"
  ) {
    return raw;
  }
  return "OPEN";
}

function parseTiersFromSearchParams(params: URLSearchParams): TierSelectionMap {
  const result: TierSelectionMap = {};
  for (const entry of params.getAll("tier")) {
    const colonIdx = entry.indexOf(":");
    if (colonIdx <= 0) {
      continue;
    }
    const key = entry.slice(0, colonIdx).trim();
    const val = entry.slice(colonIdx + 1).trim();
    if (key && val) {
      result[key] = val;
    }
  }
  return result;
}

function parseOffsetParam(raw: string | null): number {
  if (!raw) {
    return 0;
  }
  const parsed = Number.parseInt(raw, 10);
  if (!Number.isFinite(parsed) || parsed < 0) {
    return 0;
  }
  return parsed;
}

function parseHasActiveStudentsParam(raw: string | null): boolean | undefined {
  if (raw === "true") {
    return true;
  }
  if (raw === "false") {
    return false;
  }
  return undefined;
}

/** Academic groups directory with faceted prefix comboboxes and persistent Selection Basket. */
export function GroupsPage() {
  const { person } = useAuth();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const selectedTiers = useMemo(
    () => parseTiersFromSearchParams(searchParams),
    [searchParams],
  );
  const lifecycle = useMemo(
    () => parseLifecycleParam(searchParams.get("lifecycle")),
    [searchParams],
  );
  const hasActiveStudents = useMemo(
    () => parseHasActiveStudentsParam(searchParams.get("has_active_students")),
    [searchParams],
  );
  const offset = useMemo(
    () => parseOffsetParam(searchParams.get("offset")),
    [searchParams],
  );
  const searchQuery = searchParams.get("q") ?? "";
  const deferredSearch = useDeferredValue(searchQuery);
  const [density, setDensity] = useState<"comfortable" | "compact">(
    "comfortable",
  );
  const [compatNotice, setCompatNotice] = useState<string | null>(null);
  const [basketSyncing, setBasketSyncing] = useState(false);
  const [pendingReconcile, setPendingReconcile] = useState<{
    position: number;
    expectedTierParamsKey: string;
  } | null>(null);
  const [unfilteredTotalCount, setUnfilteredTotalCount] = useState<
    number | undefined
  >(undefined);
  const { store: basketStore, items: basketItems } = useSelectionBasketStore();
  const [hierarchyModalOpen, setHierarchyModalOpen] = useState(false);
  const [createGroupOpen, setCreateGroupOpen] = useState(false);
  const [editingGroup, setEditingGroup] = useState<AcademicGroup | null>(null);

  const updateUrlFilters = useCallback(
    (patch: {
      tiers?: TierSelectionMap;
      lifecycle?: GroupLifecycleFilter;
      hasActiveStudents?: boolean | null;
      q?: string;
      offset?: number;
    }) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          const filterChanged =
            patch.tiers !== undefined ||
            patch.lifecycle !== undefined ||
            patch.hasActiveStudents !== undefined ||
            patch.q !== undefined;
          if (patch.tiers !== undefined) {
            next.delete("tier");
            for (const pair of toTierParams(patch.tiers)) {
              next.append("tier", pair);
            }
          }
          if (patch.lifecycle !== undefined) {
            next.set("lifecycle", patch.lifecycle);
          }
          if (patch.hasActiveStudents !== undefined) {
            if (patch.hasActiveStudents === null) {
              next.delete("has_active_students");
            } else {
              next.set("has_active_students", String(patch.hasActiveStudents));
            }
          }
          if (patch.q !== undefined) {
            if (patch.q === "") {
              next.delete("q");
            } else {
              next.set("q", patch.q);
            }
          }
          if (patch.offset !== undefined) {
            if (patch.offset <= 0) {
              next.delete("offset");
            } else {
              next.set("offset", String(patch.offset));
            }
          } else if (filterChanged) {
            next.delete("offset");
          }
          return next;
        },
        { replace: true },
      );
    },
    [setSearchParams],
  );

  const setLifecycle = useCallback(
    (nextLifecycle: GroupLifecycleFilter) => {
      updateUrlFilters({ lifecycle: nextLifecycle });
    },
    [updateUrlFilters],
  );

  const setSearchQuery = useCallback(
    (nextQuery: string) => {
      updateUrlFilters({ q: nextQuery });
    },
    [updateUrlFilters],
  );

  const canManage = person ? canManageAcademic(person.active_role) : false;
  const pageTitle =
    person?.active_role === "STUDENT" ? "Academic cohort" : "Academic groups";

  const tierParams = useMemo(
    () => toTierParams(selectedTiers),
    [selectedTiers],
  );
  const tierParamsKey = useMemo(() => tierParams.join("&"), [tierParams]);
  const trimmedSearch = deferredSearch.trim();

  const workspaceSummaryQuery = useQuery({
    queryKey: ["workspace-summary"],
    queryFn: async (): Promise<WorkspaceSummaryResponse> => {
      const res = await apiClient.GET("/api/v1/workspace-summary");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load workspace summary.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const businessToday = workspaceSummaryQuery.data?.business_today;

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
    queryKey: ["academic-groups", "tier-options", tierParamsKey, lifecycle],
    queryFn: async (): Promise<{
      levels: TierLevelOptions[];
      tierParamsKey: string;
    }> => {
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
      return { levels: res.data.levels, tierParamsKey };
    },
    placeholderData: keepPreviousData,
    retry: false,
  });

  const groupsQuery = useQuery({
    queryKey: [
      "academic-groups",
      "list",
      tierParams,
      lifecycle,
      hasActiveStudents,
      trimmedSearch,
      offset,
    ],
    queryFn: async (): Promise<{
      items: AcademicGroup[];
      totalCount: number;
    }> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: {
          query: {
            tier: tierParams.length > 0 ? tierParams : undefined,
            lifecycle: lifecycle === "ALL" ? undefined : lifecycle,
            has_active_students: hasActiveStudents,
            q: trimmedSearch || undefined,
            limit: ACADEMIC_GROUPS_PAGE_SIZE,
            offset: offset > 0 ? offset : undefined,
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
      return {
        items: res.data.items,
        totalCount: res.data.total_count ?? res.data.items.length,
      };
    },
    placeholderData: keepPreviousData,
    retry: false,
  });

  useEffect(() => {
    if (
      !groupsQuery.isPending &&
      !groupsQuery.isPlaceholderData &&
      groupsQuery.data &&
      offset > 0 &&
      offset >= groupsQuery.data.totalCount
    ) {
      const total = groupsQuery.data.totalCount;
      const lastOffset =
        total > 0
          ? Math.floor((total - 1) / ACADEMIC_GROUPS_PAGE_SIZE) *
            ACADEMIC_GROUPS_PAGE_SIZE
          : 0;
      updateUrlFilters({ offset: lastOffset });
    }
  }, [
    groupsQuery.data,
    groupsQuery.isPending,
    groupsQuery.isPlaceholderData,
    offset,
    updateUrlFilters,
  ]);

  useEffect(() => {
    if (
      tierParams.length === 0 &&
      trimmedSearch === "" &&
      hasActiveStudents === undefined &&
      groupsQuery.data !== undefined
    ) {
      setUnfilteredTotalCount(groupsQuery.data.totalCount);
    }
  }, [groupsQuery.data, hasActiveStudents, tierParams.length, trimmedSearch]);

  const handleTierChange = useCallback(
    (nextTiers: TierSelectionMap, changedKey?: string) => {
      updateUrlFilters({ tiers: nextTiers });
      setCompatNotice(null);

      const levels = hierarchyQuery.data?.levels ?? [];
      if (!changedKey || levels.length === 0) {
        setPendingReconcile(null);
        return;
      }
      const changedLevel = levels.find((l) => l.key === changedKey);
      if (!changedLevel) {
        setPendingReconcile(null);
        return;
      }
      const hasLowerSelection = levels.some(
        (l) => l.position > changedLevel.position && Boolean(nextTiers[l.key]),
      );
      setPendingReconcile(
        hasLowerSelection
          ? {
              position: changedLevel.position,
              expectedTierParamsKey: toTierParams(nextTiers).join("&"),
            }
          : null,
      );
    },
    [hierarchyQuery.data?.levels, updateUrlFilters],
  );

  useEffect(() => {
    if (
      !pendingReconcile ||
      tierParamsKey !== pendingReconcile.expectedTierParamsKey ||
      !tierOptionsQuery.data ||
      tierOptionsQuery.data.tierParamsKey !==
        pendingReconcile.expectedTierParamsKey ||
      !hierarchyQuery.data
    ) {
      return;
    }
    const { nextTiers: reconciled, clearedLabels } = reconcileCompatibleTiers(
      hierarchyQuery.data.levels,
      tierOptionsQuery.data.levels,
      selectedTiers,
      pendingReconcile.position,
    );
    setPendingReconcile(null);
    if (clearedLabels.length > 0) {
      updateUrlFilters({ tiers: reconciled });
      setCompatNotice(
        `Cleared incompatible filter: ${clearedLabels.join(", ")}.`,
      );
    }
  }, [
    hierarchyQuery.data,
    pendingReconcile,
    selectedTiers,
    tierOptionsQuery.data,
    tierParamsKey,
    updateUrlFilters,
  ]);

  const removeFromBasket = useCallback(
    (groupId: string) => {
      basketStore.remove(groupId);
    },
    [basketStore],
  );

  const groups = groupsQuery.data?.items ?? EMPTY_GROUPS;
  const totalCount = groupsQuery.data?.totalCount ?? groups.length;
  const isPaginated = totalCount > ACADEMIC_GROUPS_PAGE_SIZE || offset > 0;
  const totalPages = Math.max(
    1,
    Math.ceil(totalCount / ACADEMIC_GROUPS_PAGE_SIZE),
  );
  const currentPage = Math.min(
    totalPages,
    Math.floor(offset / ACADEMIC_GROUPS_PAGE_SIZE) + 1,
  );
  const rangeStart = groups.length === 0 ? 0 : offset + 1;
  const rangeEnd = offset + groups.length;
  const canGoPrev = offset > 0;
  const canGoNext = offset + groups.length < totalCount;

  const basketIdSet = useMemo(
    () => new Set(basketItems.map((item) => item.id)),
    [basketItems],
  );
  const alreadyInBasketCount = useMemo(
    () => groups.filter((g) => basketIdSet.has(g.id)).length,
    [basketIdSet, groups],
  );
  const remainingGroups = useMemo(
    () => groups.filter((g) => !basketIdSet.has(g.id)),
    [basketIdSet, groups],
  );
  const remainingCount = remainingGroups.length;

  const resolveAllMatchingGroups = async (): Promise<AcademicGroup[]> => {
    if (!isPaginated && groups.length >= totalCount) {
      return groups;
    }
    return fetchAllAcademicGroups(
      {
        tier: tierParams,
        lifecycle,
        has_active_students: hasActiveStudents,
        q: trimmedSearch || undefined,
      },
      "Unable to load all matching academic groups.",
    );
  };

  const addAllMatching = async () => {
    if (!isPaginated && groups.length >= totalCount) {
      basketStore.addAll(groups);
      return;
    }
    setBasketSyncing(true);
    try {
      const all = await resolveAllMatchingGroups();
      basketStore.addAll(all);
    } catch (err) {
      toast.error(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to add all matching academic groups to basket.",
      );
    } finally {
      setBasketSyncing(false);
    }
  };

  const replaceBasketWithMatching = async () => {
    if (!isPaginated && groups.length >= totalCount) {
      basketStore.clear();
      basketStore.addAll(groups);
      return;
    }
    setBasketSyncing(true);
    try {
      const all = await resolveAllMatchingGroups();
      basketStore.clear();
      basketStore.addAll(all);
    } catch (err) {
      toast.error(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to replace basket with matching academic groups.",
      );
    } finally {
      setBasketSyncing(false);
    }
  };

  const handleResetFilters = () => {
    updateUrlFilters({
      tiers: {},
      lifecycle: "ALL",
      hasActiveStudents: null,
      q: "",
    });
    setCompatNotice(null);
    setPendingReconcile(null);
  };

  const importPrefixHref = useMemo(() => {
    const params = new URLSearchParams();
    for (const pair of tierParams) {
      params.append("tier", pair);
    }
    const qs = params.toString();
    return qs ? `/imports?${qs}` : "/imports";
  }, [tierParams]);

  const hasActiveFilters =
    Object.keys(selectedTiers).length > 0 ||
    lifecycle !== "ALL" ||
    hasActiveStudents !== undefined ||
    searchQuery.trim() !== "";

  const invalidateAcademicQueries = async (details?: BulkCompletionDetails) => {
    if (
      details?.mode === "close-terms" &&
      details.closedIds &&
      details.closedIds.length > 0
    ) {
      basketStore.applyBulkClose(details.closedIds, {
        closeNow: Boolean(details.closeNow),
        effectiveTo: details.effectiveTo,
      });
    }
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["workspace-summary"] }),
      queryClient.invalidateQueries({ queryKey: ["academic-hierarchy"] }),
      queryClient.invalidateQueries({ queryKey: ["academic-groups"] }),
      queryClient.invalidateQueries({ queryKey: ["academic-group"] }),
      queryClient.invalidateQueries({ queryKey: ["subjects"] }),
    ]);
  };

  const orderedGroupsRef = useRef<AcademicGroup[]>(groups);
  orderedGroupsRef.current = groups;
  const getOrderedRows = useCallback(() => orderedGroupsRef.current, []);

  useEffect(() => {
    if (groups.length > 0) {
      basketStore.syncFresh(groups);
    }
  }, [basketStore, groups]);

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
      columnHelper.accessor("active_student_count", {
        header: "Active students",
        cell: (info) => {
          const count = info.getValue();
          const isClosedWithRemainder =
            info.row.original.lifecycle_state === "CLOSED" && count > 0;
          return (
            <span
              className={`tabular-nums ${
                isClosedWithRemainder
                  ? "font-semibold text-status-amber-text"
                  : "text-ink-body"
              }`}
            >
              {count}
            </span>
          );
        },
      }),
      columnHelper.accessor("lifecycle_state", {
        header: "Lifecycle",
        cell: (info) => {
          const state = info.getValue();
          const hasClosedRemainder =
            state === "CLOSED" && info.row.original.active_student_count > 0;
          return (
            <div className="flex flex-wrap items-center gap-1.5">
              <span
                className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${LIFECYCLE_BADGE_CLASSES[state]}`}
              >
                {state}
              </span>
              {hasClosedRemainder ? (
                <span className="inline-flex items-center gap-1 rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-medium text-status-amber-text">
                  <AlertTriangle
                    className="h-3 w-3 shrink-0"
                    aria-hidden="true"
                  />
                  <span>Active students remain</span>
                </span>
              ) : null}
            </div>
          );
        },
      }),
    ];

    if (canManage) {
      baseCols.push(
        columnHelper.display({
          id: "basket",
          header: "Basket & actions",
          cell: (info) => (
            <div className="flex items-center gap-2">
              <GroupBasketCell
                group={info.row.original}
                store={basketStore}
                getOrderedRows={getOrderedRows}
              />
              <button
                type="button"
                aria-label={`Edit ${info.row.original.label}`}
                onClick={() => setEditingGroup(info.row.original)}
                className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
              >
                Edit
              </button>
            </div>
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
    <div className="space-y-2 pb-32 md:space-y-6 md:pb-20 lg:pb-0">
      <header className="flex flex-wrap items-center justify-between gap-1.5 border-b border-border-hairline pb-2 md:gap-4 md:pb-4">
        <h1 className="text-lg font-semibold tracking-tight text-ink-strong md:text-2xl">
          {pageTitle}
        </h1>

        {canManage ? (
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={!hierarchyQuery.data}
              onClick={() => setHierarchyModalOpen(true)}
              className="inline-flex h-8 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50 md:h-10 md:gap-2 md:px-4 md:text-sm"
            >
              <SlidersHorizontal
                className="h-3.5 w-3.5 md:h-4 md:w-4"
                aria-hidden="true"
              />
              <span>Configure hierarchy</span>
            </button>

            <button
              type="button"
              disabled={!hierarchyQuery.data}
              onClick={() => setCreateGroupOpen(true)}
              className="inline-flex h-8 items-center gap-1.5 rounded-sm bg-primary px-2.5 text-xs font-medium text-surface hover:bg-primary-hover disabled:opacity-50 md:h-10 md:gap-2 md:px-4 md:text-sm"
            >
              <Plus className="h-3.5 w-3.5 md:h-4 md:w-4" aria-hidden="true" />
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
          <div className="min-w-0 flex-1 space-y-2 md:space-y-4">
            {hierarchyQuery.data ? (
              <PrefixFilterBar
                levels={hierarchyQuery.data.levels}
                tierOptions={tierOptionsQuery.data?.levels ?? []}
                selectedTiers={selectedTiers}
                onTierChange={handleTierChange}
                lifecycle={lifecycle}
                onLifecycleChange={setLifecycle}
                searchQuery={searchQuery}
                onSearchQueryChange={setSearchQuery}
                totalResults={groupsQuery.isPending ? undefined : totalCount}
                isLoading={groupsQuery.isPending}
                noticeMessage={compatNotice}
                onDismissNotice={() => setCompatNotice(null)}
                canManage={canManage}
                roleAdaptive={true}
                unfilteredTotalCount={unfilteredTotalCount}
                actions={
                  canManage ? (
                    <>
                      <Link
                        to={importPrefixHref}
                        className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      >
                        Import into this prefix
                      </Link>
                      <button
                        type="button"
                        disabled={!hierarchyQuery.data}
                        onClick={() => setCreateGroupOpen(true)}
                        className="inline-flex h-9 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
                      >
                        Create in this prefix
                      </button>
                    </>
                  ) : undefined
                }
              />
            ) : null}

            <section
              aria-label="Academic groups results"
              className="rounded-md border border-border-hairline bg-surface"
            >
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline px-3 py-1.5 md:gap-3 md:px-4 md:py-3">
                <p className="text-sm font-medium tabular-nums text-ink-strong">
                  {groupsQuery.isPending ? (
                    "Loading academic groups..."
                  ) : (
                    <>
                      <span>
                        {totalCount} {totalCount === 1 ? "group" : "groups"}
                      </span>
                      {canManage ? (
                        <span className="ml-2 hidden text-xs font-normal text-ink-muted md:inline">
                          {isPaginated
                            ? `Showing ${rangeStart}–${rangeEnd} (${alreadyInBasketCount} on this page in basket)`
                            : `${groups.length} matching (${alreadyInBasketCount} already in basket)`}
                        </span>
                      ) : isPaginated ? (
                        <span className="ml-2 hidden text-xs font-normal text-ink-muted md:inline">
                          Showing {rangeStart}–{rangeEnd}
                        </span>
                      ) : null}
                    </>
                  )}
                </p>

                <div className="flex flex-wrap items-center gap-2">
                  <label className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted">
                    <input
                      type="checkbox"
                      checked={hasActiveStudents === true}
                      onChange={(event) =>
                        updateUrlFilters({
                          hasActiveStudents: event.target.checked ? true : null,
                        })
                      }
                      className="h-3.5 w-3.5 accent-primary"
                    />
                    <span>Has active students</span>
                  </label>

                  <fieldset
                    aria-label="Row density"
                    className="hidden rounded-sm border border-border-control bg-surface-muted p-0.5 md:inline-flex"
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
                    <>
                      {alreadyInBasketCount === 0 ? (
                        <button
                          type="button"
                          disabled={basketSyncing}
                          onClick={() => void addAllMatching()}
                          className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50 md:h-8 md:px-3"
                        >
                          {basketSyncing ? "Adding all..." : "Add all matching"}
                        </button>
                      ) : isPaginated ? (
                        <button
                          type="button"
                          disabled={basketSyncing}
                          onClick={() => void addAllMatching()}
                          className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50 md:h-8 md:px-3"
                        >
                          {basketSyncing
                            ? "Adding all..."
                            : `Add all ${totalCount} matching`}
                        </button>
                      ) : (
                        <button
                          type="button"
                          disabled={remainingCount === 0}
                          onClick={() => basketStore.addAll(remainingGroups)}
                          className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50 md:h-8 md:px-3"
                        >
                          Add remaining {remainingCount} to basket
                        </button>
                      )}
                      {alreadyInBasketCount > 0 || basketItems.length > 0 ? (
                        <button
                          type="button"
                          disabled={basketSyncing}
                          onClick={() => void replaceBasketWithMatching()}
                          className="hidden h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50 md:inline-flex"
                        >
                          Replace basket with {totalCount}
                        </button>
                      ) : null}
                    </>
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
                                className={`px-2.5 py-1.5 font-semibold sm:px-4 md:py-2.5 ${
                                  header.column.id === "window"
                                    ? "hidden sm:table-cell"
                                    : ""
                                }`}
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
                                  className={`px-2.5 align-middle sm:px-4 ${
                                    cell.column.id === "window"
                                      ? "hidden sm:table-cell"
                                      : ""
                                  } ${density === "compact" ? "py-1.5" : "py-3"}`}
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

              {!groupsQuery.isPending &&
              groups.length > 0 &&
              (totalCount > ACADEMIC_GROUPS_PAGE_SIZE || offset > 0) ? (
                <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border-hairline px-3 py-2.5 md:px-4 md:py-3">
                  <p className="text-xs text-ink-muted tabular-nums">
                    Showing {rangeStart}–{rangeEnd} of {totalCount} groups (Page{" "}
                    {currentPage} of {totalPages})
                  </p>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={!canGoPrev || groupsQuery.isFetching}
                      onClick={() => {
                        updateUrlFilters({
                          offset: Math.max(
                            0,
                            offset - ACADEMIC_GROUPS_PAGE_SIZE,
                          ),
                        });
                        if (scrollParentRef.current) {
                          scrollParentRef.current.scrollTop = 0;
                        }
                      }}
                      className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                    >
                      <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
                      <span>Previous</span>
                    </button>
                    <button
                      type="button"
                      disabled={!canGoNext || groupsQuery.isFetching}
                      onClick={() => {
                        updateUrlFilters({
                          offset: offset + ACADEMIC_GROUPS_PAGE_SIZE,
                        });
                        if (scrollParentRef.current) {
                          scrollParentRef.current.scrollTop = 0;
                        }
                      }}
                      className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                    >
                      <span>Next</span>
                      <ChevronRight
                        className="h-3.5 w-3.5"
                        aria-hidden="true"
                      />
                    </button>
                  </div>
                </div>
              ) : null}
            </section>
          </div>

          {canManage ? (
            <SelectionBasket
              items={basketItems}
              intakeTierKey={
                hierarchyQuery.data?.levels.find(
                  (l) => l.tier_role === "INTAKE",
                )?.key
              }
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
          tierOptions={tierOptionsQuery.data?.levels ?? []}
          selectedTiers={selectedTiers}
          businessToday={businessToday}
          onClose={() => setCreateGroupOpen(false)}
          onSuccess={invalidateAcademicQueries}
        />
      ) : null}

      {editingGroup && canManage ? (
        <EditGroupDialog
          group={editingGroup}
          businessToday={businessToday}
          onClose={() => setEditingGroup(null)}
          onSuccess={async (updated) => {
            basketStore.syncFresh([updated]);
            await invalidateAcademicQueries();
          }}
        />
      ) : null}
    </div>
  );
}
