import { useMutation, useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type PersonSummary,
  type SpecialGroupDetail,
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

export function SpecialGroupAssignDialog({
  mode,
  group,
  onClose,
  onSuccess,
}: {
  mode: "members" | "instructors";
  group: SpecialGroupDetail;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [selectedId, setSelectedId] = useState("");
  const [personSearch, setPersonSearch] = useState("");
  const [fieldError, setFieldError] = useState<string | undefined>(undefined);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const existingMemberIds = useMemo(
    () => new Set(group.members.map((m) => m.person_id)),
    [group.members],
  );
  const existingInstructorIds = useMemo(
    () => new Set(group.instructors.map((i) => i.id)),
    [group.instructors],
  );

  const trimmedSearch = personSearch.trim();

  const peopleQuery = useQuery({
    queryKey: ["people", "special-group-picker", mode, group.id, trimmedSearch],
    queryFn: async ({ signal }): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            status: "ACTIVE",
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
          "Unable to load people.",
        );
      }
      if (mode === "members") {
        return res.data.items.filter((p) => !existingMemberIds.has(p.id));
      }
      return res.data.items.filter(
        (p) =>
          (p.roles.includes("FACULTY") ||
            p.roles.includes("GUEST_INSTRUCTOR")) &&
          !existingInstructorIds.has(p.id),
      );
    },
  });

  const options = useMemo<ComboboxOption[]>(() => {
    return (peopleQuery.data ?? []).map((p) => ({
      value: p.id,
      label: `${p.name} (${p.email})`,
      hint: p.enrollment_number ?? p.employee_id ?? undefined,
    }));
  }, [peopleQuery.data]);

  const assignMutation = useMutation({
    mutationFn: async (targetId: string) => {
      if (mode === "members") {
        const res = await apiClient.POST(
          "/api/v1/special-groups/{slug}/members",
          {
            params: { path: { slug: group.slug } },
            body: { person_ids: [targetId] },
          },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to add member.",
          );
        }
        return "Member added.";
      }
      const res = await apiClient.POST(
        "/api/v1/special-groups/{slug}/instructors",
        {
          params: { path: { slug: group.slug } },
          body: { instructor_ids: [targetId] },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to assign instructor.",
        );
      }
      return "Instructor assigned.";
    },
    onSuccess: async (message) => {
      toast.success(message);
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update special group.",
      );
    },
  });

  const submitting = assignMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setFieldError(undefined);
    setErrorMessage(null);
    if (!selectedId) {
      setFieldError(
        mode === "members" ? "Select a person." : "Select an instructor.",
      );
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
        aria-labelledby="special-group-assign-title"
        onInteractOutside={(event) => {
          if (selectedId) event.preventDefault();
        }}
        className="m-auto w-full sm:max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogTitle className="sr-only">
          {mode === "members"
            ? "Add special group member"
            : "Assign instructor"}
        </DialogTitle>
        <DialogDescription className="sr-only">
          Search and assign a person to this special group.
        </DialogDescription>
        <div className="space-y-4">
          <div className="flex items-center justify-between border-b border-border-hairline pb-3">
            <h2
              id="special-group-assign-title"
              className="text-lg font-semibold text-ink-strong"
            >
              {mode === "members"
                ? "Add special group member"
                : "Assign instructor"}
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
              id={`sg-picker-${mode}`}
              label={mode === "members" ? "Person" : "Instructor"}
              value={selectedId}
              options={options}
              onQueryChange={setPersonSearch}
              isLoading={peopleQuery.isFetching}
              onChange={(nextId) => {
                setSelectedId(nextId);
                if (nextId) setFieldError(undefined);
                setErrorMessage(null);
              }}
              errorText={fieldError}
              placeholder={
                mode === "members"
                  ? "Search active person"
                  : "Search Faculty or Guest Instructor"
              }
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
                {submitting
                  ? mode === "members"
                    ? "Adding…"
                    : "Assigning…"
                  : mode === "members"
                    ? "Add member"
                    : "Assign instructor"}
              </button>
            </div>
          </form>
        </div>
      </DialogContent>
    </Dialog>
  );
}
