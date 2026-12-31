import { useMutation } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  type AcademicGroup,
  ApiRequestError,
  apiClient,
  toApiRequestError,
} from "../api/client";
import type { components } from "../api/schema";
import { AlertBanner } from "./AlertBanner";

type UpdateAcademicGroupRequest =
  components["schemas"]["UpdateAcademicGroupRequest"];

export type GroupLifecycleAction = "edit" | "close" | "reopen";

type EditableLifecycleGroup = Pick<
  AcademicGroup,
  | "id"
  | "slug"
  | "label"
  | "lifecycle_state"
  | "effective_from"
  | "effective_to"
  | "active_student_count"
>;

export interface EditGroupLifecycleDialogProps {
  group: EditableLifecycleGroup;
  businessToday?: string | undefined;
  initialAction?: GroupLifecycleAction;
  idPrefix?: string;
  onClose: () => void;
  onSuccess: (updated: AcademicGroup) => Promise<void>;
}

/** Shared native dialog for editing academic group dates and lifecycle state (close/reopen). */
export function EditGroupLifecycleDialog({
  group,
  businessToday,
  initialAction = "edit",
  idPrefix = "edit-group",
  onClose,
  onSuccess,
}: EditGroupLifecycleDialogProps) {
  const isClosed = group.lifecycle_state === "CLOSED";
  const [effectiveFrom, setEffectiveFrom] = useState(group.effective_from);
  const [effectiveTo, setEffectiveTo] = useState(group.effective_to ?? "");
  const [clearEffectiveTo, setClearEffectiveTo] = useState(() =>
    Boolean(
      initialAction === "reopen" &&
        isClosed &&
        group.effective_to &&
        businessToday &&
        group.effective_to <= businessToday,
    ),
  );
  const [closeNow, setCloseNow] = useState(
    initialAction === "close" && !isClosed,
  );
  const [reopenGroup, setReopenGroup] = useState(
    initialAction === "reopen" && isClosed,
  );
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const titleId = `${idPrefix}-title`;
  const fromId = `${idPrefix}-from`;
  const toId = `${idPrefix}-to`;

  const updateMutation = useMutation({
    mutationFn: async (body: UpdateAcademicGroupRequest) => {
      const res = await apiClient.PATCH("/api/v1/academic-groups/{slug}", {
        params: { path: { slug: group.slug } },
        body,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update academic group.",
        );
      }
      return res.data;
    },
    onSuccess: async (updated) => {
      toast.success(`Updated ${updated.label}.`);
      await onSuccess(updated);
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update academic group.",
      );
    },
  });

  const submitting = updateMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (!effectiveFrom) {
      setErrorMessage("Effective start date is required.");
      return;
    }
    if (!clearEffectiveTo && effectiveTo && effectiveTo < effectiveFrom) {
      setErrorMessage("Effective end date cannot precede start date.");
      return;
    }
    if (
      closeNow &&
      !clearEffectiveTo &&
      effectiveTo !== (group.effective_to ?? "") &&
      effectiveTo &&
      businessToday &&
      effectiveTo > businessToday
    ) {
      setErrorMessage(
        `Close date cannot be in the future when closing immediately (today is ${businessToday}).`,
      );
      return;
    }

    const body: UpdateAcademicGroupRequest = {};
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
    } else if (!isClosed && closeNow) {
      body.close_now = true;
    }

    if (Object.keys(body).length === 0) {
      onClose();
      return;
    }

    updateMutation.mutate(body);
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
        aria-labelledby={titleId}
        onInteractOutside={(event) => {
          event.preventDefault();
        }}
        className="m-auto w-full sm:max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogTitle className="sr-only">Edit group lifecycle</DialogTitle>
        <DialogDescription className="sr-only">
          Update start and end dates for this academic group.
        </DialogDescription>
        <div className="space-y-4">
          <div className="flex items-center justify-between border-b border-border-hairline pb-3">
            <div className="min-w-0">
              <h2
                id={titleId}
                className="text-lg font-semibold text-ink-strong"
              >
                Edit group lifecycle
              </h2>
              <p
                title={group.label}
                className="truncate text-xs text-ink-muted"
              >
                {group.label}
              </p>
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label="Close dialog"
              className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
            >
              <X className="h-4 w-4" aria-hidden="true" />
            </button>
          </div>

          {!isClosed && closeNow && group.active_student_count > 0 ? (
            <AlertBanner
              variant="warning"
              title="Active students remain"
              message={`${group.active_student_count} active ${group.active_student_count === 1 ? "student remains" : "students remain"} placed in this cohort. Closing marks the cohort closed without ending student placements.`}
            />
          ) : null}

          {errorMessage ? (
            <AlertBanner variant="error" message={errorMessage} />
          ) : null}

          <form onSubmit={handleSubmit} className="space-y-4" noValidate>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label
                  htmlFor={fromId}
                  className="block text-sm font-medium text-ink-strong"
                >
                  Effective from
                </label>
                <input
                  id={fromId}
                  type="date"
                  required
                  value={effectiveFrom}
                  onChange={(event) => setEffectiveFrom(event.target.value)}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                />
              </div>

              <div className="space-y-1.5">
                <label
                  htmlFor={toId}
                  className="block text-sm font-medium text-ink-strong"
                >
                  Effective to (optional)
                </label>
                <input
                  id={toId}
                  type="date"
                  disabled={clearEffectiveTo}
                  value={clearEffectiveTo ? "" : effectiveTo}
                  onChange={(event) => {
                    setClearEffectiveTo(false);
                    setEffectiveTo(event.target.value);
                  }}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong disabled:bg-surface-muted disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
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
                  <span className="font-medium">Reopen group</span>
                  <span className="block text-xs text-ink-muted">
                    Reopens the cohort to OPEN (or NOT_STARTED if the start date
                    is in the future).
                  </span>
                </span>
              </label>
            ) : (
              <label className="flex items-start gap-2 rounded-sm border border-status-amber-border bg-status-amber-soft p-3 text-sm text-status-amber-text">
                <input
                  type="checkbox"
                  checked={closeNow}
                  onChange={(event) => setCloseNow(event.target.checked)}
                  className="mt-0.5 h-4 w-4 accent-primary"
                />
                <span>
                  <span className="font-medium">Close immediately</span>
                  <span className="block text-xs">
                    Marks this {group.lifecycle_state} cohort CLOSED right now
                    without mutating student placements.
                  </span>
                </span>
              </label>
            )}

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
