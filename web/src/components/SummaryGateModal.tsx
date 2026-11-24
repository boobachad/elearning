import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  type AcademicGroup,
  ApiRequestError,
  apiClient,
  type PersonSummary,
  type Subject,
  toApiRequestError,
} from "../api/client";
import { AlertBanner } from "./AlertBanner";

export type BulkActionMode =
  | "close-terms"
  | "map-subjects"
  | "assign-instructors";

export interface BulkCompletionDetails {
  mode: BulkActionMode;
  closedIds?: string[];
  effectiveTo?: string;
}

export interface SummaryGateModalProps {
  mode: BulkActionMode;
  items: AcademicGroup[];
  onClose: () => void;
  onSuccess: (details?: BulkCompletionDetails) => Promise<void>;
}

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

function todayDateString(): string {
  return new Date().toISOString().slice(0, 10);
}

function formatCountNoun(count: number, singular: string, plural: string) {
  return `${count} ${count === 1 ? singular : plural}`;
}

/** Pre-execution USWDS Summary Box gate dialog for bulk basket mutations. */
export function SummaryGateModal({
  mode,
  items,
  onClose,
  onSuccess,
}: SummaryGateModalProps) {
  const [effectiveTo, setEffectiveTo] = useState(todayDateString);
  const [selectedSubjectIds, setSelectedSubjectIds] = useState<string[]>([]);
  const [subjectSearch, setSubjectSearch] = useState("");
  const [selectedInstructorIds, setSelectedInstructorIds] = useState<string[]>(
    [],
  );
  const [instructorSearch, setInstructorSearch] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const subjectsQuery = useQuery({
    queryKey: ["subjects", "basket-gate"],
    enabled: mode === "map-subjects",
    queryFn: async (): Promise<Subject[]> => {
      const res = await apiClient.GET("/api/v1/subjects", {});
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load subjects.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const instructorsQuery = useQuery({
    queryKey: ["people", "guest-instructors", "basket-gate"],
    enabled: mode === "assign-instructors",
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: { query: { status: "ACTIVE", role: "GUEST_INSTRUCTOR" } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load guest instructors.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const openGroups = useMemo(
    () => items.filter((g) => g.lifecycle_state === "OPEN"),
    [items],
  );
  const closedCount = useMemo(
    () => items.filter((g) => g.lifecycle_state === "CLOSED").length,
    [items],
  );
  const notStartedCount = useMemo(
    () => items.filter((g) => g.lifecycle_state === "NOT_STARTED").length,
    [items],
  );

  const selectedSubjects = useMemo(() => {
    const selectedSet = new Set(selectedSubjectIds);
    return (subjectsQuery.data ?? []).filter((s) => selectedSet.has(s.id));
  }, [selectedSubjectIds, subjectsQuery.data]);

  const filteredSubjects = useMemo(() => {
    const list = subjectsQuery.data ?? [];
    const q = subjectSearch.trim().toLowerCase();
    if (!q) {
      return list;
    }
    return list.filter(
      (s) =>
        s.subject_code.toLowerCase().includes(q) ||
        s.name.toLowerCase().includes(q),
    );
  }, [subjectSearch, subjectsQuery.data]);

  const toggleSubject = (id: string) => {
    setSelectedSubjectIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const filteredInstructors = useMemo(() => {
    const list = instructorsQuery.data ?? [];
    const q = instructorSearch.trim().toLowerCase();
    if (!q) {
      return list;
    }
    return list.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.email.toLowerCase().includes(q) ||
        (p.employee_id?.toLowerCase().includes(q) ?? false),
    );
  }, [instructorSearch, instructorsQuery.data]);

  const toggleInstructor = (id: string) => {
    setSelectedInstructorIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const summaryMessage = useMemo(() => {
    if (mode === "close-terms") {
      const parts = [
        `${openGroups.length} OPEN ${openGroups.length === 1 ? "group" : "groups"} will close on ${effectiveTo || "selected date"}.`,
      ];
      if (closedCount > 0) {
        parts.push(
          `${closedCount} already CLOSED ${closedCount === 1 ? "group" : "groups"} will be skipped.`,
        );
      }
      if (notStartedCount > 0) {
        parts.push(
          `${notStartedCount} NOT_STARTED ${notStartedCount === 1 ? "group" : "groups"} will be skipped.`,
        );
      }
      return parts.join(" ");
    }
    if (mode === "map-subjects") {
      if (selectedSubjects.length === 1) {
        const subject = selectedSubjects[0];
        return `Map ${subject.subject_code} (${subject.name}) to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}. Existing mappings are kept idempotently.`;
      }
      if (selectedSubjects.length > 1) {
        const codes = selectedSubjects.map((s) => s.subject_code).join(", ");
        return `Map ${formatCountNoun(selectedSubjects.length, "subject", "subjects")} (${codes}) to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}. Existing mappings are kept idempotently.`;
      }
      return `Select one or more subjects to map onto ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
    }
    if (selectedInstructorIds.length > 0) {
      return `Assign ${formatCountNoun(selectedInstructorIds.length, "guest instructor", "guest instructors")} to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
    }
    return `Select one or more active guest instructors to assign to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
  }, [
    closedCount,
    effectiveTo,
    items.length,
    mode,
    notStartedCount,
    openGroups.length,
    selectedInstructorIds.length,
    selectedSubjects,
  ]);

  const title =
    mode === "close-terms"
      ? "Close selected terms"
      : mode === "map-subjects"
        ? "Map subjects to selected groups"
        : "Assign guest instructors";

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (items.length === 0) {
      setErrorMessage("Select at least one academic group first.");
      return;
    }

    const groupIds = items.map((g) => g.id);

    setSubmitting(true);
    try {
      let completionDetails: BulkCompletionDetails = { mode };
      if (mode === "close-terms") {
        if (!effectiveTo) {
          setErrorMessage("Close date is required.");
          setSubmitting(false);
          return;
        }
        if (openGroups.length === 0) {
          setErrorMessage(
            "At least one OPEN group is required to close terms.",
          );
          setSubmitting(false);
          return;
        }
        const res = await apiClient.POST("/api/v1/academic-groups/bulk-close", {
          body: {
            academic_group_ids: groupIds,
            effective_to: effectiveTo,
          },
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to close selected groups.",
          );
        }
        const skippedSet = new Set(res.data.skipped_ids);
        completionDetails = {
          mode,
          closedIds: groupIds.filter((id) => !skippedSet.has(id)),
          effectiveTo,
        };
        toast.success(
          `Closed ${formatCountNoun(res.data.updated_count, "group", "groups")}.`,
        );
      } else if (mode === "map-subjects") {
        if (selectedSubjectIds.length === 0) {
          setErrorMessage("Select at least one subject to map.");
          setSubmitting(false);
          return;
        }
        let totalNewMappings = 0;
        for (const subjectId of selectedSubjectIds) {
          const res = await apiClient.POST("/api/v1/subjects/{id}/map-groups", {
            params: { path: { id: subjectId } },
            body: { academic_group_ids: groupIds },
          });
          if (res.error || !res.data) {
            throw toApiRequestError(
              res.response.status,
              res.error,
              "Unable to map subject to selected groups.",
            );
          }
          totalNewMappings += res.data.mapped_count;
        }
        toast.success(
          `Mapped ${formatCountNoun(selectedSubjectIds.length, "subject", "subjects")} (${totalNewMappings} new ${totalNewMappings === 1 ? "mapping" : "mappings"}).`,
        );
      } else {
        if (selectedInstructorIds.length === 0) {
          setErrorMessage("Select at least one guest instructor.");
          setSubmitting(false);
          return;
        }
        const res = await apiClient.POST(
          "/api/v1/academic-groups/bulk-assign-instructors",
          {
            body: {
              academic_group_ids: groupIds,
              instructor_ids: selectedInstructorIds,
            },
          },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to assign guest instructors.",
          );
        }
        toast.success(
          `Applied ${formatCountNoun(res.data.assigned_count, "allocation", "allocations")}.`,
        );
      }

      await onSuccess(completionDetails);
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to complete bulk action.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="summary-gate-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="summary-gate-title"
            className="text-lg font-semibold text-ink-strong"
          >
            {title}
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

        <AlertBanner
          variant={mode === "close-terms" ? "warning" : "info"}
          title="Review impact before confirming"
          message={summaryMessage}
        />

        {items.length > 0 ? (
          <div className="rounded-sm border border-border-hairline bg-canvas-well px-3 py-2.5 text-xs text-ink-body">
            <p className="font-semibold uppercase tracking-[0.06em] text-ink-muted">
              Target cohorts ({items.length})
            </p>
            <ul className="mt-1.5 flex flex-wrap gap-1.5">
              {items.slice(0, 4).map((grp) => (
                <li
                  key={grp.id}
                  className="inline-flex items-center rounded-xs border border-border-hairline bg-surface px-2 py-0.5 font-medium text-ink-strong"
                >
                  {grp.label}
                </li>
              ))}
              {items.length > 4 ? (
                <li className="inline-flex items-center rounded-xs px-1.5 py-0.5 font-medium text-ink-muted">
                  +{items.length - 4} more
                </li>
              ) : null}
            </ul>
          </div>
        ) : null}

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          {mode === "close-terms" ? (
            <div className="space-y-1.5">
              <label
                htmlFor="bulk-close-date"
                className="block text-sm font-medium text-ink-strong"
              >
                Close date (effective_to)
              </label>
              <input
                id="bulk-close-date"
                type="date"
                required
                value={effectiveTo}
                onChange={(event) => setEffectiveTo(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>
          ) : null}

          {mode === "map-subjects" ? (
            <div className="space-y-3">
              {selectedSubjects.length > 0 ? (
                <ul
                  className="flex flex-wrap gap-1.5"
                  aria-label="Selected subjects"
                >
                  {selectedSubjects.map((sub) => (
                    <li
                      key={sub.id}
                      className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium text-ink-strong"
                    >
                      <span>{sub.subject_code}</span>
                      <button
                        type="button"
                        onClick={() => toggleSubject(sub.id)}
                        aria-label={`Remove ${sub.subject_code}`}
                        className="inline-flex h-4 w-4 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                      >
                        <X className="h-3 w-3" aria-hidden="true" />
                      </button>
                    </li>
                  ))}
                </ul>
              ) : null}

              <div className="space-y-1.5">
                <label
                  htmlFor="gate-subject-search"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Filter subjects
                </label>
                <input
                  id="gate-subject-search"
                  type="search"
                  value={subjectSearch}
                  onChange={(event) => setSubjectSearch(event.target.value)}
                  placeholder="Search subject code or title"
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                />
              </div>

              {subjectsQuery.isPending ? (
                <p className="text-sm text-ink-muted">Loading subjects...</p>
              ) : subjectsQuery.error ? (
                <AlertBanner
                  variant="error"
                  message={
                    subjectsQuery.error instanceof ApiRequestError
                      ? subjectsQuery.error.message
                      : "Unable to load subjects."
                  }
                />
              ) : filteredSubjects.length === 0 ? (
                <p className="text-sm text-ink-muted">
                  No matching subjects found.
                </p>
              ) : (
                <fieldset className="max-h-48 space-y-1.5 overflow-y-auto rounded-sm border border-border-hairline p-2">
                  <legend className="px-1 text-xs font-medium text-ink-muted">
                    Subjects
                  </legend>
                  {filteredSubjects.map((sub) => (
                    <label
                      key={sub.id}
                      className="flex items-center gap-2 rounded-sm px-2 py-1.5 text-sm text-ink-strong hover:bg-surface-muted"
                    >
                      <input
                        type="checkbox"
                        checked={selectedSubjectIds.includes(sub.id)}
                        onChange={() => toggleSubject(sub.id)}
                        className="h-4 w-4 accent-primary"
                      />
                      <span className="truncate">
                        {sub.subject_code} — {sub.name}
                      </span>
                    </label>
                  ))}
                </fieldset>
              )}
            </div>
          ) : null}

          {mode === "assign-instructors" ? (
            <div className="space-y-3">
              <div className="space-y-1.5">
                <label
                  htmlFor="gate-instructor-search"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Filter guest instructors
                </label>
                <input
                  id="gate-instructor-search"
                  type="search"
                  value={instructorSearch}
                  onChange={(event) => setInstructorSearch(event.target.value)}
                  placeholder="Search by name, email, or ID"
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                />
              </div>

              {instructorsQuery.isPending ? (
                <p className="text-sm text-ink-muted">
                  Loading guest instructors...
                </p>
              ) : instructorsQuery.error ? (
                <AlertBanner
                  variant="error"
                  message={
                    instructorsQuery.error instanceof ApiRequestError
                      ? instructorsQuery.error.message
                      : "Unable to load guest instructors."
                  }
                />
              ) : filteredInstructors.length === 0 ? (
                <p className="text-sm text-ink-muted">
                  No matching active guest instructors found.
                </p>
              ) : (
                <fieldset className="max-h-48 space-y-1.5 overflow-y-auto rounded-sm border border-border-hairline p-2">
                  <legend className="px-1 text-xs font-medium text-ink-muted">
                    Guest instructors
                  </legend>
                  {filteredInstructors.map((inst) => (
                    <label
                      key={inst.id}
                      className="flex items-center gap-2 rounded-sm px-2 py-1.5 text-sm text-ink-strong hover:bg-surface-muted"
                    >
                      <input
                        type="checkbox"
                        checked={selectedInstructorIds.includes(inst.id)}
                        onChange={() => toggleInstructor(inst.id)}
                        className="h-4 w-4 accent-primary"
                      />
                      <span className="truncate">
                        {inst.name} ({inst.email})
                      </span>
                    </label>
                  ))}
                </fieldset>
              )}
            </div>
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
              disabled={
                submitting ||
                items.length === 0 ||
                (mode === "close-terms" && openGroups.length === 0)
              }
              className={`inline-flex h-10 items-center justify-center rounded-sm px-4 text-sm font-medium text-surface disabled:opacity-60 ${
                mode === "close-terms"
                  ? "bg-status-red-text hover:opacity-90"
                  : "bg-primary hover:bg-primary-hover"
              }`}
            >
              {mode === "close-terms"
                ? `Close ${formatCountNoun(openGroups.length, "open group", "open groups")}`
                : mode === "map-subjects"
                  ? selectedSubjectIds.length > 0
                    ? `Map ${formatCountNoun(selectedSubjectIds.length, "subject", "subjects")} to ${formatCountNoun(items.length, "group", "groups")}`
                    : `Map subjects to ${formatCountNoun(items.length, "group", "groups")}`
                  : `Assign to ${formatCountNoun(items.length, "group", "groups")}`}
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}
