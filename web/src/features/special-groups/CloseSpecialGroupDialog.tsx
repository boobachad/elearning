import { useMutation } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type SpecialGroupDetail,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";

export function CloseSpecialGroupDialog({
  group,
  businessToday,
  onClose,
  onSuccess,
}: {
  group: SpecialGroupDetail;
  businessToday?: string | undefined;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [closeNow, setCloseNow] = useState(true);
  const [effectiveTo, setEffectiveTo] = useState("");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const closeMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.PATCH("/api/v1/special-groups/{slug}", {
        params: { path: { slug: group.slug } },
        body: {
          close_now: closeNow,
          ...(effectiveTo ? { effective_to: effectiveTo } : {}),
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to close special group.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      toast.success(
        closeNow
          ? `Closed ${group.name}.`
          : `Scheduled close for ${group.name} on ${effectiveTo}.`,
      );
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to close special group.",
      );
    },
  });

  const submitting = closeMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (closeNow) {
      if (effectiveTo && businessToday && effectiveTo > businessToday) {
        setErrorMessage(
          `Close date cannot be in the future when closing immediately (today is ${businessToday}).`,
        );
        return;
      }
      if (effectiveTo && effectiveTo < group.effective_from) {
        setErrorMessage("Close date cannot precede effective start date.");
        return;
      }
    } else {
      if (!effectiveTo) {
        setErrorMessage(
          "Close date is required when scheduling a future close.",
        );
        return;
      }
      if (businessToday && effectiveTo <= businessToday) {
        setErrorMessage(
          `Scheduled close date must be after today (${businessToday}).`,
        );
        return;
      }
      if (effectiveTo < group.effective_from) {
        setErrorMessage("Close date cannot precede effective start date.");
        return;
      }
    }

    closeMutation.mutate();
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
          const isDirty = submitting || effectiveTo.trim() !== "" || !closeNow;
          if (isDirty) {
            event.preventDefault();
          }
        }}
        aria-labelledby="close-special-group-title"
        className="m-auto w-full sm:max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogTitle className="sr-only">Close {group.name}</DialogTitle>
        <DialogDescription className="sr-only">
          Close this special group and end new session activity.
        </DialogDescription>
        <div className="space-y-4">
          <div className="flex items-center justify-between border-b border-border-hairline pb-3">
            <h2
              id="close-special-group-title"
              className="text-lg font-semibold text-ink-strong"
            >
              Close {group.name}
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
            variant="warning"
            message="Closing this special group prevents new teaching sessions once closed without removing existing members."
          />

          {errorMessage ? (
            <AlertBanner variant="error" message={errorMessage} />
          ) : null}

          <form onSubmit={handleSubmit} className="space-y-4" noValidate>
            <fieldset className="space-y-1.5">
              <legend className="block text-sm font-medium text-ink-strong">
                Close timing
              </legend>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <label className="flex cursor-pointer items-center gap-2 rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong">
                  <input
                    type="radio"
                    name="special-group-close-timing"
                    checked={closeNow}
                    onChange={() => {
                      setCloseNow(true);
                      setErrorMessage(null);
                    }}
                    className="h-4 w-4 accent-primary"
                  />
                  <span>Close now (immediate)</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2 rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong">
                  <input
                    type="radio"
                    name="special-group-close-timing"
                    checked={!closeNow}
                    onChange={() => {
                      setCloseNow(false);
                      setErrorMessage(null);
                    }}
                    className="h-4 w-4 accent-primary"
                  />
                  <span>Schedule future close</span>
                </label>
              </div>
            </fieldset>

            <div className="space-y-1.5">
              <label
                htmlFor="close-special-group-date"
                className="block text-sm font-medium text-ink-strong"
              >
                Close date
              </label>
              <input
                id="close-special-group-date"
                type="date"
                required={!closeNow}
                value={effectiveTo}
                onChange={(event) => setEffectiveTo(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
              />
              <p className="text-xs text-ink-muted">
                {closeNow
                  ? businessToday
                    ? `Optional. Leave blank to close immediately, or choose a date on or before ${businessToday}.`
                    : "Optional. Leave blank to close immediately without setting an end date."
                  : businessToday
                    ? `Required. Must be a future date after ${businessToday}.`
                    : "Required future close date."}
              </p>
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
                className="btn-tactile inline-flex h-10 items-center justify-center rounded-sm bg-status-red-text px-4 text-sm font-medium text-surface hover:opacity-90 disabled:opacity-60"
              >
                {submitting ? "Closing…" : "Confirm close group"}
              </button>
            </div>
          </form>
        </div>
      </DialogContent>
    </Dialog>
  );
}
