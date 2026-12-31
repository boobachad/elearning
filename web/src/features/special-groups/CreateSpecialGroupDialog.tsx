import { useMutation } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import { ApiRequestError, apiClient, toApiRequestError } from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";

export function CreateSpecialGroupDialog({
  businessToday,
  onClose,
  onSuccess,
}: {
  businessToday?: string | undefined;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [effectiveFromOverride, setEffectiveFromOverride] = useState<
    string | null
  >(null);
  const [effectiveTo, setEffectiveTo] = useState("");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [nameTouched, setNameTouched] = useState(false);

  const effectiveFrom = effectiveFromOverride ?? businessToday ?? "";

  const createMutation = useMutation({
    mutationFn: async (params: {
      name: string;
      description: string | null;
      effectiveFrom: string;
      effectiveTo: string | null;
    }) => {
      const res = await apiClient.POST("/api/v1/special-groups", {
        body: {
          name: params.name,
          description: params.description,
          effective_from: params.effectiveFrom,
          effective_to: params.effectiveTo,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create special group.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(`Created ${data.name}.`);
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create special group.",
      );
    },
  });

  const submitting = createMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const trimmedName = name.trim();
    if (!trimmedName) {
      setNameTouched(true);
      setErrorMessage("Group name is required.");
      document.getElementById("special-group-name")?.focus();
      return;
    }
    if (!effectiveFrom) {
      setErrorMessage("Effective start date is required.");
      return;
    }
    if (effectiveTo && effectiveTo < effectiveFrom) {
      setErrorMessage("Effective end date cannot precede start date.");
      return;
    }

    createMutation.mutate({
      name: trimmedName,
      description: description.trim() ? description.trim() : null,
      effectiveFrom,
      effectiveTo: effectiveTo ? effectiveTo : null,
    });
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
            name.trim() !== "" ||
            description.trim() !== "" ||
            effectiveFrom.trim() !== "" ||
            effectiveTo.trim() !== "";
          if (isDirty) {
            event.preventDefault();
          }
        }}
        aria-labelledby="create-special-group-title"
        className="m-auto w-full sm:max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogTitle className="sr-only">Create special group</DialogTitle>
        <DialogDescription className="sr-only">
          Create a cross-cohort special group.
        </DialogDescription>
        <div className="space-y-4">
          <div className="flex items-center justify-between border-b border-border-hairline pb-3">
            <h2
              id="create-special-group-title"
              className="text-lg font-semibold text-ink-strong"
            >
              Create special group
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
                htmlFor="special-group-name"
                className="block text-sm font-medium text-ink-strong"
              >
                Name
              </label>
              <input
                id="special-group-name"
                type="text"
                required
                value={name}
                aria-invalid={
                  nameTouched && name.trim() === "" ? true : undefined
                }
                aria-describedby={
                  nameTouched && name.trim() === ""
                    ? "special-group-name-error"
                    : undefined
                }
                onBlur={() => setNameTouched(true)}
                onChange={(event) => setName(event.target.value)}
                placeholder="Honors Robotics Lab"
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted aria-[invalid=true]:border-status-red-border"
              />
              {nameTouched && name.trim() === "" ? (
                <p
                  id="special-group-name-error"
                  className="text-xs text-status-red-text"
                >
                  Group name is required.
                </p>
              ) : null}
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="special-group-description"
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
                id="special-group-description"
                rows={2}
                value={description}
                onChange={(event) => setDescription(event.target.value)}
                className="w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong"
              />
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label
                  htmlFor="special-group-from"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Effective from
                </label>
                <input
                  id="special-group-from"
                  type="date"
                  required
                  value={effectiveFrom}
                  onChange={(event) => {
                    setEffectiveFromOverride(event.target.value);
                  }}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                />
              </div>

              <div className="space-y-1.5">
                <label
                  htmlFor="special-group-to"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Effective to (optional)
                </label>
                <input
                  id="special-group-to"
                  type="date"
                  value={effectiveTo}
                  onChange={(event) => setEffectiveTo(event.target.value)}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                />
              </div>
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
                className="btn-tactile inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
              >
                {submitting ? "Creating…" : "Save special group"}
              </button>
            </div>
          </form>
        </div>
      </DialogContent>
    </Dialog>
  );
}
