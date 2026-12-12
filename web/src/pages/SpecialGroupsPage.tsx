import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  ArrowRightLeft,
  Plus,
  RefreshCw,
  Search,
  Upload,
  UserPlus,
  X,
} from "lucide-react";
import {
  type ChangeEvent,
  type FormEvent,
  useEffect,
  useMemo,
  useState,
} from "react";
import { Link, useParams } from "react-router-dom";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type GroupLifecycleFilter,
  type GroupLifecycleState,
  type PersonSummary,
  type PreviewSpecialGroupRosterOverhaulRequest,
  type PreviewSpecialGroupRosterOverhaulResponse,
  type SpecialGroup,
  type SpecialGroupDetail,
  type SpecialGroupRosterRowError,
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

type OverhaulMode = "target_rosters" | "delta";
type DeltaOpType = "ADD" | "REMOVE" | "MOVE";

interface TargetRosterDraft {
  key: string;
  specialGroupId: string;
  rawIdentifiers: string;
}

interface QueuedDeltaOp {
  key: string;
  opType: DeltaOpType;
  personId: string;
  personLabel: string;
  specialGroupId?: string;
  fromSpecialGroupId?: string;
  toSpecialGroupId?: string;
}

function parseIdentifiersText(raw: string): string[] {
  return raw
    .split(/[\r\n,]+/)
    .map((token) => token.trim())
    .filter((token) => token.length > 0);
}

function parseCsvRosterText(csvText: string): string[] {
  const lines = csvText
    .replace(/^\uFEFF/, "")
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
  if (lines.length === 0) {
    return [];
  }

  const splitRow = (line: string): string[] => {
    const cells: string[] = [];
    let current = "";
    let inQuotes = false;
    for (let i = 0; i < line.length; i += 1) {
      const ch = line[i];
      if (ch === '"') {
        if (inQuotes && line[i + 1] === '"') {
          current += '"';
          i += 1;
        } else {
          inQuotes = !inQuotes;
        }
      } else if (ch === "," && !inQuotes) {
        cells.push(current.trim());
        current = "";
      } else {
        current += ch;
      }
    }
    cells.push(current.trim());
    return cells;
  };

  const firstCells = splitRow(lines[0]).map((cell) => cell.toLowerCase());
  const headerIdx = firstCells.findIndex((cell) =>
    ["identifier", "email", "enrollment_number", "employee_id"].includes(cell),
  );
  const colIndex = Math.max(headerIdx, 0);
  const startRow = headerIdx >= 0 ? 1 : 0;

  const out: string[] = [];
  for (let i = startRow; i < lines.length; i += 1) {
    const cells = splitRow(lines[i]);
    const val = (cells[colIndex] ?? "").trim();
    if (val) {
      out.push(val);
    }
  }
  return out;
}

function extractRowErrorsFromDetails(
  details: Record<string, unknown> | null,
): SpecialGroupRosterRowError[] {
  if (!details || !Array.isArray(details.row_errors)) {
    return [];
  }
  const out: SpecialGroupRosterRowError[] = [];
  for (const item of details.row_errors) {
    if (typeof item !== "object" || item === null) {
      continue;
    }
    const rec = item as Record<string, unknown>;
    const errorCode =
      typeof rec.error_code === "string" ? rec.error_code : "BAD_REQUEST";
    const errorMessage =
      typeof rec.error_message === "string"
        ? rec.error_message
        : "Validation error";
    out.push({
      special_group_id:
        typeof rec.special_group_id === "string" ? rec.special_group_id : null,
      identifier: typeof rec.identifier === "string" ? rec.identifier : null,
      row_index: typeof rec.row_index === "number" ? rec.row_index : null,
      error_code: errorCode,
      error_message: errorMessage,
    });
  }
  return out;
}

function SpecialGroupRosterOverhaulPanel({
  groups,
  initialGroupId,
  onClose,
  onApplied,
}: {
  groups: SpecialGroup[];
  initialGroupId?: string;
  onClose: () => void;
  onApplied: () => Promise<void>;
}) {
  const [mode, setMode] = useState<OverhaulMode>("target_rosters");
  const [snapshots, setSnapshots] = useState<TargetRosterDraft[]>(() => [
    {
      key: "snap-1",
      specialGroupId: initialGroupId ?? groups[0]?.id ?? "",
      rawIdentifiers: "",
    },
  ]);

  const [deltaOpType, setDeltaOpType] = useState<DeltaOpType>("ADD");
  const [deltaPersonId, setDeltaPersonId] = useState("");
  const [deltaGroupId, setDeltaGroupId] = useState(
    initialGroupId ?? groups[0]?.id ?? "",
  );
  const [deltaFromGroupId, setDeltaFromGroupId] = useState(
    initialGroupId ?? groups[0]?.id ?? "",
  );
  const [deltaToGroupId, setDeltaToGroupId] = useState(groups[1]?.id ?? "");
  const [queuedOps, setQueuedOps] = useState<QueuedDeltaOp[]>([]);

  const [preview, setPreview] =
    useState<PreviewSpecialGroupRosterOverhaulResponse | null>(null);
  const [lastPreviewBody, setLastPreviewBody] =
    useState<PreviewSpecialGroupRosterOverhaulRequest | null>(null);
  const [serverRowErrors, setServerRowErrors] = useState<
    SpecialGroupRosterRowError[]
  >([]);
  const [revisionConflict, setRevisionConflict] = useState<string | null>(null);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [applyLoading, setApplyLoading] = useState(false);

  const groupNameById = useMemo(() => {
    const map = new Map<string, string>();
    for (const g of groups) {
      map.set(g.id, g.name);
    }
    return map;
  }, [groups]);

  const peopleQuery = useQuery({
    queryKey: ["people", "special-group-overhaul"],
    enabled: mode === "delta",
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load people directory.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const personOptions = useMemo<ComboboxOption[]>(() => {
    return (peopleQuery.data ?? [])
      .filter((p) => deltaOpType === "REMOVE" || p.account_status === "ACTIVE")
      .map((p) => ({
        value: p.id,
        label: `${p.name} (${p.email})`,
        hint:
          p.account_status === "DEACTIVATED"
            ? `${p.enrollment_number ?? p.employee_id ?? "ID"} · DEACTIVATED`
            : (p.enrollment_number ?? p.employee_id ?? undefined),
      }));
  }, [peopleQuery.data, deltaOpType]);

  const invalidatePreviewState = () => {
    setPreview(null);
    setLastPreviewBody(null);
    setServerRowErrors([]);
    setRevisionConflict(null);
  };

  const handleCsvUpload = async (
    snapKey: string,
    event: ChangeEvent<HTMLInputElement>,
  ) => {
    const file = event.target.files?.[0];
    if (!file) {
      return;
    }
    try {
      const text = await file.text();
      const parsed = parseCsvRosterText(text);
      setSnapshots((prev) =>
        prev.map((s) =>
          s.key === snapKey ? { ...s, rawIdentifiers: parsed.join("\n") } : s,
        ),
      );
      invalidatePreviewState();
    } catch {
      setErrorMessage("Unable to read uploaded CSV file.");
    } finally {
      event.target.value = "";
    }
  };

  const handleQueueDeltaOp = () => {
    setErrorMessage(null);
    if (!deltaPersonId) {
      setErrorMessage("Select a person to queue an operation.");
      return;
    }
    const personLabel =
      personOptions.find((opt) => opt.value === deltaPersonId)?.label ??
      deltaPersonId;

    if (deltaOpType === "MOVE") {
      if (!deltaFromGroupId || !deltaToGroupId) {
        setErrorMessage("Select both source and target special groups.");
        return;
      }
      if (deltaFromGroupId === deltaToGroupId) {
        setErrorMessage("Source and target special groups must differ.");
        return;
      }
      setQueuedOps((prev) => [
        ...prev,
        {
          key: `op-${Date.now()}-${prev.length}`,
          opType: "MOVE",
          personId: deltaPersonId,
          personLabel,
          fromSpecialGroupId: deltaFromGroupId,
          toSpecialGroupId: deltaToGroupId,
        },
      ]);
    } else {
      if (!deltaGroupId) {
        setErrorMessage("Select a target special group.");
        return;
      }
      setQueuedOps((prev) => [
        ...prev,
        {
          key: `op-${Date.now()}-${prev.length}`,
          opType: deltaOpType,
          personId: deltaPersonId,
          personLabel,
          specialGroupId: deltaGroupId,
        },
      ]);
    }
    setDeltaPersonId("");
    invalidatePreviewState();
  };

  const buildPreviewRequest =
    (): PreviewSpecialGroupRosterOverhaulRequest | null => {
      if (mode === "target_rosters") {
        const validSnapshots = snapshots.filter((s) => s.specialGroupId);
        if (validSnapshots.length === 0) {
          setErrorMessage("Select at least one target special group.");
          return null;
        }
        return {
          target_rosters: validSnapshots.map((s) => ({
            special_group_id: s.specialGroupId,
            identifiers: parseIdentifiersText(s.rawIdentifiers),
          })),
        };
      }

      if (queuedOps.length === 0) {
        setErrorMessage("Queue at least one operation before previewing.");
        return null;
      }
      const adds = queuedOps
        .filter((op) => op.opType === "ADD" && op.specialGroupId)
        .map((op) => ({
          special_group_id: op.specialGroupId as string,
          person_id: op.personId,
        }));
      const removes = queuedOps
        .filter((op) => op.opType === "REMOVE" && op.specialGroupId)
        .map((op) => ({
          special_group_id: op.specialGroupId as string,
          person_id: op.personId,
        }));
      const moves = queuedOps
        .filter(
          (op) =>
            op.opType === "MOVE" &&
            op.fromSpecialGroupId &&
            op.toSpecialGroupId,
        )
        .map((op) => ({
          person_id: op.personId,
          from_special_group_id: op.fromSpecialGroupId as string,
          to_special_group_id: op.toSpecialGroupId as string,
        }));

      const req: PreviewSpecialGroupRosterOverhaulRequest = {};
      if (adds.length > 0) {
        req.adds = adds;
      }
      if (removes.length > 0) {
        req.removes = removes;
      }
      if (moves.length > 0) {
        req.moves = moves;
      }
      return req;
    };

  const runPreview = async (
    explicitBody?: PreviewSpecialGroupRosterOverhaulRequest,
  ) => {
    setErrorMessage(null);
    setServerRowErrors([]);
    setRevisionConflict(null);

    const body = explicitBody ?? buildPreviewRequest();
    if (!body) {
      return;
    }

    setPreviewLoading(true);
    try {
      const res = await apiClient.POST(
        "/api/v1/special-groups/roster-overhaul/preview",
        { body },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to preview special group roster overhaul.",
        );
      }
      setLastPreviewBody(body);
      setPreview(res.data);
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to preview special group roster overhaul.",
      );
    } finally {
      setPreviewLoading(false);
    }
  };

  const handleApply = async () => {
    if (!preview || !lastPreviewBody) {
      return;
    }
    setErrorMessage(null);
    setServerRowErrors([]);
    setRevisionConflict(null);
    setApplyLoading(true);
    try {
      const res = await apiClient.POST(
        "/api/v1/special-groups/roster-overhaul/apply",
        {
          body: {
            ...lastPreviewBody,
            expected_revision: preview.revision,
          },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to apply special group roster overhaul.",
        );
      }
      toast.success(
        `Applied overhaul: +${res.data.applied_adds} added, -${res.data.applied_removes} removed, ${res.data.applied_moves} moved.`,
      );
      setQueuedOps([]);
      invalidatePreviewState();
      await onApplied();
    } catch (err) {
      if (err instanceof ApiRequestError) {
        if (err.status === 409 || err.code === "REVISION_CONFLICT") {
          setRevisionConflict(err.message);
        } else {
          const detailsErrors = extractRowErrorsFromDetails(err.details);
          if (detailsErrors.length > 0) {
            setServerRowErrors(detailsErrors);
          }
          setErrorMessage(err.message);
        }
      } else {
        setErrorMessage("Unable to apply special group roster overhaul.");
      }
    } finally {
      setApplyLoading(false);
    }
  };

  const activeRowErrors =
    serverRowErrors.length > 0 ? serverRowErrors : (preview?.row_errors ?? []);

  return (
    <section
      aria-label="Bulk roster overhaul"
      className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
    >
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-border-hairline pb-3">
        <div className="space-y-1">
          <h2 className="text-base font-semibold text-ink-strong">
            Bulk roster overhaul
          </h2>
          <p className="text-xs text-ink-muted">
            Preview multi-group roster snapshots or explicit add, remove, and
            move operations before applying atomically.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex rounded-sm border border-border-hairline bg-surface-muted p-0.5">
            <button
              type="button"
              onClick={() => {
                setMode("target_rosters");
                setErrorMessage(null);
                invalidatePreviewState();
              }}
              className={`rounded-xs px-3 py-1.5 text-xs font-medium ${
                mode === "target_rosters"
                  ? "bg-surface text-ink-strong shadow-control"
                  : "text-ink-muted hover:text-ink-strong"
              }`}
            >
              Target rosters
            </button>
            <button
              type="button"
              onClick={() => {
                setMode("delta");
                setErrorMessage(null);
                invalidatePreviewState();
              }}
              className={`rounded-xs px-3 py-1.5 text-xs font-medium ${
                mode === "delta"
                  ? "bg-surface text-ink-strong shadow-control"
                  : "text-ink-muted hover:text-ink-strong"
              }`}
            >
              Delta operations
            </button>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close bulk roster overhaul"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
      </div>

      {errorMessage ? (
        <AlertBanner variant="error" message={errorMessage} />
      ) : null}

      {revisionConflict ? (
        <AlertBanner
          variant="warning"
          title="Revision conflict detected"
          message={revisionConflict}
          action={
            <button
              type="button"
              disabled={previewLoading}
              onClick={() => {
                void runPreview(lastPreviewBody ?? undefined);
              }}
              className="inline-flex h-8 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60"
            >
              <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Refresh preview</span>
            </button>
          }
        />
      ) : null}

      {mode === "target_rosters" ? (
        <div className="space-y-4">
          {snapshots.map((snap, idx) => (
            <div
              key={snap.key}
              className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-4"
            >
              <div className="flex flex-wrap items-end justify-between gap-3">
                <div className="min-w-56 flex-1 space-y-1.5">
                  <label
                    htmlFor={`overhaul-target-group-${snap.key}`}
                    className="block text-sm font-medium text-ink-strong"
                  >
                    {idx === 0
                      ? "Target special group"
                      : `Target special group ${idx + 1}`}
                  </label>
                  <select
                    id={`overhaul-target-group-${snap.key}`}
                    value={snap.specialGroupId}
                    onChange={(event) => {
                      const nextId = event.target.value;
                      setSnapshots((prev) =>
                        prev.map((item) =>
                          item.key === snap.key
                            ? { ...item, specialGroupId: nextId }
                            : item,
                        ),
                      );
                      invalidatePreviewState();
                    }}
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                  >
                    <option value="">Select special group...</option>
                    {groups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name} ({g.lifecycle_state})
                      </option>
                    ))}
                  </select>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <label
                    htmlFor={`overhaul-csv-${snap.key}`}
                    className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                  >
                    <Upload className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Upload CSV</span>
                    <input
                      id={`overhaul-csv-${snap.key}`}
                      type="file"
                      accept=".csv,text/csv,text/plain"
                      onChange={(event) => {
                        void handleCsvUpload(snap.key, event);
                      }}
                      className="sr-only"
                    />
                  </label>
                  {snapshots.length > 1 ? (
                    <button
                      type="button"
                      onClick={() => {
                        setSnapshots((prev) =>
                          prev.filter((item) => item.key !== snap.key),
                        );
                        invalidatePreviewState();
                      }}
                      className="inline-flex h-9 items-center rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft"
                    >
                      Remove group
                    </button>
                  ) : null}
                </div>
              </div>

              <div className="space-y-1.5">
                <label
                  htmlFor={`overhaul-identifiers-${snap.key}`}
                  className="block text-sm font-medium text-ink-strong"
                >
                  {idx === 0
                    ? "Identifiers (email, enrollment number, or employee ID)"
                    : `Identifiers ${idx + 1}`}
                </label>
                <textarea
                  id={`overhaul-identifiers-${snap.key}`}
                  rows={4}
                  value={snap.rawIdentifiers}
                  onChange={(event) => {
                    const nextRaw = event.target.value;
                    setSnapshots((prev) =>
                      prev.map((item) =>
                        item.key === snap.key
                          ? { ...item, rawIdentifiers: nextRaw }
                          : item,
                      ),
                    );
                    invalidatePreviewState();
                  }}
                  placeholder="One identifier per line or comma-separated"
                  className="w-full rounded-sm border border-border-control bg-surface px-3 py-2 font-mono text-xs text-ink-strong placeholder:text-ink-muted"
                />
              </div>
            </div>
          ))}

          <div>
            <button
              type="button"
              onClick={() => {
                setSnapshots((prev) => [
                  ...prev,
                  {
                    key: `snap-${Date.now()}-${prev.length}`,
                    specialGroupId: "",
                    rawIdentifiers: "",
                  },
                ]);
              }}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
            >
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Add target group</span>
            </button>
          </div>
        </div>
      ) : (
        <div className="space-y-4">
          <div className="grid grid-cols-1 gap-3 rounded-sm border border-border-hairline bg-canvas-well p-4 md:grid-cols-12 md:items-end">
            <div className="space-y-1.5 md:col-span-2">
              <label
                htmlFor="overhaul-delta-op-type"
                className="block text-sm font-medium text-ink-strong"
              >
                Operation type
              </label>
              <select
                id="overhaul-delta-op-type"
                value={deltaOpType}
                onChange={(event) => {
                  setDeltaOpType(event.target.value as DeltaOpType);
                  setDeltaPersonId("");
                }}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
              >
                <option value="ADD">Add</option>
                <option value="REMOVE">Remove</option>
                <option value="MOVE">Move</option>
              </select>
            </div>

            <div className="md:col-span-4">
              <Combobox
                id="overhaul-delta-person"
                label="Person"
                value={deltaPersonId}
                options={personOptions}
                onChange={setDeltaPersonId}
                placeholder="Search person by name or email"
              />
            </div>

            {deltaOpType === "MOVE" ? (
              <>
                <div className="space-y-1.5 md:col-span-2">
                  <label
                    htmlFor="overhaul-delta-from"
                    className="block text-sm font-medium text-ink-strong"
                  >
                    From special group
                  </label>
                  <select
                    id="overhaul-delta-from"
                    value={deltaFromGroupId}
                    onChange={(event) =>
                      setDeltaFromGroupId(event.target.value)
                    }
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                  >
                    <option value="">Select source...</option>
                    {groups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="space-y-1.5 md:col-span-2">
                  <label
                    htmlFor="overhaul-delta-to"
                    className="block text-sm font-medium text-ink-strong"
                  >
                    To special group
                  </label>
                  <select
                    id="overhaul-delta-to"
                    value={deltaToGroupId}
                    onChange={(event) => setDeltaToGroupId(event.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                  >
                    <option value="">Select target...</option>
                    {groups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name}
                      </option>
                    ))}
                  </select>
                </div>
              </>
            ) : (
              <div className="space-y-1.5 md:col-span-4">
                <label
                  htmlFor="overhaul-delta-group"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Target special group
                </label>
                <select
                  id="overhaul-delta-group"
                  value={deltaGroupId}
                  onChange={(event) => setDeltaGroupId(event.target.value)}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                >
                  <option value="">Select group...</option>
                  {groups.map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.name}
                    </option>
                  ))}
                </select>
              </div>
            )}

            <div className="md:col-span-2">
              <button
                type="button"
                onClick={handleQueueDeltaOp}
                className="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                <Plus className="h-4 w-4" aria-hidden="true" />
                <span>Queue operation</span>
              </button>
            </div>
          </div>

          {queuedOps.length > 0 ? (
            <div className="overflow-x-auto rounded-sm border border-border-hairline">
              <table className="w-full border-collapse text-left text-xs">
                <thead className="bg-surface-muted font-semibold uppercase tracking-wide text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-3 py-2">
                      Operation
                    </th>
                    <th scope="col" className="px-3 py-2">
                      Person
                    </th>
                    <th scope="col" className="px-3 py-2">
                      Groups
                    </th>
                    <th scope="col" className="px-3 py-2 text-right">
                      Action
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {queuedOps.map((op) => (
                    <tr key={op.key}>
                      <td className="px-3 py-2 font-mono font-medium text-ink-strong">
                        {op.opType}
                      </td>
                      <td className="px-3 py-2 text-ink-body">
                        {op.personLabel}
                      </td>
                      <td className="px-3 py-2 text-ink-body">
                        {op.opType === "MOVE" ? (
                          <span className="inline-flex items-center gap-1.5">
                            <span>
                              {groupNameById.get(op.fromSpecialGroupId ?? "") ??
                                op.fromSpecialGroupId}
                            </span>
                            <ArrowRightLeft
                              className="h-3 w-3 text-ink-muted"
                              aria-hidden="true"
                            />
                            <span>
                              {groupNameById.get(op.toSpecialGroupId ?? "") ??
                                op.toSpecialGroupId}
                            </span>
                          </span>
                        ) : (
                          (groupNameById.get(op.specialGroupId ?? "") ??
                          op.specialGroupId)
                        )}
                      </td>
                      <td className="px-3 py-2 text-right">
                        <button
                          type="button"
                          onClick={() => {
                            setQueuedOps((prev) =>
                              prev.filter((item) => item.key !== op.key),
                            );
                            invalidatePreviewState();
                          }}
                          className="font-medium text-status-red-text hover:underline"
                        >
                          Remove
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : null}
        </div>
      )}

      <div className="flex flex-wrap items-center gap-3">
        <button
          type="button"
          disabled={previewLoading || applyLoading}
          onClick={() => {
            void runPreview();
          }}
          className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60"
        >
          {previewLoading ? "Previewing..." : "Preview overhaul"}
        </button>

        {preview ? (
          <button
            type="button"
            disabled={
              applyLoading || previewLoading || preview.row_errors.length > 0
            }
            onClick={() => {
              void handleApply();
            }}
            className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
          >
            {applyLoading ? "Applying..." : "Apply overhaul"}
          </button>
        ) : null}
      </div>

      {preview ? (
        <div className="space-y-4 border-t border-border-hairline pt-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold text-ink-strong">
              Preview diff summary
            </h3>
            <span className="rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 font-mono text-xs text-ink-muted">
              revision: {preview.revision.slice(0, 12)}
            </span>
          </div>

          <div className="overflow-x-auto rounded-sm border border-border-hairline">
            <table className="w-full border-collapse text-left text-sm">
              <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-3 py-2.5">
                    Special group
                  </th>
                  <th scope="col" className="px-3 py-2.5 text-right">
                    Added
                  </th>
                  <th scope="col" className="px-3 py-2.5 text-right">
                    Removed
                  </th>
                  <th scope="col" className="px-3 py-2.5 text-right">
                    Moved in
                  </th>
                  <th scope="col" className="px-3 py-2.5 text-right">
                    Moved out
                  </th>
                  <th scope="col" className="px-3 py-2.5 text-right">
                    Unchanged
                  </th>
                  <th scope="col" className="px-3 py-2.5 text-right">
                    Final count
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline tabular-nums">
                {preview.groups.map((diff) => (
                  <tr key={diff.special_group_id}>
                    <td className="px-3 py-2.5">
                      <span className="font-medium text-ink-strong">
                        {diff.name}
                      </span>{" "}
                      <span className="font-mono text-xs text-ink-muted">
                        {diff.anchor_id}
                      </span>
                    </td>
                    <td className="px-3 py-2.5 text-right text-status-green-text">
                      +{diff.added}
                    </td>
                    <td className="px-3 py-2.5 text-right text-status-red-text">
                      -{diff.removed}
                    </td>
                    <td className="px-3 py-2.5 text-right text-status-green-text">
                      +{diff.moved_in}
                    </td>
                    <td className="px-3 py-2.5 text-right text-status-amber-text">
                      -{diff.moved_out}
                    </td>
                    <td className="px-3 py-2.5 text-right text-ink-muted">
                      {diff.unchanged}
                    </td>
                    <td className="px-3 py-2.5 text-right font-semibold text-ink-strong">
                      {diff.final_count}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : null}

      {activeRowErrors.length > 0 ? (
        <div className="space-y-2 rounded-sm border border-status-red-border bg-status-red-soft p-4">
          <p className="text-sm font-semibold text-status-red-text">
            Validation errors ({activeRowErrors.length}) — resolve before
            applying
          </p>
          <div className="overflow-x-auto rounded-sm border border-status-red-border bg-surface">
            <table className="w-full border-collapse text-left text-xs">
              <thead className="bg-surface-muted font-semibold uppercase tracking-wide text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-3 py-2">
                    Row
                  </th>
                  <th scope="col" className="px-3 py-2">
                    Group
                  </th>
                  <th scope="col" className="px-3 py-2">
                    Identifier
                  </th>
                  <th scope="col" className="px-3 py-2">
                    Code
                  </th>
                  <th scope="col" className="px-3 py-2">
                    Message
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {activeRowErrors.map((re) => (
                  <tr
                    key={`${re.special_group_id ?? "none"}-${re.row_index ?? "none"}-${re.error_code}-${re.identifier ?? "none"}`}
                  >
                    <td className="px-3 py-2 tabular-nums text-ink-muted">
                      {typeof re.row_index === "number"
                        ? re.row_index + 1
                        : "—"}
                    </td>
                    <td className="px-3 py-2 text-ink-body">
                      {re.special_group_id
                        ? (groupNameById.get(re.special_group_id) ??
                          re.special_group_id)
                        : "—"}
                    </td>
                    <td className="px-3 py-2 font-mono text-ink-strong">
                      {re.identifier ?? "—"}
                    </td>
                    <td className="px-3 py-2 font-mono font-medium text-status-red-text">
                      {re.error_code}
                    </td>
                    <td className="px-3 py-2 text-ink-body">
                      {re.error_message}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : null}
    </section>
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
  const [overhaulOpen, setOverhaulOpen] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);

  const overhaulGroupsQuery = useQuery({
    queryKey: ["special-groups", "overhaul-options"],
    enabled: canManage && overhaulOpen,
    queryFn: async (): Promise<SpecialGroup[]> => {
      const res = await apiClient.GET("/api/v1/special-groups");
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
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                onClick={() => setOverhaulOpen((prev) => !prev)}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                <ArrowRightLeft className="h-4 w-4" aria-hidden="true" />
                <span>Bulk roster overhaul</span>
              </button>
              <button
                type="button"
                onClick={() => setAssignMode("members")}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
              >
                <Plus className="h-4 w-4" aria-hidden="true" />
                <span>Add members</span>
              </button>
            </div>
          ) : null}
        </div>

        {canManage && overhaulOpen ? (
          <div className="border-b border-border-hairline p-4">
            <SpecialGroupRosterOverhaulPanel
              groups={
                overhaulGroupsQuery.data && overhaulGroupsQuery.data.length > 0
                  ? overhaulGroupsQuery.data
                  : [group]
              }
              initialGroupId={group.id}
              onClose={() => setOverhaulOpen(false)}
              onApplied={refreshDetail}
            />
          </div>
        ) : null}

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
  const [overhaulOpen, setOverhaulOpen] = useState(false);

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
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => setOverhaulOpen((prev) => !prev)}
              className="inline-flex h-10 items-center gap-2 rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              <ArrowRightLeft className="h-4 w-4" aria-hidden="true" />
              <span>Bulk roster overhaul</span>
            </button>
            <button
              type="button"
              onClick={() => setCreateOpen(true)}
              className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Create special group</span>
            </button>
          </div>
        ) : null}
      </header>

      {canManage && overhaulOpen ? (
        <SpecialGroupRosterOverhaulPanel
          groups={groups}
          onClose={() => setOverhaulOpen(false)}
          onApplied={async () => {
            await Promise.all([
              queryClient.invalidateQueries({ queryKey: ["special-groups"] }),
              queryClient.invalidateQueries({ queryKey: ["special-group"] }),
              queryClient.invalidateQueries({
                queryKey: ["workspace-summary"],
              }),
            ]);
          }}
        />
      ) : null}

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
