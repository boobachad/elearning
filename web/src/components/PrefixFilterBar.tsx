import { Search, SlidersHorizontal, X } from "lucide-react";
import { type ReactNode, useMemo, useState } from "react";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { NONE_TIER_VALUE } from "@/lib/academicGroups";
import type {
  AcademicHierarchyLevel,
  GroupLifecycleFilter,
  TierLevelOptions,
} from "../api/client";
import { AlertBanner } from "./AlertBanner";

export type TierSelectionMap = Record<string, string>;

export interface PrefixFilterBarProps {
  levels: AcademicHierarchyLevel[];
  tierOptions: TierLevelOptions[];
  selectedTiers: TierSelectionMap;
  onTierChange: (nextTiers: TierSelectionMap, changedKey?: string) => void;
  lifecycle: GroupLifecycleFilter;
  onLifecycleChange: (nextLifecycle: GroupLifecycleFilter) => void;
  hasActiveStudents?: boolean;
  onHasActiveStudentsChange?: (next: boolean) => void;
  searchQuery: string;
  onSearchQueryChange: (nextQuery: string) => void;
  totalResults?: number | undefined;
  isLoading?: boolean;
  noticeMessage?: string | null;
  onDismissNotice?: () => void;
  canManage?: boolean;
  roleAdaptive?: boolean;
  unfilteredTotalCount?: number | undefined;
  compact?: boolean;
  actions?: ReactNode | undefined;
}

const LIFECYCLE_OPTIONS: ReadonlyArray<{
  value: GroupLifecycleFilter;
  label: string;
}> = [
  { value: "ALL", label: "All" },
  { value: "OPEN", label: "Open" },
  { value: "NOT_STARTED", label: "Not started" },
  { value: "CLOSED", label: "Closed" },
];

/** Prunes lower-tier selections (position > minPosition) that are incompatible with refreshed options. */
export function reconcileCompatibleTiers(
  levels: readonly AcademicHierarchyLevel[],
  tierOptions: readonly TierLevelOptions[],
  selectedTiers: TierSelectionMap,
  minPosition: number,
): { nextTiers: TierSelectionMap; clearedLabels: string[] } {
  const optionsByKey = new Map(tierOptions.map((opt) => [opt.key, opt]));
  const nextTiers: TierSelectionMap = { ...selectedTiers };
  const clearedLabels: string[] = [];

  for (const level of levels) {
    if (level.position <= minPosition) {
      continue;
    }
    const selected = nextTiers[level.key];
    if (!selected) {
      continue;
    }
    const opts = optionsByKey.get(level.key);
    if (!opts) {
      continue;
    }
    if (selected === NONE_TIER_VALUE) {
      if (level.is_required || !opts.has_none) {
        clearedLabels.push(level.label);
        nextTiers[level.key] = "";
      }
      continue;
    }
    const matchesValue = opts.values.some(
      (candidate) => candidate.toLowerCase() === selected.toLowerCase(),
    );
    if (!matchesValue) {
      nextTiers[level.key] = "";
      clearedLabels.push(level.label);
    }
  }

  const prunedTiers: TierSelectionMap = Object.fromEntries(
    Object.entries(nextTiers).filter(([, v]) => v !== ""),
  );
  return { nextTiers: prunedTiers, clearedLabels };
}

/** Faceted dynamic prefix combobox bar with lifecycle filter, chips, and zero-result recovery. */
export function PrefixFilterBar({
  levels,
  tierOptions,
  selectedTiers,
  onTierChange,
  lifecycle,
  onLifecycleChange,
  hasActiveStudents = false,
  onHasActiveStudentsChange,
  searchQuery,
  onSearchQueryChange,
  totalResults,
  isLoading = false,
  noticeMessage,
  onDismissNotice,
  canManage = true,
  roleAdaptive = false,
  unfilteredTotalCount,
  compact = false,
  actions,
}: PrefixFilterBarProps) {
  const [allTiersOpen, setAllTiersOpen] = useState(false);
  const [showUnusedTiers, setShowUnusedTiers] = useState(false);
  const [mobileFiltersOpen, setMobileFiltersOpen] = useState(false);

  const orderedLevels = useMemo(
    () => [...levels].sort((a, b) => a.position - b.position),
    [levels],
  );

  const optionsByKey = useMemo(
    () => new Map(tierOptions.map((opt) => [opt.key, opt])),
    [tierOptions],
  );

  const shouldCollapseComboboxGrid = Boolean(
    roleAdaptive &&
      !canManage &&
      unfilteredTotalCount !== undefined &&
      unfilteredTotalCount <= 8,
  );

  const unusedOptionalLevels = useMemo(() => {
    if (shouldCollapseComboboxGrid) {
      return [];
    }
    return orderedLevels.filter((lvl) => {
      if (lvl.is_required || selectedTiers[lvl.key]) {
        return false;
      }
      const opts = optionsByKey.get(lvl.key);
      if (!opts) {
        return false;
      }
      return opts.values.length === 0 && (opts.none_count ?? 0) === 0;
    });
  }, [optionsByKey, orderedLevels, selectedTiers, shouldCollapseComboboxGrid]);

  const unusedKeySet = useMemo(
    () => new Set(unusedOptionalLevels.map((lvl) => lvl.key)),
    [unusedOptionalLevels],
  );

  const visibleLevels = useMemo(() => {
    if (shouldCollapseComboboxGrid) {
      return [];
    }
    if (showUnusedTiers || unusedKeySet.size === 0) {
      return orderedLevels;
    }
    return orderedLevels.filter((lvl) => !unusedKeySet.has(lvl.key));
  }, [
    orderedLevels,
    shouldCollapseComboboxGrid,
    showUnusedTiers,
    unusedKeySet,
  ]);

  const inlineLevels = useMemo(
    () =>
      visibleLevels.length > 4 ? visibleLevels.slice(0, 4) : visibleLevels,
    [visibleLevels],
  );

  const extraLevels = useMemo(
    () => (visibleLevels.length > 4 ? visibleLevels.slice(4) : []),
    [visibleLevels],
  );

  const extraActiveCount = useMemo(
    () => extraLevels.filter((lvl) => Boolean(selectedTiers[lvl.key])).length,
    [extraLevels, selectedTiers],
  );

  const activeTierEntries = useMemo(
    () =>
      orderedLevels
        .filter((lvl) => Boolean(selectedTiers[lvl.key]))
        .map((lvl) => ({
          level: lvl,
          value: selectedTiers[lvl.key],
          displayValue:
            selectedTiers[lvl.key] === NONE_TIER_VALUE
              ? "(None)"
              : selectedTiers[lvl.key],
        })),
    [orderedLevels, selectedTiers],
  );

  const hasAnyActiveFilter =
    activeTierEntries.length > 0 ||
    lifecycle !== "ALL" ||
    searchQuery.trim() !== "" ||
    hasActiveStudents;

  const lowestActiveTier =
    activeTierEntries.length > 0
      ? activeTierEntries[activeTierEntries.length - 1]
      : null;

  const handleTierUpdate = (key: string, value: string) => {
    const next: TierSelectionMap =
      value === ""
        ? Object.fromEntries(
            Object.entries(selectedTiers).filter(([k]) => k !== key),
          )
        : { ...selectedTiers, [key]: value };
    onTierChange(next, key);
  };

  const handleClearAll = () => {
    onTierChange({});
    onLifecycleChange("ALL");
    onSearchQueryChange("");
    onHasActiveStudentsChange?.(false);
  };

  const hasNonDefaultFilter =
    activeTierEntries.length > 0 ||
    (lifecycle !== "ALL" && lifecycle !== "OPEN") ||
    searchQuery.trim() !== "" ||
    hasActiveStudents;

  const renderTierCombobox = (
    level: AcademicHierarchyLevel,
    idPrefix: string,
  ) => {
    const levelOpts = optionsByKey.get(level.key);
    const currentValue = selectedTiers[level.key] ?? "";

    const comboboxOptions: ComboboxOption[] = [{ value: "", label: "Any" }];
    if (!level.is_required) {
      const noneCount = levelOpts?.none_count;
      comboboxOptions.push({
        value: NONE_TIER_VALUE,
        label: "(None)",
        hint: noneCount !== undefined ? String(noneCount) : undefined,
      });
    }

    const distinctValues = levelOpts?.values ?? [];
    for (const val of distinctValues) {
      const count = levelOpts?.value_counts?.[val];
      comboboxOptions.push({
        value: val,
        label: val,
        hint: count !== undefined ? String(count) : undefined,
      });
    }

    if (
      currentValue &&
      currentValue !== NONE_TIER_VALUE &&
      !distinctValues.some(
        (v) => v.toLowerCase() === currentValue.toLowerCase(),
      )
    ) {
      comboboxOptions.push({
        value: currentValue,
        label: currentValue,
      });
    }

    return (
      <Combobox
        key={`${idPrefix}-${level.key}`}
        id={`${idPrefix}-${level.key}`}
        label={level.label}
        value={currentValue}
        options={comboboxOptions}
        placeholder="Any"
        onChange={(val) => handleTierUpdate(level.key, val)}
      />
    );
  };

  const activeFilterCount =
    activeTierEntries.length +
    (lifecycle !== "ALL" ? 1 : 0) +
    (searchQuery.trim() !== "" ? 1 : 0) +
    (hasActiveStudents === true ? 1 : 0);

  return (
    <section
      aria-label="Filter academic groups"
      className={
        compact
          ? "space-y-3 rounded-md border border-border-hairline bg-surface p-3"
          : "space-y-1.5 rounded-md border border-border-hairline bg-surface p-2 md:space-y-4 md:p-4"
      }
    >
      {!compact ? (
        <div className="flex items-center justify-between gap-2 md:hidden">
          <button
            type="button"
            aria-expanded={mobileFiltersOpen}
            onClick={() => setMobileFiltersOpen(true)}
            className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 items-center gap-2 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            <SlidersHorizontal
              className="h-3.5 w-3.5 text-ink-muted"
              aria-hidden="true"
            />
            <span>Filters ({activeFilterCount})</span>
          </button>

          {hasAnyActiveFilter ? (
            <button
              type="button"
              onClick={handleClearAll}
              className="btn-tactile inline-flex h-7 pointer-coarse:min-h-11 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Clear all
            </button>
          ) : null}
        </div>
      ) : null}

      <div className={compact ? "space-y-4" : "hidden space-y-4 md:block"}>
        {inlineLevels.length > 0 ? (
          <div className="flex flex-wrap items-end gap-4">
            <div className="grid min-w-0 flex-1 grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
              {inlineLevels.map((level) =>
                renderTierCombobox(level, "tier-filter"),
              )}
            </div>

            {extraLevels.length > 0 ? (
              <button
                type="button"
                onClick={() => setAllTiersOpen(true)}
                className="inline-flex h-9 shrink-0 items-center gap-2 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                <SlidersHorizontal
                  className="h-4 w-4 text-ink-muted"
                  aria-hidden="true"
                />
                <span>All tiers ({visibleLevels.length})</span>
                {extraActiveCount > 0 ? (
                  <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-pill bg-primary px-1.5 text-xs font-semibold tabular-nums text-surface">
                    {extraActiveCount}
                  </span>
                ) : null}
              </button>
            ) : null}
          </div>
        ) : null}

        {unusedOptionalLevels.length > 0 ? (
          <div>
            <button
              type="button"
              aria-expanded={showUnusedTiers}
              onClick={() => setShowUnusedTiers((prev) => !prev)}
              className="text-xs font-medium text-ink-muted hover:text-ink-strong hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              {showUnusedTiers
                ? `Hide unused tiers (${unusedOptionalLevels.length})`
                : `Unused for this selection (${unusedOptionalLevels.length})`}
            </button>
          </div>
        ) : null}

        {!compact ? (
          <div
            className={`flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between ${
              visibleLevels.length > 0
                ? "border-t border-border-hairline pt-4"
                : ""
            }`.trim()}
          >
            <div className="flex flex-wrap items-end gap-4">
              <div className="shrink-0 space-y-1.5">
                <span className="block text-sm font-medium text-ink-strong">
                  Lifecycle
                </span>
                <fieldset
                  aria-label="Lifecycle"
                  className="inline-flex h-9 flex-wrap items-center gap-0.5 rounded-sm border border-border-hairline bg-surface-muted p-0.5"
                >
                  <legend className="sr-only">Lifecycle</legend>
                  {LIFECYCLE_OPTIONS.map((option) => {
                    const active = lifecycle === option.value;
                    return (
                      <button
                        key={option.value}
                        type="button"
                        aria-pressed={active}
                        onClick={() => onLifecycleChange(option.value)}
                        className={`inline-flex h-full items-center whitespace-nowrap rounded-xs px-2.5 text-xs font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${
                          active
                            ? "border border-border-hairline bg-surface text-ink-strong shadow-control"
                            : "border border-transparent text-ink-muted hover:text-ink-strong"
                        }`}
                      >
                        {option.label}
                      </button>
                    );
                  })}
                </fieldset>
              </div>

              {onHasActiveStudentsChange ? (
                <label className="inline-flex h-9 cursor-pointer items-center gap-2 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted">
                  <input
                    type="checkbox"
                    checked={hasActiveStudents === true}
                    onChange={(event) =>
                      onHasActiveStudentsChange(event.target.checked)
                    }
                    className="h-4 w-4 accent-primary"
                  />
                  <span>Has active students</span>
                </label>
              ) : null}
            </div>

            <div className="flex w-full min-w-0 flex-wrap items-end gap-2 lg:w-auto lg:flex-nowrap">
              <div className="min-w-0 flex-1 space-y-1.5 lg:w-64 lg:flex-initial">
                <label
                  htmlFor="groups-search"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Search groups
                </label>
                <div className="relative">
                  <Search
                    className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
                    aria-hidden="true"
                  />
                  <input
                    id="groups-search"
                    type="search"
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    value={searchQuery}
                    onChange={(event) =>
                      onSearchQueryChange(event.target.value)
                    }
                    placeholder="Search tier path or ID"
                    className="h-9 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  />
                </div>
              </div>
              {!hasAnyActiveFilter && actions ? (
                <div className="hidden shrink-0 md:flex md:items-center">
                  {actions}
                </div>
              ) : null}
            </div>
          </div>
        ) : null}
      </div>

      {hasAnyActiveFilter ? (
        <div
          className={`flex-wrap items-center justify-between gap-2 border-t border-border-hairline pt-3 ${
            mobileFiltersOpen || (!compact && actions && totalResults === 0)
              ? "flex"
              : "hidden md:flex"
          }`}
        >
          <div className="flex flex-wrap items-center gap-2">
            {activeTierEntries.map(({ level, displayValue }) => (
              <span
                key={level.key}
                className="inline-flex h-8 items-center gap-1.5 rounded-sm border border-border-hairline bg-surface-tint px-2.5 text-xs font-medium text-ink-strong"
              >
                <span>
                  {level.label}: {displayValue}
                </span>
                <button
                  type="button"
                  aria-label={`Remove ${level.label}: ${displayValue}`}
                  onClick={() => handleTierUpdate(level.key, "")}
                  className="inline-flex h-4 w-4 items-center justify-center rounded-xs text-ink-muted hover:bg-primary-soft hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                >
                  <X className="h-3 w-3" aria-hidden="true" />
                </button>
              </span>
            ))}

            {hasNonDefaultFilter ? (
              <button
                type="button"
                onClick={handleClearAll}
                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                Clear all
              </button>
            ) : null}
          </div>

          {!compact && actions ? (
            <div className="flex flex-wrap items-center gap-2">{actions}</div>
          ) : null}
        </div>
      ) : null}

      {noticeMessage ? (
        <AlertBanner
          variant="info"
          message={noticeMessage}
          action={
            onDismissNotice ? (
              <button
                type="button"
                onClick={onDismissNotice}
                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                Dismiss
              </button>
            ) : undefined
          }
        />
      ) : null}

      {totalResults === 0 && !isLoading && hasNonDefaultFilter ? (
        <AlertBanner
          variant="warning"
          message="No academic groups match the current filters."
          action={
            <div className="flex flex-wrap items-center gap-2">
              {lowestActiveTier ? (
                <button
                  type="button"
                  onClick={() =>
                    handleTierUpdate(lowestActiveTier.level.key, "")
                  }
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Remove {lowestActiveTier.level.label} filter
                </button>
              ) : null}
              <button
                type="button"
                onClick={handleClearAll}
                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                Clear all filters
              </button>
            </div>
          }
        />
      ) : null}

      {!compact ? (
        <Sheet open={mobileFiltersOpen} onOpenChange={setMobileFiltersOpen}>
          <SheetContent
            side="bottom"
            aria-label="Filter academic groups"
            className="gap-0 p-0 md:hidden"
          >
            <SheetHeader>
              <SheetTitle>Filters</SheetTitle>
              <SheetDescription>
                Narrow academic groups by hierarchy tier, lifecycle, or search.
              </SheetDescription>
            </SheetHeader>
            <div className="space-y-4 overflow-y-auto px-5 py-4">
              {inlineLevels.length > 0 ? (
                <div className="grid grid-cols-1 gap-4">
                  {inlineLevels.map((level) =>
                    renderTierCombobox(level, "mobile-tier-filter"),
                  )}
                </div>
              ) : null}

              {extraLevels.length > 0 ? (
                <button
                  type="button"
                  onClick={() => {
                    setMobileFiltersOpen(false);
                    setAllTiersOpen(true);
                  }}
                  className="btn-tactile inline-flex h-9 pointer-coarse:min-h-11 w-full items-center justify-center gap-2 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                >
                  <SlidersHorizontal
                    className="h-4 w-4 text-ink-muted"
                    aria-hidden="true"
                  />
                  <span>All tiers ({visibleLevels.length})</span>
                  {extraActiveCount > 0 ? (
                    <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-pill bg-primary px-1.5 text-xs font-semibold tabular-nums text-surface">
                      {extraActiveCount}
                    </span>
                  ) : null}
                </button>
              ) : null}

              <div className="space-y-1.5">
                <span className="block text-sm font-medium text-ink-strong">
                  Lifecycle
                </span>
                <fieldset
                  aria-label="Mobile lifecycle filter"
                  className="inline-flex w-full flex-wrap items-center gap-1 rounded-sm border border-border-hairline bg-surface-muted p-1"
                >
                  <legend className="sr-only">Lifecycle</legend>
                  {LIFECYCLE_OPTIONS.map((option) => {
                    const active = lifecycle === option.value;
                    return (
                      <button
                        key={option.value}
                        type="button"
                        aria-pressed={active}
                        onClick={() => onLifecycleChange(option.value)}
                        className={`inline-flex min-h-9 pointer-coarse:min-h-11 flex-1 items-center justify-center whitespace-nowrap rounded-xs px-2.5 text-xs font-medium transition-colors duration-150 ${
                          active
                            ? "border border-border-hairline bg-surface text-ink-strong shadow-control"
                            : "border border-transparent text-ink-muted hover:text-ink-strong"
                        }`}
                      >
                        {option.label}
                      </button>
                    );
                  })}
                </fieldset>
              </div>

              <div className="space-y-1.5">
                <label
                  htmlFor="mobile-groups-search"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Search groups
                </label>
                <div className="relative">
                  <Search
                    className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
                    aria-hidden="true"
                  />
                  <input
                    id="mobile-groups-search"
                    type="search"
                    value={searchQuery}
                    onChange={(event) =>
                      onSearchQueryChange(event.target.value)
                    }
                    placeholder="Filter by name or code…"
                    className="h-9 pointer-coarse:min-h-11 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  />
                </div>
              </div>

              {onHasActiveStudentsChange ? (
                <label className="inline-flex min-h-11 cursor-pointer items-center gap-2 text-sm text-ink-strong">
                  <input
                    type="checkbox"
                    checked={Boolean(hasActiveStudents)}
                    onChange={(event) =>
                      onHasActiveStudentsChange(event.target.checked)
                    }
                    className="h-4 w-4 rounded-xs border-border-control text-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  />
                  <span>Has active students</span>
                </label>
              ) : null}
            </div>
            <div className="flex items-center justify-between gap-2 border-t border-border-hairline px-5 py-3 pb-safe">
              <button
                type="button"
                onClick={handleClearAll}
                className="btn-tactile inline-flex h-9 pointer-coarse:min-h-11 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                Clear filters
              </button>
              <button
                type="button"
                onClick={() => setMobileFiltersOpen(false)}
                className="btn-tactile inline-flex h-9 pointer-coarse:min-h-11 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
              >
                Done
              </button>
            </div>
          </SheetContent>
        </Sheet>
      ) : null}

      <Dialog
        open={allTiersOpen && extraLevels.length > 0}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            setAllTiersOpen(false);
          }
        }}
      >
        <DialogContent
          showCloseButton={false}
          aria-label={`All tiers (${visibleLevels.length})`}
          className="sm:max-w-xl text-ink-body"
        >
          <DialogTitle className="sr-only">
            {`All tiers (${visibleLevels.length})`}
          </DialogTitle>
          <DialogDescription className="sr-only">
            Filter academic groups across all hierarchy tiers
          </DialogDescription>
          <div className="space-y-4">
            <div className="flex items-center justify-between border-b border-border-hairline pb-3">
              <h2 className="text-lg font-semibold text-ink-strong">
                All hierarchy tiers ({visibleLevels.length})
              </h2>
              <button
                type="button"
                onClick={() => setAllTiersOpen(false)}
                aria-label="Close all tiers dialog"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </button>
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              {visibleLevels.map((level) =>
                renderTierCombobox(level, "all-tiers-filter"),
              )}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border-hairline pt-4">
              <button
                type="button"
                onClick={handleClearAll}
                className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                Clear filters
              </button>
              <button
                type="button"
                onClick={() => setAllTiersOpen(false)}
                className="inline-flex h-9 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
              >
                Done
              </button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </section>
  );
}
