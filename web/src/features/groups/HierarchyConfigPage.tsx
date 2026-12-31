import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowLeft, ArrowUp, Plus, X } from "lucide-react";
import { type FormEvent, useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicHierarchyLevelInput,
  type AcademicHierarchyResponse,
  type AcademicTierRole,
  ApiRequestError,
  apiClient,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { Button } from "@/components/ui/button";
import { queryKeys } from "@/lib/queryKeys";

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
      { key: "batch", label: "Batch", is_required: true, tier_role: "INTAKE" },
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
      { key: "batch", label: "Batch", is_required: true, tier_role: "INTAKE" },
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
      { key: "batch", label: "Batch", is_required: true, tier_role: "INTAKE" },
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

function defaultTierRole(
  key: string,
  tierRole?: AcademicTierRole,
): AcademicTierRole {
  if (tierRole) {
    return tierRole;
  }
  return key.trim().toLowerCase() === "batch" ? "INTAKE" : "STRUCTURAL";
}

function toEditableRows(
  hierarchy: AcademicHierarchyResponse,
): EditableHierarchyRow[] {
  return [...hierarchy.levels]
    .sort((a, b) => a.position - b.position)
    .map((lvl, idx) => ({
      clientId: lvl.id,
      position: idx + 1,
      key: lvl.key,
      label: lvl.label,
      is_required: lvl.is_required,
      tier_role: defaultTierRole(lvl.key, lvl.tier_role),
      inUseCount: lvl.in_use_count ?? 0,
    }));
}

/** Full-page route to configure institutional academic hierarchy tiers and day-0 presets. */
export function HierarchyConfigPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [rows, setRows] = useState<EditableHierarchyRow[]>([]);
  const [initialized, setInitialized] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const hierarchyQuery = useQuery({
    queryKey: queryKeys.academicHierarchy(),
    queryFn: async ({ signal }): Promise<AcademicHierarchyResponse> => {
      const res = await apiClient.GET("/api/v1/academic-hierarchy", { signal });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic hierarchy.",
        );
      }
      return res.data;
    },
  });

  useEffect(() => {
    if (hierarchyQuery.data && !initialized) {
      setRows(toEditableRows(hierarchyQuery.data));
      setInitialized(true);
    }
  }, [hierarchyQuery.data, initialized]);

  const saveHierarchyMutation = useMutation({
    mutationFn: async (levels: AcademicHierarchyLevelInput[]) => {
      const res = await apiClient.PUT("/api/v1/academic-hierarchy", {
        body: { levels },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update academic hierarchy.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      toast.success("Academic hierarchy saved.");
      await queryClient.invalidateQueries({
        queryKey: queryKeys.academicHierarchy(),
      });
      await queryClient.invalidateQueries({ queryKey: ["academic-groups"] });
      void navigate("/groups");
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update academic hierarchy.",
      );
    },
  });

  const locked = hierarchyQuery.data?.locked ?? false;
  const intakeCount = rows.filter((row) => row.tier_role === "INTAKE").length;
  const submitting = saveHierarchyMutation.isPending;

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
      const current = next[index];
      const swapped = next[target];
      if (!current || !swapped) {
        return prev;
      }
      next[index] = swapped;
      next[target] = current;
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

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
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

    saveHierarchyMutation.mutate(normalized);
  };

  return (
    <div className="mx-auto max-w-4xl space-y-6 p-6">
      <div className="space-y-2 border-b border-border-hairline pb-4">
        <Link
          to="/groups"
          className="inline-flex items-center gap-1.5 text-sm font-medium text-ink-muted hover:text-ink-strong"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to groups</span>
        </Link>
        <h1 className="page-title text-2xl sm:text-3xl">
          Configure academic hierarchy
        </h1>
        <p className="text-sm text-ink-muted">
          Define institutional hierarchy tiers, order display positions, and
          assign Intake or Term roles.
        </p>
      </div>

      {hierarchyQuery.isPending ? (
        <div className="rounded-md border border-border-hairline bg-surface p-6 text-sm text-ink-muted">
          Loading academic hierarchy...
        </div>
      ) : hierarchyQuery.isError ? (
        <AlertBanner
          variant="error"
          message={
            hierarchyQuery.error instanceof Error
              ? hierarchyQuery.error.message
              : "Unable to load academic hierarchy."
          }
        />
      ) : (
        <div className="space-y-4 rounded-md border border-border-hairline bg-surface p-6">
          {locked ? (
            <AlertBanner
              variant="info"
              message="Academic groups exist. You can add optional tiers, relax required tiers, reorder display positions, or set the Term tier. Removing used keys or tightening tiers with empty values is blocked."
            />
          ) : (
            <div className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-3">
              <p className="text-xs font-medium text-ink-strong">
                Day-0 presets
              </p>
              <div className="flex flex-wrap gap-2">
                {HIERARCHY_PRESETS.map((preset) => (
                  <Button
                    key={preset.id}
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => applyPreset(preset)}
                  >
                    {preset.name}
                  </Button>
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
                        onChange={(event) => {
                          const matched = TIER_ROLE_OPTIONS.find(
                            (opt) => opt.value === event.target.value,
                          );
                          if (matched) {
                            updateRow(idx, { tier_role: matched.value });
                          }
                        }}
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
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        disabled={idx === 0}
                        onClick={() => moveRow(idx, -1)}
                        aria-label={`Move ${row.label || row.key} up`}
                        className="h-8 w-8"
                      >
                        <ArrowUp className="h-3.5 w-3.5" aria-hidden="true" />
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        disabled={idx === rows.length - 1}
                        onClick={() => moveRow(idx, 1)}
                        aria-label={`Move ${row.label || row.key} down`}
                        className="h-8 w-8"
                      >
                        <ArrowDown className="h-3.5 w-3.5" aria-hidden="true" />
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        disabled={isSoleIntake || row.inUseCount > 0}
                        onClick={() => removeRow(idx)}
                        aria-label={`Remove ${row.label || row.key}`}
                        className="h-8 w-8 text-status-red-text hover:bg-status-red-soft"
                      >
                        <X className="h-3.5 w-3.5" aria-hidden="true" />
                      </Button>
                    </div>
                  </div>
                );
              })}
            </div>

            <Button type="button" variant="outline" onClick={addRow}>
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Add tier level</span>
            </Button>

            <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
              <Button variant="outline" asChild disabled={submitting}>
                <Link to="/groups">Cancel</Link>
              </Button>
              <Button type="submit" disabled={submitting}>
                {submitting ? "Saving…" : "Save hierarchy"}
              </Button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
