import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Search, X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type Subject,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { canManageAcademic } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";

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

function CreateSubjectDialog({
  onClose,
  onSuccess,
}: {
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [subjectCode, setSubjectCode] = useState("");
  const [name, setName] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const code = subjectCode.trim();
    const title = name.trim();
    if (!code || !title) {
      setErrorMessage("Subject code and title are required.");
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/subjects", {
        body: { subject_code: code, name: title },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create subject.",
        );
      }
      toast.success(`Created ${res.data.subject_code}.`);
      await onSuccess();
      onClose();
    } catch (err) {
      if (
        err instanceof ApiRequestError &&
        err.code === "SUBJECT_NAME_MISMATCH"
      ) {
        setErrorMessage(
          `${err.message} Edit the existing subject title instead or match its canonical title.`,
        );
      } else {
        setErrorMessage(
          err instanceof ApiRequestError
            ? err.message
            : "Unable to create subject.",
        );
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="create-subject-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="create-subject-title"
            className="text-lg font-semibold text-ink-strong"
          >
            Create subject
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

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-1.5">
            <label
              htmlFor="subject-code"
              className="block text-sm font-medium text-ink-strong"
            >
              Subject code
            </label>
            <input
              id="subject-code"
              type="text"
              required
              autoCorrect="off"
              autoCapitalize="characters"
              spellCheck={false}
              value={subjectCode}
              onChange={(event) => setSubjectCode(event.target.value)}
              placeholder="CS301"
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 font-mono text-sm text-ink-strong placeholder:text-ink-muted"
            />
            <p className="text-xs text-ink-muted">
              Globally unique (case-insensitive).
            </p>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="subject-title"
              className="block text-sm font-medium text-ink-strong"
            >
              Subject title
            </label>
            <input
              id="subject-title"
              type="text"
              required
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="Operating Systems"
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted"
            />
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
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
            >
              Save subject
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function EditSubjectDialog({
  subject,
  onClose,
  onSuccess,
}: {
  subject: Subject;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [name, setName] = useState(subject.name);
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const trimmed = name.trim();
    if (!trimmed) {
      setErrorMessage("Subject title is required.");
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.PATCH("/api/v1/subjects/{id}", {
        params: { path: { id: subject.id } },
        body: { name: trimmed },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update subject title.",
        );
      }
      toast.success(`Updated ${res.data.subject_code}.`);
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update subject title.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="edit-subject-title-heading"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="edit-subject-title-heading"
            className="text-lg font-semibold text-ink-strong"
          >
            Edit {subject.subject_code} title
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

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-1.5">
            <label
              htmlFor="edit-subject-title"
              className="block text-sm font-medium text-ink-strong"
            >
              Subject title
            </label>
            <input
              id="edit-subject-title"
              type="text"
              required
              value={name}
              onChange={(event) => setName(event.target.value)}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            />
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
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
            >
              Save title
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

/** Global subjects catalog with creation, canonical title editing, and mapped group counts. */
export function SubjectsPage() {
  const { person } = useAuth();
  const queryClient = useQueryClient();

  const [searchQuery, setSearchQuery] = useState("");
  const [createOpen, setCreateOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<Subject | null>(null);

  const canManage = person ? canManageAcademic(person.active_role) : false;
  const trimmedSearch = searchQuery.trim();

  const subjectsQuery = useQuery({
    queryKey: ["subjects", "list", trimmedSearch],
    queryFn: async (): Promise<Subject[]> => {
      const res = await apiClient.GET("/api/v1/subjects", {
        params: {
          query: {
            q: trimmedSearch || undefined,
          },
        },
      });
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

  const invalidateSubjects = async () => {
    await queryClient.invalidateQueries({ queryKey: ["subjects"] });
  };

  const subjects = subjectsQuery.data ?? [];

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
          Subjects
        </h1>

        {canManage ? (
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            <span>Create subject</span>
          </button>
        ) : null}
      </header>

      <section
        aria-label="Search subjects"
        className="rounded-md border border-border-hairline bg-surface p-4"
      >
        <div className="max-w-md space-y-1.5">
          <label
            htmlFor="subjects-search"
            className="block text-sm font-medium text-ink-strong"
          >
            Search subjects
          </label>
          <div className="relative">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
              aria-hidden="true"
            />
            <input
              id="subjects-search"
              type="search"
              value={searchQuery}
              onChange={(event) => setSearchQuery(event.target.value)}
              placeholder="Search subject code or title"
              className="h-10 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted"
            />
          </div>
        </div>
      </section>

      {subjectsQuery.error ? (
        <AlertBanner
          variant="error"
          message={
            subjectsQuery.error instanceof ApiRequestError
              ? subjectsQuery.error.message
              : "Unable to load subjects."
          }
        />
      ) : null}

      <section
        aria-label="Subjects directory"
        className="rounded-md border border-border-hairline bg-surface"
      >
        {subjectsQuery.isPending ? (
          <div className="space-y-3 p-4" aria-busy="true">
            <div className="h-6 w-1/3 rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse" />
          </div>
        ) : subjects.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">
            No subjects match your current search.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-sm">
              <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-4 py-3">
                    Code
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Title
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Mapped groups
                  </th>
                  {canManage ? (
                    <th scope="col" className="px-4 py-3 text-right">
                      Actions
                    </th>
                  ) : null}
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {subjects.map((subject) => (
                  <tr key={subject.id} className="hover:bg-canvas">
                    <td className="px-4 py-3 font-mono text-xs font-medium text-ink-strong">
                      {subject.subject_code}
                    </td>
                    <td className="px-4 py-3 font-medium text-ink-strong">
                      {subject.name}
                    </td>
                    <td className="px-4 py-3 tabular-nums text-ink-body">
                      {subject.academic_group_ids.length}
                    </td>
                    {canManage ? (
                      <td className="px-4 py-3 text-right">
                        <button
                          type="button"
                          onClick={() => setEditTarget(subject)}
                          aria-label={`Edit ${subject.subject_code} title`}
                          className="inline-flex h-8 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                        >
                          <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
                          <span>Edit title</span>
                        </button>
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {createOpen ? (
        <CreateSubjectDialog
          onClose={() => setCreateOpen(false)}
          onSuccess={invalidateSubjects}
        />
      ) : null}

      {editTarget ? (
        <EditSubjectDialog
          subject={editTarget}
          onClose={() => setEditTarget(null)}
          onSuccess={invalidateSubjects}
        />
      ) : null}
    </div>
  );
}
