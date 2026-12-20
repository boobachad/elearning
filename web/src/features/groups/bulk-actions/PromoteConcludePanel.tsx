import { ArrowRight, X } from "lucide-react";
import {
  type AcademicGroup,
  type AcademicHierarchyLevel,
  ApiRequestError,
  type PersonSummary,
} from "@/api/client";
import type { components } from "@/api/schema";
import { AlertBanner } from "@/components/AlertBanner";
import {
  type CohortRosterState,
  type ExcludedStudentChip,
  formatCountNoun,
  TARGET_STATUS_BADGE_CLASSES,
} from "@/features/groups/bulk-actions/summaryGateHelpers";

type BulkPromotePreviewResponse =
  components["schemas"]["BulkPromotePreviewResponse"];
type BulkPromoteResponse = components["schemas"]["BulkPromoteResponse"];
type BulkConcludePreviewResponse =
  components["schemas"]["BulkConcludePreviewResponse"];
type BulkConcludeResponse = components["schemas"]["BulkConcludeResponse"];

function CohortRosterPreviewList({
  slug,
  expanded,
  rosterState,
  excludedStudents,
  onToggleExcludedStudent,
}: {
  slug: string;
  expanded: boolean;
  rosterState: CohortRosterState | undefined;
  excludedStudents: Map<string, ExcludedStudentChip>;
  onToggleExcludedStudent: (student: ExcludedStudentChip) => void;
}) {
  if (!expanded) {
    return null;
  }
  return (
    <div
      data-cohort-roster={slug}
      className="border-t border-border-hairline pt-2"
    >
      {rosterState?.loading ? (
        <p className="text-ink-muted">Loading cohort roster...</p>
      ) : rosterState?.error ? (
        <p className="text-status-red-text">{rosterState.error}</p>
      ) : rosterState?.members.length ? (
        <ul className="space-y-1">
          {rosterState.members.map((member) => {
            const isExcluded = excludedStudents.has(member.student_id);
            return (
              <li key={member.student_id}>
                <label className="flex items-center gap-2 rounded-xs px-1.5 py-1 hover:bg-surface-muted">
                  <input
                    type="checkbox"
                    checked={isExcluded}
                    onChange={() =>
                      onToggleExcludedStudent({
                        id: member.student_id,
                        name: member.name,
                        enrollment_number: member.enrollment_number,
                      })
                    }
                    className="h-3.5 w-3.5 accent-primary"
                  />
                  <span className="text-ink-strong">
                    Exclude {member.name} ({member.enrollment_number})
                  </span>
                </label>
              </li>
            );
          })}
        </ul>
      ) : (
        <p className="text-ink-muted">No active students in this cohort.</p>
      )}
    </div>
  );
}

/** Shared body for bulk cohort promotion and conclusion preview/execution dialogs. */
export function PromoteConcludePanel({
  mode,
  hierarchyPending,
  termTier,
  sourceTermValues,
  resolvedTierValueMap,
  onTierValueEdit,
  overrideKey,
  overrideValue,
  tierOverrides,
  onOverrideKeyChange,
  onOverrideValueChange,
  onApplyOverride,
  onRemoveOverride,
  effectiveAt,
  targetEffectiveFrom,
  targetEffectiveTo,
  closeSourceGroups,
  sourceCloseDate,
  onEffectiveAtChange,
  onTargetEffectiveFromChange,
  onTargetEffectiveToChange,
  onCloseSourceGroupsChange,
  onSourceCloseDateChange,
  excludedStudents,
  onToggleExcludedStudent,
  studentSearch,
  onStudentSearchChange,
  studentSearchPending,
  studentSearchResults,
  expandedCohortSlugs,
  cohortRosters,
  onToggleCohortRoster,
  confirmAutoCreate,
  onConfirmAutoCreateChange,
  promotePreview,
  promotePreviewPending,
  promotePreviewError,
  concludePreview,
  concludePreviewPending,
  concludePreviewError,
  promoteResult,
  concludeResult,
  onStageTargetGroups,
  onClose,
}: {
  mode: "promote-cohorts" | "conclude-cohorts";
  hierarchyPending: boolean;
  termTier: AcademicHierarchyLevel | null;
  sourceTermValues: string[];
  resolvedTierValueMap: Record<string, string>;
  onTierValueEdit: (srcVal: string, nextVal: string) => void;
  overrideKey: string;
  overrideValue: string;
  tierOverrides: Record<string, string | null>;
  onOverrideKeyChange: (val: string) => void;
  onOverrideValueChange: (val: string) => void;
  onApplyOverride: () => void;
  onRemoveOverride: (key: string) => void;
  effectiveAt: string;
  targetEffectiveFrom: string;
  targetEffectiveTo: string;
  closeSourceGroups: boolean;
  sourceCloseDate: string;
  onEffectiveAtChange: (val: string) => void;
  onTargetEffectiveFromChange: (val: string) => void;
  onTargetEffectiveToChange: (val: string) => void;
  onCloseSourceGroupsChange: (checked: boolean) => void;
  onSourceCloseDateChange: (val: string) => void;
  excludedStudents: Map<string, ExcludedStudentChip>;
  onToggleExcludedStudent: (student: ExcludedStudentChip) => void;
  studentSearch: string;
  onStudentSearchChange: (val: string) => void;
  studentSearchPending: boolean;
  studentSearchResults: PersonSummary[] | undefined;
  expandedCohortSlugs: Set<string>;
  cohortRosters: Record<string, CohortRosterState>;
  onToggleCohortRoster: (slug: string) => Promise<void>;
  confirmAutoCreate: boolean;
  onConfirmAutoCreateChange: (checked: boolean) => void;
  promotePreview: BulkPromotePreviewResponse | undefined;
  promotePreviewPending: boolean;
  promotePreviewError: unknown;
  concludePreview: BulkConcludePreviewResponse | undefined;
  concludePreviewPending: boolean;
  concludePreviewError: unknown;
  promoteResult: BulkPromoteResponse | null;
  concludeResult: BulkConcludeResponse | null;
  onStageTargetGroups?: (groups: AcademicGroup[]) => void;
  onClose: () => void;
}) {
  const isFinished =
    (mode === "promote-cohorts" && Boolean(promoteResult)) ||
    (mode === "conclude-cohorts" && Boolean(concludeResult));

  return (
    <div className="space-y-4">
      {mode === "promote-cohorts" && !promoteResult ? (
        <div className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-3">
          <p className="eyebrow-label">Term progression mapping</p>
          {hierarchyPending ? (
            <p className="text-xs text-ink-muted">
              Loading academic hierarchy...
            </p>
          ) : termTier ? (
            sourceTermValues.length > 0 ? (
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {sourceTermValues.map((srcVal) => (
                  <div key={srcVal} className="space-y-1">
                    <label
                      htmlFor={`term-map-${srcVal}`}
                      className="block text-xs font-medium text-ink-strong"
                    >
                      Target value for {srcVal}
                    </label>
                    <input
                      id={`term-map-${srcVal}`}
                      type="text"
                      value={resolvedTierValueMap[srcVal] ?? ""}
                      onChange={(event) =>
                        onTierValueEdit(srcVal, event.target.value)
                      }
                      placeholder={`Next ${termTier.label}`}
                      className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    />
                  </div>
                ))}
              </div>
            ) : (
              <p className="text-xs text-ink-muted">
                Selected cohorts have no value set for {termTier.label}.
              </p>
            )
          ) : (
            <p className="text-xs text-ink-muted">
              No TERM tier configured. Use optional tier overrides below to
              specify target coordinates.
            </p>
          )}

          <details className="text-xs">
            <summary className="cursor-pointer font-medium text-primary">
              Optional tier overrides
            </summary>
            <div className="mt-2 flex flex-wrap items-end gap-2">
              <input
                type="text"
                aria-label="Override tier key"
                value={overrideKey}
                onChange={(event) => onOverrideKeyChange(event.target.value)}
                placeholder="Tier key (e.g. branch)"
                className="h-8 rounded-sm border border-border-control bg-surface px-2 text-xs text-ink-strong"
              />
              <input
                type="text"
                aria-label="Override tier value"
                value={overrideValue}
                onChange={(event) => onOverrideValueChange(event.target.value)}
                placeholder="Value (blank = null)"
                className="h-8 rounded-sm border border-border-control bg-surface px-2 text-xs text-ink-strong"
              />
              <button
                type="button"
                onClick={onApplyOverride}
                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                Apply override
              </button>
            </div>
            {Object.keys(tierOverrides).length > 0 ? (
              <ul className="mt-2 flex flex-wrap gap-1.5">
                {Object.entries(tierOverrides).map(([k, v]) => (
                  <li
                    key={k}
                    className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-surface px-2 py-0.5 text-xs text-ink-strong"
                  >
                    <span>
                      {k}: {v ?? "(None)"}
                    </span>
                    <button
                      type="button"
                      aria-label={`Remove override ${k}`}
                      onClick={() => onRemoveOverride(k)}
                      className="text-ink-muted hover:text-ink-strong"
                    >
                      <X className="h-3 w-3" aria-hidden="true" />
                    </button>
                  </li>
                ))}
              </ul>
            ) : null}
          </details>
        </div>
      ) : null}

      {!isFinished ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label
              htmlFor="bulk-effective-at"
              className="block text-sm font-medium text-ink-strong"
            >
              Effective at
            </label>
            <input
              id="bulk-effective-at"
              type="datetime-local"
              required
              value={effectiveAt}
              onChange={(event) => onEffectiveAtChange(event.target.value)}
              className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          {mode === "promote-cohorts" ? (
            <>
              <div className="space-y-1">
                <label
                  htmlFor="bulk-target-effective-from"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Target effective from (optional)
                </label>
                <input
                  id="bulk-target-effective-from"
                  type="date"
                  value={targetEffectiveFrom}
                  onChange={(event) =>
                    onTargetEffectiveFromChange(event.target.value)
                  }
                  className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                />
              </div>
              <div className="space-y-1">
                <label
                  htmlFor="bulk-target-effective-to"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Target effective to (optional)
                </label>
                <input
                  id="bulk-target-effective-to"
                  type="date"
                  value={targetEffectiveTo}
                  onChange={(event) =>
                    onTargetEffectiveToChange(event.target.value)
                  }
                  className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                />
              </div>
            </>
          ) : null}

          <div className="space-y-1.5 sm:col-span-2">
            <label className="flex items-center gap-2 text-sm text-ink-strong">
              <input
                type="checkbox"
                checked={closeSourceGroups}
                onChange={(event) =>
                  onCloseSourceGroupsChange(event.target.checked)
                }
                className="h-4 w-4 accent-primary"
              />
              <span>
                {mode === "promote-cohorts"
                  ? "Close source cohorts after promotion"
                  : "Close source cohorts after conclusion"}
              </span>
            </label>
            {closeSourceGroups ? (
              <div className="space-y-1 pl-6">
                <label
                  htmlFor="bulk-source-close-date"
                  className="block text-xs font-medium text-ink-strong"
                >
                  Source close date
                </label>
                <input
                  id="bulk-source-close-date"
                  type="date"
                  value={sourceCloseDate}
                  onChange={(event) =>
                    onSourceCloseDateChange(event.target.value)
                  }
                  className="h-9 w-full max-w-xs rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                />
              </div>
            ) : null}
          </div>
        </div>
      ) : null}

      <div className="space-y-2 rounded-sm border border-border-hairline p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="eyebrow-label">
            Excluded students ({excludedStudents.size})
          </p>
        </div>

        {excludedStudents.size > 0 ? (
          <ul aria-label="Excluded students" className="flex flex-wrap gap-1.5">
            {[...excludedStudents.values()].map((stu) => (
              <li
                key={stu.id}
                className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium text-ink-strong"
              >
                <span>
                  {stu.name}
                  {stu.enrollment_number ? ` (${stu.enrollment_number})` : ""}
                </span>
                {!isFinished ? (
                  <button
                    type="button"
                    onClick={() => onToggleExcludedStudent(stu)}
                    aria-label={`Include ${stu.name}`}
                    className="inline-flex h-4 w-4 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                  >
                    <X className="h-3 w-3" aria-hidden="true" />
                  </button>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}

        {!isFinished ? (
          <div className="space-y-2">
            <label
              htmlFor="gate-student-exclude-search"
              className="block text-xs font-medium text-ink-strong"
            >
              Search students to exclude
            </label>
            <input
              id="gate-student-exclude-search"
              type="search"
              value={studentSearch}
              onChange={(event) => onStudentSearchChange(event.target.value)}
              placeholder="Search by name, email, or enrollment number"
              className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong placeholder:text-ink-muted"
            />
            {studentSearch.trim().length > 0 ? (
              studentSearchPending ? (
                <p className="text-xs text-ink-muted">Searching students...</p>
              ) : studentSearchResults && studentSearchResults.length > 0 ? (
                <ul className="space-y-1 rounded-sm border border-border-hairline p-1.5">
                  {studentSearchResults.map((stu) => {
                    const isExcluded = excludedStudents.has(stu.id);
                    return (
                      <li
                        key={stu.id}
                        className="flex items-center justify-between gap-2 rounded-xs px-2 py-1 text-xs hover:bg-surface-muted"
                      >
                        <span className="truncate text-ink-strong">
                          {stu.name} ({stu.enrollment_number ?? stu.email})
                        </span>
                        <button
                          type="button"
                          onClick={() =>
                            onToggleExcludedStudent({
                              id: stu.id,
                              name: stu.name,
                              enrollment_number: stu.enrollment_number ?? null,
                            })
                          }
                          className="shrink-0 rounded-xs border border-border-control bg-surface px-2 py-0.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                        >
                          {isExcluded
                            ? `Include ${stu.name}`
                            : `Exclude ${stu.name}`}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              ) : (
                <p className="text-xs text-ink-muted">
                  No matching active students found.
                </p>
              )
            ) : null}
          </div>
        ) : null}
      </div>

      {mode === "promote-cohorts" && !promoteResult ? (
        <div className="space-y-3">
          {promotePreviewPending ? (
            <p className="text-sm text-ink-muted">
              Loading promotion preview...
            </p>
          ) : promotePreviewError ? (
            <AlertBanner
              variant="error"
              message={
                promotePreviewError instanceof ApiRequestError
                  ? promotePreviewError.message
                  : "Unable to preview cohort promotion."
              }
            />
          ) : promotePreview ? (
            <>
              <div className="max-h-56 space-y-2 overflow-y-auto rounded-sm border border-border-hairline p-2">
                {promotePreview.cohorts.map((cohort) => {
                  const slug = cohort.source_group.slug;
                  const expanded = expandedCohortSlugs.has(slug);
                  return (
                    <div
                      key={cohort.source_group.id}
                      className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-2.5 text-xs"
                    >
                      <div className="flex flex-wrap items-start justify-between gap-2">
                        <div className="min-w-0 space-y-0.5">
                          <p className="font-medium text-ink-strong">
                            {cohort.source_group.label}
                            <ArrowRight
                              className="mx-1 inline h-3.5 w-3.5 align-text-bottom"
                              aria-hidden="true"
                            />
                            {cohort.target_label}
                          </p>
                          <p className="tabular-nums text-ink-muted">
                            {cohort.eligible_count} eligible ·{" "}
                            {cohort.excluded_count} excluded ·{" "}
                            {cohort.active_student_count} active
                          </p>
                        </div>
                        <div className="flex items-center gap-1.5">
                          <span
                            className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 font-medium ${TARGET_STATUS_BADGE_CLASSES[cohort.target_status]}`}
                          >
                            {cohort.target_status}
                          </span>
                          {cohort.error_code ? (
                            <span className="inline-flex items-center rounded-xs border border-status-red-border bg-status-red-soft px-1.5 py-0.5 font-mono text-status-red-text">
                              {cohort.error_code}
                            </span>
                          ) : null}
                          <button
                            type="button"
                            onClick={() => {
                              void onToggleCohortRoster(slug);
                            }}
                            className="rounded-xs border border-border-control bg-surface px-2 py-0.5 font-medium text-ink-strong hover:bg-surface-muted"
                          >
                            {expanded ? "Hide roster" : "Expand roster"}
                          </button>
                        </div>
                      </div>

                      <CohortRosterPreviewList
                        slug={slug}
                        expanded={expanded}
                        rosterState={cohortRosters[slug]}
                        excludedStudents={excludedStudents}
                        onToggleExcludedStudent={onToggleExcludedStudent}
                      />
                    </div>
                  );
                })}
              </div>

              {promotePreview.auto_create_groups.length > 0 ? (
                <label className="flex items-start gap-2 rounded-sm border border-status-amber-border bg-status-amber-soft p-2.5 text-xs text-status-amber-text">
                  <input
                    type="checkbox"
                    checked={confirmAutoCreate}
                    onChange={(event) =>
                      onConfirmAutoCreateChange(event.target.checked)
                    }
                    className="mt-0.5 h-4 w-4 accent-primary"
                  />
                  <span>
                    Confirm auto-creating{" "}
                    {formatCountNoun(
                      promotePreview.auto_create_groups.length,
                      "missing target group",
                      "missing target groups",
                    )}
                  </span>
                </label>
              ) : null}

              {promotePreview.ineligible_students.length > 0 ? (
                <div className="rounded-sm border border-status-amber-border bg-status-amber-soft p-2.5 text-xs text-status-amber-text">
                  <p className="font-semibold">
                    Ineligible students (
                    {promotePreview.ineligible_students.length})
                  </p>
                  <ul className="mt-1 space-y-0.5">
                    {promotePreview.ineligible_students.map((stu) => (
                      <li key={stu.student_id}>
                        {stu.name} ({stu.enrollment_number}): {stu.error_code} —{" "}
                        {stu.error_message}
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
            </>
          ) : null}
        </div>
      ) : null}

      {mode === "conclude-cohorts" && !concludeResult ? (
        <div className="space-y-3">
          {concludePreviewPending ? (
            <p className="text-sm text-ink-muted">
              Loading conclusion preview...
            </p>
          ) : concludePreviewError ? (
            <AlertBanner
              variant="error"
              message={
                concludePreviewError instanceof ApiRequestError
                  ? concludePreviewError.message
                  : "Unable to preview cohort conclusion."
              }
            />
          ) : concludePreview ? (
            <div className="max-h-56 space-y-2 overflow-y-auto rounded-sm border border-border-hairline p-2">
              {concludePreview.cohorts.map((cohort) => {
                const slug = cohort.source_group.slug;
                const expanded = expandedCohortSlugs.has(slug);
                return (
                  <div
                    key={cohort.source_group.id}
                    className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-2.5 text-xs"
                  >
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div className="min-w-0 space-y-0.5">
                        <p className="font-medium text-ink-strong">
                          {cohort.source_group.label}
                        </p>
                        <p className="tabular-nums text-ink-muted">
                          {cohort.eligible_count} eligible ·{" "}
                          {cohort.excluded_count} excluded ·{" "}
                          {cohort.active_student_count} active
                        </p>
                      </div>
                      <div className="flex items-center gap-1.5">
                        {cohort.error_code ? (
                          <span className="inline-flex items-center rounded-xs border border-status-red-border bg-status-red-soft px-1.5 py-0.5 font-mono text-status-red-text">
                            {cohort.error_code}
                          </span>
                        ) : null}
                        <button
                          type="button"
                          onClick={() => {
                            void onToggleCohortRoster(slug);
                          }}
                          className="rounded-xs border border-border-control bg-surface px-2 py-0.5 font-medium text-ink-strong hover:bg-surface-muted"
                        >
                          {expanded ? "Hide roster" : "Expand roster"}
                        </button>
                      </div>
                    </div>

                    <CohortRosterPreviewList
                      slug={slug}
                      expanded={expanded}
                      rosterState={cohortRosters[slug]}
                      excludedStudents={excludedStudents}
                      onToggleExcludedStudent={onToggleExcludedStudent}
                    />
                  </div>
                );
              })}
            </div>
          ) : null}
        </div>
      ) : null}

      {promoteResult ? (
        <div className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-3 text-xs">
          <p className="font-semibold text-ink-strong">
            Promotion complete: {promoteResult.promoted_count} promoted ·{" "}
            {promoteResult.excluded_count} excluded ·{" "}
            {promoteResult.failed_count} failed ·{" "}
            {promoteResult.closed_source_count} source cohorts closed
          </p>
          {promoteResult.failures.length > 0 ? (
            <ul className="space-y-1 text-status-red-text">
              {promoteResult.failures.map((f) => (
                <li key={f.student_id}>
                  <span className="font-mono">{f.enrollment_number}</span>:{" "}
                  {f.error_code} — {f.error_message}
                </li>
              ))}
            </ul>
          ) : null}
          {promoteResult.target_groups.length > 0 ? (
            <button
              type="button"
              onClick={() => {
                onStageTargetGroups?.(promoteResult.target_groups);
                onClose();
              }}
              className="inline-flex h-9 items-center justify-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover"
            >
              Select new target cohorts
            </button>
          ) : null}
        </div>
      ) : null}

      {concludeResult ? (
        <div className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-3 text-xs">
          <p className="font-semibold text-ink-strong">
            Conclusion complete: {concludeResult.concluded_count} concluded ·{" "}
            {concludeResult.excluded_count} excluded ·{" "}
            {concludeResult.failed_count} failed ·{" "}
            {concludeResult.closed_source_count} source cohorts closed
          </p>
          {concludeResult.failures.length > 0 ? (
            <ul className="space-y-1 text-status-red-text">
              {concludeResult.failures.map((f) => (
                <li key={f.student_id}>
                  <span className="font-mono">{f.enrollment_number}</span>:{" "}
                  {f.error_code} — {f.error_message}
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
