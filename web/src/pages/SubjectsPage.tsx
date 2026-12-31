import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { Pencil, Plus, Search, X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  ApiRequestError,
  apiClient,
  type Subject,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { canManageAcademic } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";
import { queryKeys } from "../lib/queryKeys";

function CreateSubjectDialog({
  onClose,
  onSuccess,
}: {
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [subjectCode, setSubjectCode] = useState("");
  const [name, setName] = useState("");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [touched, setTouched] = useState<{ code: boolean; title: boolean }>({
    code: false,
    title: false,
  });

  const createMutation = useMutation({
    mutationFn: async ({ code, title }: { code: string; title: string }) => {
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
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(`Created ${data.subject_code}.`);
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      if (
        err instanceof ApiRequestError &&
        err.code === "SUBJECT_NAME_MISMATCH"
      ) {
        setErrorMessage(
          `${err.message} Edit the existing subject instead or match its canonical title.`,
        );
      } else {
        setErrorMessage(
          err instanceof ApiRequestError
            ? err.message
            : "Unable to create subject.",
        );
      }
    },
  });

  const submitting = createMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const code = subjectCode.trim();
    const title = name.trim();
    if (!code || !title) {
      setTouched({ code: true, title: true });
      setErrorMessage("Subject code and title are required.");
      document
        .getElementById(!code ? "subject-code" : "subject-title")
        ?.focus();
      return;
    }

    createMutation.mutate({ code, title });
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
          event.preventDefault();
        }}
        className="m-auto w-full sm:max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogDescription className="sr-only">
          Add a new subject code and canonical title to the catalog.
        </DialogDescription>
        <div className="space-y-4">
          <div className="flex items-center justify-between border-b border-border-hairline pb-3">
            <DialogTitle className="text-lg font-semibold text-ink-strong">
              Create subject
            </DialogTitle>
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
                aria-invalid={
                  touched.code && subjectCode.trim() === "" ? true : undefined
                }
                aria-describedby={
                  touched.code && subjectCode.trim() === ""
                    ? "subject-code-error"
                    : undefined
                }
                onBlur={() => setTouched((prev) => ({ ...prev, code: true }))}
                onChange={(event) => setSubjectCode(event.target.value)}
                placeholder="CS301"
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 font-mono text-sm text-ink-strong placeholder:text-ink-muted aria-[invalid=true]:border-status-red-border"
              />
              {touched.code && subjectCode.trim() === "" ? (
                <p
                  id="subject-code-error"
                  className="text-xs text-status-red-text"
                >
                  Subject code is required.
                </p>
              ) : null}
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
                aria-invalid={
                  touched.title && name.trim() === "" ? true : undefined
                }
                aria-describedby={
                  touched.title && name.trim() === ""
                    ? "subject-title-error"
                    : undefined
                }
                onBlur={() => setTouched((prev) => ({ ...prev, title: true }))}
                onChange={(event) => setName(event.target.value)}
                placeholder="Operating Systems"
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted aria-[invalid=true]:border-status-red-border"
              />
              {touched.title && name.trim() === "" ? (
                <p
                  id="subject-title-error"
                  className="text-xs text-status-red-text"
                >
                  Subject title is required.
                </p>
              ) : null}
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
      </DialogContent>
    </Dialog>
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
  const [subjectCode, setSubjectCode] = useState(subject.subject_code);
  const [name, setName] = useState(subject.name);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const editMutation = useMutation({
    mutationFn: async ({ code, title }: { code: string; title: string }) => {
      const res = await apiClient.PATCH("/api/v1/subjects/{id}", {
        params: { path: { id: subject.id } },
        body: { subject_code: code, name: title },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update subject.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(`Updated ${data.subject_code}.`);
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update subject.",
      );
    },
  });

  const submitting = editMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const code = subjectCode.trim();
    const title = name.trim();
    if (!code || !title) {
      setErrorMessage("Subject code and title are required.");
      document
        .getElementById(!code ? "edit-subject-code" : "edit-subject-title")
        ?.focus();
      return;
    }

    editMutation.mutate({ code, title });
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
          event.preventDefault();
        }}
        className="m-auto w-full sm:max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogDescription className="sr-only">
          Update the code and title for subject {subject.subject_code}.
        </DialogDescription>
        <div className="space-y-4">
          <div className="flex items-center justify-between border-b border-border-hairline pb-3">
            <DialogTitle className="text-lg font-semibold text-ink-strong">
              Edit {subject.subject_code}
            </DialogTitle>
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
                htmlFor="edit-subject-code"
                className="block text-sm font-medium text-ink-strong"
              >
                Subject code
              </label>
              <input
                id="edit-subject-code"
                type="text"
                required
                autoCorrect="off"
                autoCapitalize="characters"
                spellCheck={false}
                value={subjectCode}
                onChange={(event) => setSubjectCode(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 font-mono text-sm text-ink-strong"
              />
              <p className="text-xs text-ink-muted">
                Globally unique (case-insensitive).
              </p>
            </div>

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
                Save changes
              </button>
            </div>
          </form>
        </div>
      </DialogContent>
    </Dialog>
  );
}

/** Global subjects catalog with creation, code/title editing, and mapped group counts. */
export function SubjectsPage() {
  const { person } = useAuth();
  const queryClient = useQueryClient();

  const [searchParams, setSearchParams] = useSearchParams();
  const searchQuery = searchParams.get("q") ?? "";
  const setSearchQuery = (val: string) => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (val) next.set("q", val);
        else next.delete("q");
        return next;
      },
      { replace: true },
    );
  };
  const [createOpen, setCreateOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<Subject | null>(null);

  const canManage = person ? canManageAcademic(person.active_role) : false;
  const trimmedSearch = searchQuery.trim();

  const subjectsQuery = useQuery({
    queryKey: queryKeys.subjectsList(trimmedSearch),
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }): Promise<Subject[]> => {
      const res = await apiClient.GET("/api/v1/subjects", {
        params: {
          query: {
            ...(trimmedSearch ? { q: trimmedSearch } : {}),
          },
        },
        signal,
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
  });

  const invalidateSubjects = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["subjects"] }),
      queryClient.invalidateQueries({ queryKey: ["sessions"] }),
    ]);
  };

  const subjects = subjectsQuery.data ?? [];

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <h1 className="page-title text-2xl sm:text-3xl">Subjects</h1>

        {canManage ? (
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex h-9 items-center gap-2 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover"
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
              className="h-9 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted"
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
            <div className="h-6 w-1/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          </div>
        ) : subjects.length === 0 ? (
          <div className="flex flex-col items-start gap-3 p-6">
            <p className="text-sm text-ink-muted">
              {trimmedSearch
                ? "No subjects match your current search."
                : "No subjects have been added yet."}
            </p>
            {trimmedSearch ? (
              <button
                type="button"
                onClick={() => setSearchQuery("")}
                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                Clear search
              </button>
            ) : null}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-separate border-spacing-0 text-left text-sm">
              <thead className="bg-surface-muted text-xs font-medium text-ink-muted">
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
                      {subject.mapped_group_count === 0 ? (
                        <span className="inline-flex items-center rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-medium text-status-amber-text">
                          Unmapped
                        </span>
                      ) : (
                        subject.mapped_group_count
                      )}
                    </td>
                    {canManage ? (
                      <td className="px-4 py-3 text-right">
                        <button
                          type="button"
                          onClick={() => setEditTarget(subject)}
                          aria-label={`Edit ${subject.subject_code}`}
                          className="inline-flex h-8 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                        >
                          <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
                          <span>Edit</span>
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
