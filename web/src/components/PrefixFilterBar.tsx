import { Search, X } from "lucide-react";
import { useMemo } from "react";
import {
  type AcademicHierarchyLevel,
  type GroupLifecycleFilter,
  NONE_TIER_VALUE,
  type TierLevelOptions,
} from "../api/client";
import { AlertBanner } from "./AlertBanner";
import { Combobox, type ComboboxOption } from "./Combobox";

export type TierSelectionMap = Record<string, string>;

export interface PrefixFilterBarProps {
  levels: AcademicHierarchyLevel[];
  tierOptions: TierLevelOptions[];
  selectedTiers: TierSelectionMap;
  onTierChange: (nextTiers: TierSelectionMap, changedKey?: string) => void;
  lifecycle: GroupLifecycleFilter;
  onLifecycleChange: (nextLifecycle: GroupLifecycleFilter) => void;
  searchQuery: string;
  onSearchQueryChange: (nextQuery: string) => void;
  totalResults?: number;
  isLoading?: boolean;
  noticeMessage?: string | null;
  onDismissNotice?: () => void;
}

const LIFECYCLE_OPTIONS: ReadonlyArray<{
  value: GroupLifecycleFilter;
  label: string;
}> = [
  { value: "ALL", label: "All" },
  { value: "OPEN", label: "OPEN" },
  { value: "NOT_STARTED", label: "NOT_STARTED" },
  { value: "CLOSED", label: "CLOSED" },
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
        delete nextTiers[level.key];
        clearedLabels.push(level.label);
      }
      continue;
    }
    const matchesValue = opts.values.some(
      (candidate) => candidate.toLowerCase() === selected.toLowerCase(),
    );
    if (!matchesValue) {
      delete nextTiers[level.key];
      clearedLabels.push(level.label);
    }
  }

  return { nextTiers, clearedLabels };
}

/** Faceted dynamic prefix combobox bar with lifecycle filter, chips, and zero-result recovery. */
export function PrefixFilterBar({
  levels,
  tierOptions,
  selectedTiers,
  onTierChange,
  lifecycle,
  onLifecycleChange,
  searchQuery,
  onSearchQueryChange,
  totalResults,
  isLoading = false,
  noticeMessage,
  onDismissNotice,
}: PrefixFilterBarProps) {
  const orderedLevels = useMemo(
    () => [...levels].sort((a, b) => a.position - b.position),
    [levels],
  );

  const optionsByKey = useMemo(
    () => new Map(tierOptions.map((opt) => [opt.key, opt])),
    [tierOptions],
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
    searchQuery.trim() !== "";

  const lowestActiveTier =
    activeTierEntries.length > 0
      ? activeTierEntries[activeTierEntries.length - 1]
      : null;

  const handleTierUpdate = (key: string, value: string) => {
    const next: TierSelectionMap = { ...selectedTiers };
    if (value === "") {
      delete next[key];
    } else {
      next[key] = value;
    }
    onTierChange(next, key);
  };

  const handleClearAll = () => {
    onTierChange({});
    onLifecycleChange("ALL");
    onSearchQueryChange("");
  };

  const hasAnyFilterApplied =
    hasAnyActiveFilter || lifecycle !== "ALL" || searchQuery.trim() !== "";

  return (
    <section
      aria-label="Filter academic groups"
      className="space-y-4 rounded-md border border-border-hairline bg-surface p-4"
    >
      {orderedLevels.length > 0 ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {orderedLevels.map((level) => {
            const levelOpts = optionsByKey.get(level.key);
            const currentValue = selectedTiers[level.key] ?? "";

            const comboboxOptions: ComboboxOption[] = [
              { value: "", label: "Any" },
            ];
            if (!level.is_required) {
              comboboxOptions.push({
                value: NONE_TIER_VALUE,
                label: "(None)",
              });
            }

            const distinctValues = levelOpts?.values ?? [];
            for (const val of distinctValues) {
              comboboxOptions.push({ value: val, label: val });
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
                key={level.key}
                id={`tier-filter-${level.key}`}
                label={level.label}
                value={currentValue}
                options={comboboxOptions}
                placeholder="Any"
                onChange={(val) => handleTierUpdate(level.key, val)}
              />
            );
          })}
        </div>
      ) : null}

      <div
        className={`flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between ${
          orderedLevels.length > 0 ? "border-t border-border-hairline pt-4" : ""
        }`.trim()}
      >
        <div className="shrink-0 space-y-1.5">
          <span className="block text-sm font-medium text-ink-strong">
            Lifecycle
          </span>
          <fieldset
            aria-label="Lifecycle"
            className="inline-flex flex-wrap rounded-sm border border-border-control bg-surface-muted p-0.5"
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
                  className={`whitespace-nowrap rounded-xs px-2.5 py-1.5 text-xs font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${
                    active
                      ? "bg-primary text-surface"
                      : "text-ink-strong hover:bg-surface"
                  }`}
                >
                  {option.label}
                </button>
              );
            })}
          </fieldset>
        </div>

        <div className="w-full min-w-0 space-y-1.5 lg:max-w-xs">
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
              onChange={(event) => onSearchQueryChange(event.target.value)}
              placeholder="Search tier path or ID"
              className="h-10 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>
        </div>
      </div>

      {hasAnyActiveFilter ? (
        <div className="flex flex-wrap items-center gap-2 border-t border-border-hairline pt-3">
          {activeTierEntries.map(({ level, displayValue }) => (
            <span
              key={level.key}
              className="inline-flex items-center gap-1.5 rounded-xs border border-border-hairline bg-surface-tint px-2.5 py-1 text-xs font-medium text-ink-strong"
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

          <button
            type="button"
            onClick={handleClearAll}
            className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            Clear all
          </button>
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

      {totalResults === 0 && !isLoading && hasAnyFilterApplied ? (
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
                className="inline-flex h-8 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover"
              >
                Clear all filters
              </button>
            </div>
          }
        />
      ) : null}
    </section>
  );
}
