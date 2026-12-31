import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import {
  type AcademicGroup,
  ApiRequestError,
  apiClient,
  type CsvOperation,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import type { SubjectAssignmentMode } from "@/features/imports/importHelpers";

const PICKER_LIMIT = 50;

/** Target cohort selector for SUBJECT_CONTEXT_ASSIGNMENT using paginated server search. */
export function ImportsGroupPicker({
  selectedOp,
  subjectMode,
  stagedGroups,
  onSubjectModeChange,
  onAddGroup,
  onRemoveGroup,
  onClearStagedGroups,
}: {
  selectedOp: CsvOperation;
  subjectMode: SubjectAssignmentMode;
  stagedGroups: readonly AcademicGroup[];
  onSubjectModeChange: (next: SubjectAssignmentMode) => void;
  onAddGroup: (group: AcademicGroup) => void;
  onRemoveGroup: (groupId: string) => void;
  onClearStagedGroups: () => void;
}) {
  const [groupPickerValue, setGroupPickerValue] = useState("");
  const [groupSearch, setGroupSearch] = useState("");
  const trimmedSearch = groupSearch.trim();
  const showGroupPicker = subjectMode === "basket";

  const openGroupsQuery = useQuery({
    queryKey: ["imports", "open-academic-groups", trimmedSearch],
    enabled: showGroupPicker,
    queryFn: async ({ signal }): Promise<AcademicGroup[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: {
          query: {
            lifecycle: "OPEN",
            ...(trimmedSearch ? { q: trimmedSearch } : {}),
            limit: PICKER_LIMIT,
            offset: 0,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load open academic groups.",
        );
      }
      return res.data.items.filter((g) => g.lifecycle_state === "OPEN");
    },
  });

  const availableGroupOptions = useMemo<ComboboxOption[]>(() => {
    const stagedIds = new Set(stagedGroups.map((g) => g.id));
    return (openGroupsQuery.data ?? [])
      .filter((g) => !stagedIds.has(g.id))
      .map((g) => ({
        value: g.id,
        label: `${g.label} (${g.anchor_id})`,
      }));
  }, [openGroupsQuery.data, stagedGroups]);

  const openGroupsError = openGroupsQuery.error
    ? openGroupsQuery.error instanceof ApiRequestError
      ? openGroupsQuery.error.message
      : "Unable to load open academic groups."
    : null;

  return (
    <section
      aria-labelledby="target-groups-heading"
      className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
    >
      {selectedOp === "SUBJECT_CONTEXT_ASSIGNMENT" ? (
        <fieldset className="space-y-2 border-b border-border-hairline pb-4">
          <legend className="text-sm font-semibold text-ink-strong">
            Subject assignment mode
          </legend>
          <div className="flex flex-wrap gap-4">
            <label className="inline-flex items-center gap-2 text-sm text-ink-strong">
              <input
                type="radio"
                name="subject-assignment-mode"
                value="basket"
                checked={subjectMode === "basket"}
                onChange={() => onSubjectModeChange("basket")}
                className="h-4 w-4 border border-border-control"
              />
              <span>Selected Basket Cohorts</span>
            </label>
            <label className="inline-flex items-center gap-2 text-sm text-ink-strong">
              <input
                type="radio"
                name="subject-assignment-mode"
                value="inline"
                checked={subjectMode === "inline"}
                onChange={() => onSubjectModeChange("inline")}
                className="h-4 w-4 border border-border-control"
              />
              <span>Inline Curriculum Columns</span>
            </label>
          </div>
        </fieldset>
      ) : null}

      {showGroupPicker ? (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2
                id="target-groups-heading"
                className="text-base font-semibold text-ink-strong"
              >
                Target academic groups ({stagedGroups.length} selected)
              </h2>
              <p className="text-sm text-ink-muted">
                Subjects in the uploaded file will be mapped idempotently to
                these selected academic groups.
              </p>
            </div>

            <div className="flex items-center gap-2">
              <Link
                to="/groups"
                className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                Pick in Academic Groups
              </Link>
              {stagedGroups.length > 0 ? (
                <button
                  type="button"
                  onClick={onClearStagedGroups}
                  className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Clear selection
                </button>
              ) : null}
            </div>
          </div>

          {openGroupsError ? (
            <AlertBanner variant="error" message={openGroupsError} />
          ) : null}

          <div className="max-w-md">
            <Combobox
              id="imports-add-open-group"
              label="Add open academic group"
              options={availableGroupOptions}
              value={groupPickerValue}
              onQueryChange={setGroupSearch}
              isLoading={openGroupsQuery.isFetching}
              onChange={(groupId) => {
                setGroupPickerValue("");
                const found = (openGroupsQuery.data ?? []).find(
                  (g) => g.id === groupId,
                );
                if (found) {
                  onAddGroup(found);
                }
              }}
              placeholder="Search open academic groups..."
            />
          </div>

          {stagedGroups.length === 0 ? (
            <AlertBanner
              variant="warning"
              message="Select at least one academic group via the Selection Basket on Academic Groups or the picker above before running preflight."
            />
          ) : (
            <ul className="flex flex-wrap gap-2">
              {stagedGroups.map((grp) => (
                <li
                  key={grp.id}
                  className="inline-flex items-center gap-2 rounded-sm border border-border-hairline bg-canvas px-3 py-1.5 text-sm"
                >
                  <span className="font-medium text-ink-strong">
                    {grp.label}
                  </span>
                  <span className="font-mono text-xs text-ink-muted">
                    {grp.anchor_id}
                  </span>
                  <button
                    type="button"
                    aria-label={`Remove ${grp.label}`}
                    onClick={() => onRemoveGroup(grp.id)}
                    className="inline-flex h-5 w-5 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                  >
                    <X className="h-3.5 w-3.5" aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </>
      ) : (
        <div className="space-y-1">
          <h2
            id="target-groups-heading"
            className="text-base font-semibold text-ink-strong"
          >
            Inline curriculum matching
          </h2>
          <AlertBanner
            variant="info"
            message="Include group_anchor_id or hierarchy tier columns (blank optional tier = (None)) in your file. Basket selection is omitted."
          />
        </div>
      )}
    </section>
  );
}
