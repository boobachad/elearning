import { useMutation, useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  type AcademicGroupDetail,
  ApiRequestError,
  apiClient,
  type PersonSummary,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";

const PICKER_LIMIT = 50;

/** Native modal dialog to allocate a guest instructor to an academic group. */
export function AssignGuestInstructorDialog({
  group,
  existingIds,
  onClose,
  onSuccess,
}: {
  group: AcademicGroupDetail;
  existingIds: ReadonlySet<string>;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [selectedId, setSelectedId] = useState("");
  const [instructorSearch, setInstructorSearch] = useState("");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const trimmedSearch = instructorSearch.trim();

  const instructorsQuery = useQuery({
    queryKey: [
      "people",
      "guest-instructors-for-group",
      group.id,
      trimmedSearch,
    ],
    queryFn: async ({ signal }): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            status: "ACTIVE",
            role: "GUEST_INSTRUCTOR",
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
          "Unable to load guest instructors.",
        );
      }
      return res.data.items.filter(
        (p) => p.roles.includes("GUEST_INSTRUCTOR") && !existingIds.has(p.id),
      );
    },
    retry: false,
  });

  const options = useMemo<ComboboxOption[]>(() => {
    return (instructorsQuery.data ?? []).map((p) => ({
      value: p.id,
      label: `${p.name} (${p.email})`,
      hint: p.employee_id ?? undefined,
    }));
  }, [instructorsQuery.data]);

  const assignMutation = useMutation({
    mutationFn: async (instructorId: string) => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-assign-instructors",
        {
          body: {
            academic_group_ids: [group.id],
            instructor_ids: [instructorId],
          },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to assign guest instructor.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      toast.success("Guest instructor assigned.");
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to assign guest instructor.",
      );
    },
  });

  const submitting = assignMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    if (!selectedId) {
      setErrorMessage("Select a guest instructor.");
      return;
    }

    assignMutation.mutate(selectedId);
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
        aria-labelledby="assign-instructor-title"
        className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogTitle className="sr-only">{"Dialog"}</DialogTitle>
        <DialogDescription className="sr-only">
          Dialog content
        </DialogDescription>
        <div className="space-y-4">
          <div className="flex items-center justify-between border-b border-border-hairline pb-3">
            <h2
              id="assign-instructor-title"
              className="text-lg font-semibold text-ink-strong"
            >
              Assign guest instructor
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
            <Combobox
              id="group-guest-instructor-select"
              label="Guest instructor"
              value={selectedId}
              options={options}
              onQueryChange={setInstructorSearch}
              isLoading={instructorsQuery.isFetching}
              onChange={setSelectedId}
              placeholder="Search guest instructor"
              required={true}
            />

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
                Assign instructor
              </button>
            </div>
          </form>
        </div>
      </DialogContent>
    </Dialog>
  );
}
