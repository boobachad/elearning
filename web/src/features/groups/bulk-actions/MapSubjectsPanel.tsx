import { X } from "lucide-react";
import { ApiRequestError, type Subject } from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";

/** Multi-select subject checklist for mapping subjects onto basket-selected academic groups. */
export function MapSubjectsPanel({
  selectedSubjects,
  filteredSubjects,
  selectedSubjectIds,
  subjectSearch,
  isPending,
  error,
  onSubjectSearchChange,
  onToggleSubject,
}: {
  selectedSubjects: Subject[];
  filteredSubjects: Subject[];
  selectedSubjectIds: string[];
  subjectSearch: string;
  isPending: boolean;
  error: unknown;
  onSubjectSearchChange: (value: string) => void;
  onToggleSubject: (id: string) => void;
}) {
  return (
    <div className="space-y-3">
      {selectedSubjects.length > 0 ? (
        <ul className="flex flex-wrap gap-1.5" aria-label="Selected subjects">
          {selectedSubjects.map((sub) => (
            <li
              key={sub.id}
              className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium text-ink-strong"
            >
              <span>{sub.subject_code}</span>
              <button
                type="button"
                onClick={() => onToggleSubject(sub.id)}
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
          onChange={(event) => onSubjectSearchChange(event.target.value)}
          placeholder="Search subject code or title"
          className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        />
      </div>

      {isPending ? (
        <p className="text-sm text-ink-muted">Loading subjects...</p>
      ) : error ? (
        <AlertBanner
          variant="error"
          message={
            error instanceof ApiRequestError
              ? error.message
              : "Unable to load subjects."
          }
        />
      ) : filteredSubjects.length === 0 ? (
        <p className="text-sm text-ink-muted">No matching subjects found.</p>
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
                onChange={() => onToggleSubject(sub.id)}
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
  );
}
