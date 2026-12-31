import { useMutation } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type SpecialGroupDetail,
  toApiRequestError,
  type UpdateSpecialGroupRequest,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";

export function EditSpecialGroupDialog({
  group,
  businessToday,
  initialReopen,
  onClose,
  onSuccess,
}: {
  group: SpecialGroupDetail;
  businessToday?: string | undefined;
  initialReopen: boolean;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const isClosed = group.lifecycle_state === "CLOSED";
  const [name, setName] = useState(group.name);
  const [description, setDescription] = useState(group.description ?? "");
  const [clearDescription, setClearDescription] = useState(false);
  const [effectiveFrom, setEffectiveFrom] = useState(group.effective_from);
  const [effectiveTo, setEffectiveTo] = useState(group.effective_to ?? "");
  const [clearEffectiveTo, setClearEffectiveTo] = useState(() =>
    Boolean(
      initialReopen &&
        isClosed &&
        group.effective_to &&
        (!businessToday || group.effective_to <= businessToday),
    ),
  );
  const [reopenGroup, setReopenGroup] = useState(initialReopen && isClosed);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const editMutation = useMutation({
    mutationFn: async (body: UpdateSpecialGroupRequest) => {
      const res = await apiClient.PATCH("/api/v1/special-groups/{slug}", {
        params: { path: { slug: group.slug } },
        body,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update special group.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(`Updated ${data.name}.`);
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

  const submitting = editMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const trimmedName = name.trim();
    if (!trimmedName) {
      setErrorMessage("Group name is required.");
      return;
    }
    if (!effectiveFrom) {
      setErrorMessage("Effective start date is required.");
      return;
    }
    if (!clearEffectiveTo && effectiveTo && effectiveTo < effectiveFrom) {
      setErrorMessage("Effective end date cannot precede start date.");
      return;
    }

    const body: UpdateSpecialGroupRequest = {};
    if (trimmedName !== group.name) {
      body.name = trimmedName;
    }
    const trimmedDescription = description.trim();
    if (clearDescription) {
      if (group.description) {
        body.clear_description = true;
      }
    } else if (trimmedDescription !== (group.description ?? "")) {
      if (trimmedDescription) {
        body.description = trimmedDescription;
      } else {
        body.clear_description = true;
      }
    }
    if (effectiveFrom !== group.effective_from) {
      body.effective_from = effectiveFrom;
    }
    if (clearEffectiveTo) {
      body.clear_effective_to = true;
    } else if (effectiveTo !== (group.effective_to ?? "")) {
      if (effectiveTo) {
        body.effective_to = effectiveTo;
      } else {
        body.clear_effective_to = true;
      }
    }
    if (isClosed && reopenGroup) {
      body.clear_closed_at = true;
    }

    if (Object.keys(body).length === 0) {
      onClose();
      return;
    }

    editMutation.mutate(body);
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
          const isDirty =
            submitting ||
            name.trim() !== group.name ||
            description.trim() !== (group.description ?? "") ||
            reopenGroup;
          if (isDirty) {
            event.preventDefault();
          }
        }}
        aria-labelledby="edit-special-group-title"
        className="m-auto w-full sm:max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogTitle className="sr-only">Edit special group</DialogTitle>
        <DialogDescription className="sr-only">
          Update metadata for this special group.
        </DialogDescription>
        <div className="space-y-4">
          <div className="flex items-center justify-between border-b border-border-hairline pb-3">
            <h2
              id="edit-special-group-title"
              className="text-lg font-semibold text-ink-strong"
            >
              Edit special group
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
                htmlFor="edit-special-group-name"
                className="block text-sm font-medium text-ink-strong"
              >
                Name
              </label>
              <input
                id="edit-special-group-name"
                type="text"
                required
                value={name}
                onChange={(event) => setName(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
              />
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="edit-special-group-description"
                className="block text-sm font-medium text-ink-strong"
              >
                Description (optional)
              </label>
              <textarea
                onKeyDown={(event) => {
                  if (
                    (event.metaKey || event.ctrlKey) &&
                    event.key === "Enter" &&
                    !event.nativeEvent.isComposing &&
                    event.keyCode !== 229
                  ) {
                    event.preventDefault();
                    event.currentTarget.form?.requestSubmit();
                  }
                }}
                id="edit-special-group-description"
                rows={2}
                disabled={clearDescription}
                value={clearDescription ? "" : description}
                onChange={(event) => {
                  setClearDescription(false);
                  setDescription(event.target.value);
                }}
                className="w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong disabled:bg-surface-muted disabled:opacity-60"
              />
              {group.description ? (
                <label className="flex items-center gap-2 text-sm text-ink-strong">
                  <input
                    type="checkbox"
                    checked={clearDescription}
                    onChange={(event) =>
                      setClearDescription(event.target.checked)
                    }
                    className="h-4 w-4 accent-primary"
                  />
                  <span>Clear description</span>
                </label>
              ) : null}
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label
                  htmlFor="edit-special-group-from"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Effective from
                </label>
                <input
                  id="edit-special-group-from"
                  type="date"
                  required
                  value={effectiveFrom}
                  onChange={(event) => setEffectiveFrom(event.target.value)}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                />
              </div>

              <div className="space-y-1.5">
                <label
                  htmlFor="edit-special-group-to"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Effective to (optional)
                </label>
                <input
                  id="edit-special-group-to"
                  type="date"
                  disabled={clearEffectiveTo}
                  value={clearEffectiveTo ? "" : effectiveTo}
                  onChange={(event) => {
                    setClearEffectiveTo(false);
                    setEffectiveTo(event.target.value);
                  }}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong disabled:bg-surface-muted disabled:opacity-60"
                />
              </div>
            </div>

            <label className="flex items-center gap-2 text-sm text-ink-strong">
              <input
                type="checkbox"
                checked={clearEffectiveTo}
                onChange={(event) => setClearEffectiveTo(event.target.checked)}
                className="h-4 w-4 accent-primary"
              />
              <span>Clear effective end date (set ongoing)</span>
            </label>

            {isClosed ? (
              <label className="flex items-start gap-2 rounded-sm border border-border-hairline bg-canvas-well p-3 text-sm text-ink-strong">
                <input
                  type="checkbox"
                  checked={reopenGroup}
                  onChange={(event) => {
                    const nextReopen = event.target.checked;
                    setReopenGroup(nextReopen);
                    if (
                      nextReopen &&
                      group.effective_to &&
                      businessToday &&
                      group.effective_to <= businessToday
                    ) {
                      setClearEffectiveTo(true);
                    }
                  }}
                  className="mt-0.5 h-4 w-4 accent-primary"
                />
                <span>
                  <span className="font-medium">Reopen special group</span>
                  <span className="block text-xs text-ink-muted">
                    Reopens the group to Open (or Not started if the start date
                    is in the future).
                  </span>
                </span>
              </label>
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
                disabled={submitting}
                className="btn-tactile inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
              >
                {submitting ? "Saving…" : "Save changes"}
              </button>
            </div>
          </form>
        </div>
      </DialogContent>
    </Dialog>
  );
}
