import { useMutation } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  type AcademicHierarchyResponse,
  ApiRequestError,
  apiClient,
  type TierLevelOptions,
  type TierValueMap,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import type { TierSelectionMap } from "@/components/PrefixFilterBar";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { NONE_TIER_VALUE } from "@/lib/academicGroups";
import { pluralize } from "@/lib/format";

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

/** Native modal dialog for single cohort creation and matrix batch generation. */
export function CreateGroupDialog({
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
  businessToday?: string | undefined;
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
  const [effectiveFromOverride, setEffectiveFromOverride] = useState<
    string | null
  >(null);
  const [effectiveTo, setEffectiveTo] = useState("");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const effectiveFrom = effectiveFromOverride ?? businessToday ?? "";

  const createSingleMutation = useMutation({
    mutationFn: async (params: {
      tiers: TierValueMap;
      effectiveFrom: string;
      effectiveTo: string | null;
    }) => {
      const res = await apiClient.POST("/api/v1/academic-groups", {
        body: {
          tiers: params.tiers,
          effective_from: params.effectiveFrom,
          effective_to: params.effectiveTo,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create academic group.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(`Created ${data.label}.`);
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create academic group.",
      );
    },
  });

  const batchCreateMutation = useMutation({
    mutationFn: async (params: {
      fixedTiers: TierValueMap;
      varyingTiers: Record<string, string[]>;
      effectiveFrom: string;
      effectiveTo: string | null;
    }) => {
      const res = await apiClient.POST("/api/v1/academic-groups/batch-create", {
        body: {
          fixed_tiers: params.fixedTiers,
          varying_tiers: params.varyingTiers,
          effective_from: params.effectiveFrom,
          effective_to: params.effectiveTo,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to generate academic groups.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(
        `Created ${data.created.length} ${pluralize(data.created.length, "group")} (${data.existing.length} already existed).`,
      );
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to generate academic groups.",
      );
    },
  });

  const submitting =
    createSingleMutation.isPending || batchCreateMutation.isPending;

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

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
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

      createSingleMutation.mutate({
        tiers: payloadTiers,
        effectiveFrom,
        effectiveTo: effectiveTo ? effectiveTo : null,
      });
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

    batchCreateMutation.mutate({
      fixedTiers,
      varyingTiers,
      effectiveFrom,
      effectiveTo: effectiveTo ? effectiveTo : null,
    });
  };

  return (
    <Dialog
      open={true}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) {
          onClose();
        }
      }}
    >
      <DialogContent
        showCloseButton={false}
        onInteractOutside={(event) => {
          const isDirty =
            submitting ||
            Object.values(tierValues).some((v) => v.trim() !== "") ||
            Object.values(varyingTexts).some((v) => v.trim() !== "") ||
            effectiveFromOverride !== null ||
            effectiveTo.trim() !== "";
          if (isDirty) {
            event.preventDefault();
          }
        }}
        aria-labelledby="create-group-title"
        className="m-auto max-h-dvh w-full sm:max-w-2xl overflow-y-auto rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogTitle className="sr-only">Create academic group</DialogTitle>
        <DialogDescription className="sr-only">
          Create a new academic cohort in the institutional hierarchy.
        </DialogDescription>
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
                            onKeyDown={(event) => {
                              if (
                                (event.metaKey || event.ctrlKey) &&
                                event.key === "Enter" &&
                                !event.nativeEvent.isComposing &&
                                event.keyCode !== 229
                              ) {
                                event.preventDefault();
                                event.currentTarget.form?.requestSubmit();
                              }
                            }}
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
                    setEffectiveFromOverride(event.target.value);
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
                disabled={submitting}
                aria-disabled={isOverBatchLimit || undefined}
                className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface tabular-nums hover:bg-primary-hover disabled:opacity-60"
              >
                {submitting
                  ? mode === "single"
                    ? "Saving…"
                    : "Generating…"
                  : mode === "single"
                    ? "Save group"
                    : totalCombinations > 0
                      ? `Generate ${totalCombinations} ${totalCombinations === 1 ? "group" : "groups"}`
                      : "Generate groups"}
              </button>
            </div>
          </form>
        </div>
      </DialogContent>
    </Dialog>
  );
}
