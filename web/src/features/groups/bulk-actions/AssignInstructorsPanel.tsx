import { ApiRequestError, type PersonSummary } from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";

/** Server-filtered guest instructor checklist for bulk cohort allocation. */
export function AssignInstructorsPanel({
  filteredInstructors,
  selectedInstructorIds,
  instructorSearch,
  isPending,
  error,
  onInstructorSearchChange,
  onToggleInstructor,
}: {
  filteredInstructors: PersonSummary[];
  selectedInstructorIds: string[];
  instructorSearch: string;
  isPending: boolean;
  error: unknown;
  onInstructorSearchChange: (value: string) => void;
  onToggleInstructor: (id: string) => void;
}) {
  return (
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
          onChange={(event) => onInstructorSearchChange(event.target.value)}
          placeholder="Search by name, email, or ID"
          className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        />
      </div>

      {isPending ? (
        <p className="text-sm text-ink-muted">Loading guest instructors...</p>
      ) : error ? (
        <AlertBanner
          variant="error"
          message={
            error instanceof ApiRequestError
              ? error.message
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
                onChange={() => onToggleInstructor(inst.id)}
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
  );
}
