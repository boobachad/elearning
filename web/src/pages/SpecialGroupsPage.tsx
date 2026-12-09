import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Plus, Search, UserPlus, X } from "lucide-react";
import { type FormEvent, useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type GroupLifecycleFilter,
  type GroupLifecycleState,
  type PersonSummary,
  type SpecialGroup,
  type SpecialGroupDetail,
  type TeachingSessionSummary,
  toApiRequestError,
  type UpdateSpecialGroupRequest,
} from "../api/client";
import type { components } from "../api/schema";
import { useAuth } from "../auth/AuthProvider";
import { canManageAcademic, canStartSession } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";
import { Combobox, type ComboboxOption } from "../components/Combobox";
import { SessionTimeline } from "../components/SessionTimeline";

type WorkspaceSummaryResponse =
  components["schemas"]["WorkspaceSummaryResponse"];

const LIFECYCLE_BADGE_CLASSES: Record<GroupLifecycleState, string> = {
  OPEN: "border-status-green-border bg-status-green-soft text-status-green-text",
  NOT_STARTED:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  CLOSED:
    "border-status-slate-border bg-status-slate-soft text-status-slate-text",
};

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

function CreateSpecialGroupDialog({
  businessToday,
  onClose,
  onSuccess,
}: {
  businessToday?: string;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [effectiveFrom, setEffectiveFrom] = useState(businessToday ?? "");
  const [fromTouched, setFromTouched] = useState(false);
  const [effectiveTo, setEffectiveTo] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  useEffect(() => {
    if (!fromTouched && !effectiveFrom && businessToday) {
      setEffectiveFrom(businessToday);
    }
  }, [businessToday, effectiveFrom, fromTouched]);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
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
    if (effectiveTo && effectiveTo < effectiveFrom) {
      setErrorMessage("Effective end date cannot precede start date.");
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/special-groups", {
        body: {
          name: trimmedName,
          description: description.trim() ? description.trim() : null,
          effective_from: effectiveFrom,
          effective_to: effectiveTo ? effectiveTo : null,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create special group.",
        );
      }
      toast.success(`Created ${res.data.name}.`);
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create special group.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="create-special-group-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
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
              onChange={(event) => setName(event.target.value)}
              placeholder="Honors Robotics Lab"
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted"
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="special-group-description"
              className="block text-sm font-medium text-ink-strong"
            >
              Description (optional)
            </label>
            <textarea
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
                  setFromTouched(true);
                  setEffectiveFrom(event.target.value);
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
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
            >
              Save special group
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function CloseSpecialGroupDialog({
  group,
  businessToday,
  onClose,
  onSuccess,
}: {
  group: SpecialGroupDetail;
  businessToday?: string;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [closeNow, setCloseNow] = useState(true);
  const [effectiveTo, setEffectiveTo] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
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

    setSubmitting(true);
    try {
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
      toast.success(
        closeNow
          ? `Closed ${group.name}.`
          : `Scheduled close for ${group.name} on ${effectiveTo}.`,
      );
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to close special group.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="close-special-group-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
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
              Close date (effective_to)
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
              className="inline-flex h-10 items-center justify-center rounded-sm bg-status-red-text px-4 text-sm font-medium text-surface hover:opacity-90 disabled:opacity-60"
            >
              Confirm close group
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function EditSpecialGroupDialog({
  group,
  businessToday,
  initialReopen,
  onClose,
  onSuccess,
}: {
  group: SpecialGroupDetail;
  businessToday?: string;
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
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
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

    setSubmitting(true);
    try {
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
      toast.success(`Updated ${res.data.name}.`);
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update special group.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="edit-special-group-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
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
                  Reopens the group to OPEN (or NOT_STARTED if the start date is
                  in the future).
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
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
            >
              Save changes
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function SpecialGroupAssignDialog({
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
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const existingMemberIds = useMemo(
    () => new Set(group.members.map((m) => m.person_id)),
    [group.members],
  );
  const existingInstructorIds = useMemo(
    () => new Set(group.instructors.map((i) => i.id)),
    [group.instructors],
  );

  const peopleQuery = useQuery({
    queryKey: ["people", "special-group-picker", mode, group.id],
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: { query: { status: "ACTIVE" } },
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
    retry: false,
  });

  const options = useMemo<ComboboxOption[]>(() => {
    return (peopleQuery.data ?? []).map((p) => ({
      value: p.id,
      label: `${p.name} (${p.email})`,
      hint: p.enrollment_number ?? p.employee_id ?? undefined,
    }));
  }, [peopleQuery.data]);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    if (!selectedId) {
      setErrorMessage(
        mode === "members" ? "Select a person." : "Select an instructor.",
      );
      return;
    }

    setSubmitting(true);
    try {
      if (mode === "members") {
        const res = await apiClient.POST(
          "/api/v1/special-groups/{slug}/members",
          {
            params: { path: { slug: group.slug } },
            body: { person_ids: [selectedId] },
          },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to add member.",
          );
        }
        toast.success("Member added.");
      } else {
        const res = await apiClient.POST(
          "/api/v1/special-groups/{slug}/instructors",
          {
            params: { path: { slug: group.slug } },
            body: { instructor_ids: [selectedId] },
          },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to assign instructor.",
          );
        }
        toast.success("Instructor assigned.");
      }
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update special group.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="special-group-assign-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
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
            onChange={setSelectedId}
            placeholder={
              mode === "members"
                ? "Search active person"
                : "Search FACULTY or GUEST_INSTRUCTOR"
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
              {mode === "members" ? "Add member" : "Assign instructor"}
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function SpecialGroupDetailView({
  slug,
  canManage,
  businessToday,
}: {
  slug: string;
  canManage: boolean;
  businessToday?: string;
}) {
  const { person } = useAuth();
  const queryClient = useQueryClient();
  const [closeOpen, setCloseOpen] = useState(false);
  const [editState, setEditState] = useState<{ reopen: boolean } | null>(null);
  const [assignMode, setAssignMode] = useState<
    "members" | "instructors" | null
  >(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);

  const detailQuery = useQuery({
    queryKey: ["special-group", slug],
    queryFn: async (): Promise<SpecialGroupDetail> => {
      const res = await apiClient.GET("/api/v1/special-groups/{slug}", {
        params: { path: { slug } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load special group.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const groupId = detailQuery.data?.id;

  const sessionsQuery = useQuery({
    queryKey: ["sessions", "special-group", groupId],
    enabled: Boolean(groupId),
    queryFn: async (): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
    }> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { special_group_id: groupId, limit: 200 } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load teaching sessions.",
        );
      }
      return {
        items: res.data.items,
        totalCount: res.data.total_count ?? res.data.items.length,
      };
    },
    retry: false,
  });

  const refreshDetail = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["special-group", slug] }),
      queryClient.invalidateQueries({ queryKey: ["special-groups"] }),
      queryClient.invalidateQueries({ queryKey: ["workspace-summary"] }),
    ]);
  };

  const handleRemoveMember = async (personId: string, name: string) => {
    setBusyId(personId);
    setActionError(null);
    try {
      const res = await apiClient.DELETE(
        "/api/v1/special-groups/{slug}/members/{personId}",
        {
          params: { path: { slug, personId } },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to remove member.",
        );
      }
      toast.success(`Removed ${name}.`);
      await refreshDetail();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to remove member.",
      );
    } finally {
      setBusyId(null);
    }
  };

  const handleRevokeInstructor = async (instructorId: string, name: string) => {
    setBusyId(instructorId);
    setActionError(null);
    try {
      const res = await apiClient.DELETE(
        "/api/v1/special-groups/{slug}/instructors/{instructorId}",
        {
          params: { path: { slug, instructorId } },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to revoke instructor.",
        );
      }
      toast.success(`Revoked ${name}.`);
      await refreshDetail();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to revoke instructor.",
      );
    } finally {
      setBusyId(null);
    }
  };

  if (detailQuery.isPending) {
    return (
      <div className="space-y-4" aria-busy="true">
        <div className="h-8 w-1/3 rounded-xs bg-surface-muted animate-pulse" />
        <div className="h-40 w-full rounded-md bg-surface-muted animate-pulse" />
      </div>
    );
  }

  if (detailQuery.error || !detailQuery.data) {
    return (
      <AlertBanner
        variant="error"
        message={
          detailQuery.error instanceof ApiRequestError
            ? detailQuery.error.message
            : "Unable to load special group."
        }
        action={
          <Link
            to="/special-groups"
            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
          >
            Back to Special Groups
          </Link>
        }
      />
    );
  }

  const group = detailQuery.data;

  return (
    <div className="space-y-6">
      <div>
        <Link
          to="/special-groups"
          className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to Special Groups</span>
        </Link>
      </div>

      <header className="flex flex-wrap items-start justify-between gap-4 border-b border-border-hairline pb-4">
        <div className="space-y-1.5">
          <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
            {group.name}
          </h1>
          {group.description ? (
            <p className="text-sm text-ink-body">{group.description}</p>
          ) : null}
          <div className="flex flex-wrap items-center gap-2.5 text-sm">
            <span
              className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${LIFECYCLE_BADGE_CLASSES[group.lifecycle_state]}`}
            >
              {group.lifecycle_state}
            </span>
            <span className="tabular-nums text-ink-muted">
              {group.effective_from} – {group.effective_to ?? "Ongoing"}
            </span>
            <span className="font-mono text-xs text-ink-muted">
              {group.anchor_id}
            </span>
          </div>
        </div>

        {canManage ? (
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => setEditState({ reopen: false })}
              className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              Edit group
            </button>
            {group.lifecycle_state === "CLOSED" ? (
              <button
                type="button"
                onClick={() => setEditState({ reopen: true })}
                className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                Reopen group
              </button>
            ) : (
              <button
                type="button"
                onClick={() => setCloseOpen(true)}
                className="inline-flex h-9 items-center rounded-sm border border-status-red-border bg-surface px-3 text-sm font-medium text-status-red-text hover:bg-status-red-soft"
              >
                Close group
              </button>
            )}
          </div>
        ) : null}
      </header>

      {actionError ? (
        <AlertBanner variant="error" message={actionError} />
      ) : null}

      <section
        aria-label="Special group teaching sessions"
        className="rounded-md border border-border-hairline bg-surface"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
          <h2 className="text-base font-semibold text-ink-strong">
            Teaching sessions (
            {sessionsQuery.data?.totalCount ??
              sessionsQuery.data?.items.length ??
              0}
            )
          </h2>

          {person &&
          canStartSession(person.active_role) &&
          group.lifecycle_state === "OPEN" ? (
            <Link
              to={`/sessions?start=1&group_type=SPECIAL&special_group_id=${encodeURIComponent(group.id)}`}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Start session</span>
            </Link>
          ) : null}
        </div>

        {sessionsQuery.error ? (
          <div className="border-t border-border-hairline p-4">
            <AlertBanner
              variant="error"
              message={
                sessionsQuery.error instanceof ApiRequestError
                  ? sessionsQuery.error.message
                  : "Unable to load teaching sessions."
              }
            />
          </div>
        ) : person ? (
          <div className="border-t border-border-hairline p-4 space-y-3">
            {sessionsQuery.data &&
            sessionsQuery.data.totalCount > sessionsQuery.data.items.length ? (
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-sm border border-border-hairline bg-surface-tint px-3.5 py-2 text-xs text-ink-strong">
                <span className="tabular-nums">
                  Showing {sessionsQuery.data.items.length} of{" "}
                  {sessionsQuery.data.totalCount} teaching sessions.
                </span>
                <Link
                  to="/sessions"
                  className="font-medium text-primary hover:underline"
                >
                  View all in Sessions
                </Link>
              </div>
            ) : null}
            <SessionTimeline
              sessions={sessionsQuery.data?.items ?? []}
              viewerRole={person.active_role}
              viewerId={person.id}
              emptyMessage="No teaching sessions recorded for this special group."
              showOpenButton
            />
          </div>
        ) : null}
      </section>

      <section
        aria-label="Special group members"
        className="rounded-md border border-border-hairline bg-surface"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
          <h2 className="text-base font-semibold text-ink-strong">
            Members ({group.members.length})
          </h2>

          {canManage ? (
            <button
              type="button"
              onClick={() => setAssignMode("members")}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Add members</span>
            </button>
          ) : null}
        </div>

        {group.members.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">
            No members assigned to this special group.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-sm">
              <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-4 py-3">
                    Member
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Institutional ID
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Joined
                  </th>
                  {canManage ? (
                    <th scope="col" className="px-4 py-3 text-right">
                      Actions
                    </th>
                  ) : null}
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {group.members.map((member) => (
                  <tr key={member.person_id} className="hover:bg-canvas">
                    <td className="px-4 py-3">
                      <Link
                        to={`/persons/${member.person_id}`}
                        className="font-medium text-primary hover:underline"
                      >
                        {member.name}
                      </Link>
                      <p className="text-xs text-ink-muted">{member.email}</p>
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-ink-strong">
                      {member.enrollment_number ?? member.employee_id ?? "—"}
                    </td>
                    <td className="px-4 py-3 tabular-nums text-ink-muted">
                      {member.joined_at.slice(0, 10)}
                    </td>
                    {canManage ? (
                      <td className="px-4 py-3 text-right">
                        <button
                          type="button"
                          disabled={busyId === member.person_id}
                          aria-label={`Remove ${member.name}`}
                          onClick={() => {
                            void handleRemoveMember(
                              member.person_id,
                              member.name,
                            );
                          }}
                          className="inline-flex h-8 items-center rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
                        >
                          Remove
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

      <section
        aria-label="Special group instructors"
        className="rounded-md border border-border-hairline bg-surface"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
          <h2 className="text-base font-semibold text-ink-strong">
            Allocated instructors ({group.instructors.length})
          </h2>

          {canManage ? (
            <button
              type="button"
              onClick={() => setAssignMode("instructors")}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              <UserPlus className="h-4 w-4" aria-hidden="true" />
              <span>Assign instructor</span>
            </button>
          ) : null}
        </div>

        {group.instructors.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">
            No instructors allocated to this special group.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-sm">
              <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-4 py-3">
                    Instructor
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Employee ID
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Allocated
                  </th>
                  {canManage ? (
                    <th scope="col" className="px-4 py-3 text-right">
                      Actions
                    </th>
                  ) : null}
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {group.instructors.map((inst) => (
                  <tr key={inst.id} className="hover:bg-canvas">
                    <td className="px-4 py-3">
                      <Link
                        to={`/persons/${inst.id}`}
                        className="font-medium text-primary hover:underline"
                      >
                        {inst.name}
                      </Link>
                      <p className="text-xs text-ink-muted">{inst.email}</p>
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-ink-strong">
                      {inst.employee_id ?? "—"}
                    </td>
                    <td className="px-4 py-3 tabular-nums text-ink-muted">
                      {inst.allocated_at.slice(0, 10)}
                    </td>
                    {canManage ? (
                      <td className="px-4 py-3 text-right">
                        <button
                          type="button"
                          disabled={busyId === inst.id}
                          aria-label={`Revoke ${inst.name}`}
                          onClick={() => {
                            void handleRevokeInstructor(inst.id, inst.name);
                          }}
                          className="inline-flex h-8 items-center rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
                        >
                          Revoke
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

      {closeOpen ? (
        <CloseSpecialGroupDialog
          group={group}
          businessToday={businessToday}
          onClose={() => setCloseOpen(false)}
          onSuccess={refreshDetail}
        />
      ) : null}

      {editState ? (
        <EditSpecialGroupDialog
          group={group}
          businessToday={businessToday}
          initialReopen={editState.reopen}
          onClose={() => setEditState(null)}
          onSuccess={refreshDetail}
        />
      ) : null}

      {assignMode ? (
        <SpecialGroupAssignDialog
          mode={assignMode}
          group={group}
          onClose={() => setAssignMode(null)}
          onSuccess={refreshDetail}
        />
      ) : null}
    </div>
  );
}

/** Special groups directory and detail workspace supporting membership and instructor allocations. */
export function SpecialGroupsPage() {
  const { slug } = useParams<{ slug?: string }>();
  const { person } = useAuth();
  const queryClient = useQueryClient();

  const [searchQuery, setSearchQuery] = useState("");
  const [lifecycle, setLifecycle] = useState<GroupLifecycleFilter>("ALL");
  const [createOpen, setCreateOpen] = useState(false);

  const canManage = person ? canManageAcademic(person.active_role) : false;
  const trimmedSearch = searchQuery.trim();

  const workspaceSummaryQuery = useQuery({
    queryKey: ["workspace-summary"],
    queryFn: async (): Promise<WorkspaceSummaryResponse> => {
      const res = await apiClient.GET("/api/v1/workspace-summary");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load workspace summary.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const businessToday = workspaceSummaryQuery.data?.business_today;

  const listQuery = useQuery({
    queryKey: ["special-groups", "list", lifecycle, trimmedSearch],
    enabled: !slug,
    queryFn: async (): Promise<SpecialGroup[]> => {
      const res = await apiClient.GET("/api/v1/special-groups", {
        params: {
          query: {
            lifecycle: lifecycle === "ALL" ? undefined : lifecycle,
            q: trimmedSearch || undefined,
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load special groups.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  if (slug) {
    return (
      <SpecialGroupDetailView
        slug={slug}
        canManage={canManage}
        businessToday={businessToday}
      />
    );
  }

  const groups = listQuery.data ?? [];

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
          Special groups
        </h1>

        {canManage ? (
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            <span>Create special group</span>
          </button>
        ) : null}
      </header>

      <section
        aria-label="Filter special groups"
        className="flex flex-col gap-4 rounded-md border border-border-hairline bg-surface p-4 sm:flex-row sm:items-end"
      >
        <div className="flex-1 space-y-1.5">
          <label
            htmlFor="special-groups-search"
            className="block text-sm font-medium text-ink-strong"
          >
            Search special groups
          </label>
          <div className="relative">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
              aria-hidden="true"
            />
            <input
              id="special-groups-search"
              type="search"
              value={searchQuery}
              onChange={(event) => setSearchQuery(event.target.value)}
              placeholder="Search name or description"
              className="h-10 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted"
            />
          </div>
        </div>

        <div className="w-full space-y-1.5 sm:w-48">
          <label
            htmlFor="special-groups-lifecycle"
            className="block text-sm font-medium text-ink-strong"
          >
            Lifecycle
          </label>
          <select
            id="special-groups-lifecycle"
            value={lifecycle}
            onChange={(event) =>
              setLifecycle(event.target.value as GroupLifecycleFilter)
            }
            className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
          >
            <option value="ALL">All</option>
            <option value="OPEN">OPEN</option>
            <option value="NOT_STARTED">NOT_STARTED</option>
            <option value="CLOSED">CLOSED</option>
          </select>
        </div>
      </section>

      {listQuery.error ? (
        <AlertBanner
          variant="error"
          message={
            listQuery.error instanceof ApiRequestError
              ? listQuery.error.message
              : "Unable to load special groups."
          }
        />
      ) : null}

      <section
        aria-label="Special groups list"
        className="rounded-md border border-border-hairline bg-surface"
      >
        {listQuery.isPending ? (
          <div className="space-y-3 p-4" aria-busy="true">
            <div className="h-6 w-1/3 rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse" />
          </div>
        ) : groups.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">
            No special groups available for the selected filters.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-sm">
              <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-4 py-3">
                    Special group
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Effective window
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Lifecycle
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {groups.map((sg) => (
                  <tr key={sg.id} className="hover:bg-canvas">
                    <td className="px-4 py-3">
                      <Link
                        to={`/special-groups/${sg.slug}`}
                        className="font-medium text-primary hover:underline"
                      >
                        {sg.name}
                      </Link>
                      {sg.description ? (
                        <p className="text-xs text-ink-muted">
                          {sg.description}
                        </p>
                      ) : null}
                    </td>
                    <td className="px-4 py-3 tabular-nums text-ink-body">
                      {sg.effective_from} – {sg.effective_to ?? "Ongoing"}
                    </td>
                    <td className="px-4 py-3">
                      <span
                        className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${LIFECYCLE_BADGE_CLASSES[sg.lifecycle_state]}`}
                      >
                        {sg.lifecycle_state}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {createOpen ? (
        <CreateSpecialGroupDialog
          businessToday={businessToday}
          onClose={() => setCreateOpen(false)}
          onSuccess={async () => {
            await Promise.all([
              queryClient.invalidateQueries({ queryKey: ["special-groups"] }),
              queryClient.invalidateQueries({
                queryKey: ["workspace-summary"],
              }),
            ]);
          }}
        />
      ) : null}
    </div>
  );
}
