import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, Plus, UserPlus, X } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicGroupDetail,
  type AcademicGroupRosterResponse,
  type AcademicSubBatch,
  ApiRequestError,
  apiClient,
  type GroupLifecycleState,
  type PersonSummary,
  type PlacementCorrectionRequest,
  type RosterMember,
  type TeachingSessionSummary,
  toApiRequestError,
} from "../api/client";
import type { components } from "../api/schema";
import { useAuth } from "../auth/AuthProvider";
import { canManageAcademic, canStartSession } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";
import { Combobox, type ComboboxOption } from "../components/Combobox";
import { writeStagedBasketGroups } from "../components/SelectionBasket";
import { SessionTimeline } from "../components/SessionTimeline";
import { SummaryGateModal } from "../components/SummaryGateModal";
import { fetchAllAcademicGroups } from "../lib/academicGroups";

function triggerCsvDownload(filename: string, blob: Blob): void {
  if (typeof URL.createObjectURL !== "function") {
    return;
  }
  const objectUrl = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = objectUrl;
  link.download = filename;
  link.style.display = "none";
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  if (typeof URL.revokeObjectURL === "function") {
    URL.revokeObjectURL(objectUrl);
  }
}

function parseDownloadFilename(
  headerValue: string | null,
  fallback: string,
): string {
  if (!headerValue) {
    return fallback;
  }
  const match = /filename="?([^";]+)"?/i.exec(headerValue);
  return match?.[1] ? match[1] : fallback;
}

type WorkspaceSummaryResponse =
  components["schemas"]["WorkspaceSummaryResponse"];
type UpdateAcademicGroupRequest =
  components["schemas"]["UpdateAcademicGroupRequest"];

type GroupTab =
  | "sessions"
  | "subjects"
  | "roster"
  | "sub-batches"
  | "instructors";
const NONE_SUB_BATCH_VALUE = "__none__";
type PlacementModalState =
  | { kind: "place" }
  | { kind: "progression"; member: RosterMember }
  | { kind: "correction"; member: RosterMember }
  | { kind: "conclude"; member: RosterMember };
type LifecycleAction = "edit" | "close" | "reopen";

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

function nowDateTimeLocal(): string {
  const now = new Date();
  const offsetMs = now.getTimezoneOffset() * 60_000;
  return new Date(now.getTime() - offsetMs).toISOString().slice(0, 16);
}

function toIsoDateTime(value: string): string {
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) {
    return value;
  }
  return parsed.toISOString();
}

function formatDate(iso: string | null | undefined): string {
  if (!iso) {
    return "—";
  }
  return iso.slice(0, 10);
}

function PlacementDialog({
  state,
  group,
  onClose,
  onSuccess,
}: {
  state: PlacementModalState;
  group: AcademicGroupDetail;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const [selectedStudentId, setSelectedStudentId] = useState("");
  const [targetGroupId, setTargetGroupId] = useState("");
  const [selectedSubBatchId, setSelectedSubBatchId] = useState("");
  const [clearSubBatch, setClearSubBatch] = useState(false);
  const [effectiveAt, setEffectiveAt] = useState(nowDateTimeLocal);
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const needsStudentPicker = state.kind === "place";
  const needsTargetGroup =
    state.kind === "progression" || state.kind === "correction";
  const needsDateTime =
    state.kind === "place" ||
    state.kind === "progression" ||
    state.kind === "conclude";

  const studentsQuery = useQuery({
    queryKey: ["people", "students-for-placement"],
    enabled: needsStudentPicker,
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: { query: { status: "ACTIVE", role: "STUDENT" } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load students.",
        );
      }
      return res.data.items.filter((p) => p.roles.includes("STUDENT"));
    },
    retry: false,
  });

  const openGroupsQuery = useQuery({
    queryKey: ["academic-groups", "open-targets"],
    enabled: needsTargetGroup,
    queryFn: async ({ signal }): Promise<AcademicGroup[]> => {
      const items = await fetchAllAcademicGroups(
        { lifecycle: "OPEN" },
        "Unable to load OPEN academic groups.",
        signal,
      );
      return state.kind === "correction"
        ? items
        : items.filter((g) => g.id !== group.id);
    },
    retry: false,
  });

  const targetSubBatchSlug = useMemo(() => {
    if (state.kind === "place") {
      return group.slug;
    }
    if (needsTargetGroup && targetGroupId) {
      return (
        (openGroupsQuery.data ?? []).find((g) => g.id === targetGroupId)
          ?.slug ?? null
      );
    }
    return null;
  }, [
    state.kind,
    group.slug,
    needsTargetGroup,
    targetGroupId,
    openGroupsQuery.data,
  ]);

  const subBatchesQuery = useQuery({
    queryKey: ["academic-group", targetSubBatchSlug, "sub-batches"],
    enabled: Boolean(targetSubBatchSlug),
    queryFn: async (): Promise<AcademicSubBatch[]> => {
      if (!targetSubBatchSlug) {
        return [];
      }
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/sub-batches",
        {
          params: { path: { slug: targetSubBatchSlug } },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load sub-batches.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const studentOptions = useMemo<ComboboxOption[]>(() => {
    return (studentsQuery.data ?? []).map((s) => ({
      value: s.id,
      label: s.name,
      hint: s.enrollment_number ?? s.email,
    }));
  }, [studentsQuery.data]);

  const targetGroupOptions = useMemo<ComboboxOption[]>(() => {
    return (openGroupsQuery.data ?? []).map((g) => ({
      value: g.id,
      label: g.label,
      hint: g.anchor_id,
    }));
  }, [openGroupsQuery.data]);

  const subBatchOptions = useMemo<ComboboxOption[]>(() => {
    return (subBatchesQuery.data ?? []).map((sb) => ({
      value: sb.id,
      label: sb.name,
      hint: `${sb.active_student_count} active`,
    }));
  }, [subBatchesQuery.data]);

  const title =
    state.kind === "place"
      ? `Place student in ${group.label}`
      : state.kind === "progression"
        ? `Progression for ${state.member.name}`
        : state.kind === "correction"
          ? `Correct placement for ${state.member.name}`
          : `Conclude placement for ${state.member.name}`;

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (needsDateTime && !effectiveAt.trim()) {
      setErrorMessage("Effective date and time is required.");
      return;
    }

    setSubmitting(true);
    try {
      if (state.kind === "place") {
        if (!selectedStudentId) {
          setErrorMessage("Select a student.");
          setSubmitting(false);
          return;
        }
        const res = await apiClient.POST("/api/v1/academic-groups/placements", {
          body: {
            student_id: selectedStudentId,
            academic_group_id: group.id,
            started_at: toIsoDateTime(effectiveAt),
            sub_batch_id: selectedSubBatchId || null,
          },
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to place student.",
          );
        }
        toast.success("Student placed in cohort.");
      } else if (state.kind === "progression") {
        if (!targetGroupId) {
          setErrorMessage("Select a target OPEN academic group.");
          setSubmitting(false);
          return;
        }
        const res = await apiClient.POST(
          "/api/v1/academic-groups/placements/transition",
          {
            body: {
              student_id: state.member.student_id,
              target_academic_group_id: targetGroupId,
              effective_at: toIsoDateTime(effectiveAt),
              sub_batch_id: selectedSubBatchId || null,
            },
          },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to run progression.",
          );
        }
        toast.success(`Progressed ${state.member.name}.`);
      } else if (state.kind === "correction") {
        if (!targetGroupId) {
          setErrorMessage("Select a target OPEN academic group.");
          setSubmitting(false);
          return;
        }
        const body: PlacementCorrectionRequest = {
          student_id: state.member.student_id,
          target_academic_group_id: targetGroupId,
        };
        if (targetGroupId === group.id && clearSubBatch) {
          body.clear_sub_batch = true;
        } else if (selectedSubBatchId) {
          body.sub_batch_id = selectedSubBatchId;
        }
        const res = await apiClient.POST(
          "/api/v1/academic-groups/placements/correction",
          { body },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to correct placement.",
          );
        }
        toast.success(`Corrected placement for ${state.member.name}.`);
      } else {
        const res = await apiClient.POST(
          "/api/v1/academic-groups/placements/conclude",
          {
            body: {
              student_id: state.member.student_id,
              effective_at: toIsoDateTime(effectiveAt),
            },
          },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to conclude placement.",
          );
        }
        toast.success(`Concluded placement for ${state.member.name}.`);
      }

      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update student placement.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="placement-dialog-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="placement-dialog-title"
            className="text-lg font-semibold text-ink-strong"
          >
            {title}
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

        {state.kind === "correction" ? (
          <AlertBanner
            variant="info"
            message={`Reassigns the current placement in place while keeping started_at (${formatDate(state.member.started_at)}).`}
          />
        ) : null}

        {state.kind === "conclude" ? (
          <AlertBanner
            variant="warning"
            message="Closes the current placement without opening a new academic group (graduation or exit)."
          />
        ) : null}

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          {needsStudentPicker ? (
            <Combobox
              id="placement-student-select"
              label="Student"
              value={selectedStudentId}
              options={studentOptions}
              onChange={setSelectedStudentId}
              placeholder="Search student name or enrollment ID"
              required={true}
            />
          ) : null}

          {needsTargetGroup ? (
            <Combobox
              id="placement-target-group"
              label="Target academic group"
              value={targetGroupId}
              options={targetGroupOptions}
              onChange={(nextGroupId) => {
                setTargetGroupId(nextGroupId);
                setSelectedSubBatchId("");
                setClearSubBatch(false);
              }}
              placeholder="Select OPEN target group"
              required={true}
            />
          ) : null}

          {state.kind === "correction" &&
          targetGroupId === group.id &&
          state.member.sub_batch ? (
            <label className="flex items-start gap-2 rounded-sm border border-border-hairline bg-canvas-well p-3 text-sm text-ink-strong">
              <input
                id="placement-clear-sub-batch"
                type="checkbox"
                checked={clearSubBatch}
                onChange={(event) => {
                  const checked = event.target.checked;
                  setClearSubBatch(checked);
                  if (checked) {
                    setSelectedSubBatchId("");
                  }
                }}
                className="mt-0.5 h-4 w-4 accent-primary"
              />
              <span>
                <span className="font-medium">
                  Clear sub-batch ({state.member.sub_batch.name})
                </span>
                <span className="block text-xs text-ink-muted">
                  Removes the student from their current sub-batch without
                  changing cohort placement.
                </span>
              </span>
            </label>
          ) : null}

          {state.kind === "place" ||
          (needsTargetGroup && Boolean(targetGroupId)) ? (
            <Combobox
              id="placement-sub-batch"
              label="Sub-batch (optional)"
              value={selectedSubBatchId}
              options={subBatchOptions}
              disabled={clearSubBatch}
              onChange={(nextSubBatchId) => {
                setSelectedSubBatchId(nextSubBatchId);
                if (nextSubBatchId) {
                  setClearSubBatch(false);
                }
              }}
              clearable={true}
              placeholder="None (whole cohort)"
              emptyText="No sub-batches defined for this cohort"
              helperText={
                clearSubBatch
                  ? "Disabled while Clear sub-batch is selected."
                  : state.kind === "correction" && targetGroupId === group.id
                    ? "Leave blank to keep the current sub-batch, or pick a replacement."
                    : "Optional. Assign the student to an intra-cohort sub-batch."
              }
              required={false}
            />
          ) : null}

          {needsDateTime ? (
            <div className="space-y-1.5">
              <label
                htmlFor="placement-effective-at"
                className="block text-sm font-medium text-ink-strong"
              >
                {state.kind === "place"
                  ? "Placement start date and time"
                  : "Effective date and time"}
              </label>
              <input
                id="placement-effective-at"
                type="datetime-local"
                required
                value={effectiveAt}
                onChange={(event) => setEffectiveAt(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
              />
              <p className="text-xs text-ink-muted">
                Must not overlap earlier placement intervals for this student.
              </p>
            </div>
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
              className={`inline-flex h-10 items-center justify-center rounded-sm px-4 text-sm font-medium text-surface disabled:opacity-60 ${
                state.kind === "conclude"
                  ? "bg-status-red-text hover:opacity-90"
                  : "bg-primary hover:bg-primary-hover"
              }`}
            >
              {state.kind === "place"
                ? "Place student"
                : state.kind === "progression"
                  ? "Run progression"
                  : state.kind === "correction"
                    ? "Apply correction"
                    : "Conclude placement"}
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function AssignGuestInstructorDialog({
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
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const instructorsQuery = useQuery({
    queryKey: ["people", "guest-instructors-for-group", group.id],
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: { query: { status: "ACTIVE", role: "GUEST_INSTRUCTOR" } },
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

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    if (!selectedId) {
      setErrorMessage("Select a guest instructor.");
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-assign-instructors",
        {
          body: {
            academic_group_ids: [group.id],
            instructor_ids: [selectedId],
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
      toast.success("Guest instructor assigned.");
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to assign guest instructor.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="assign-instructor-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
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
    </dialog>
  );
}

function EditGroupLifecycleDialog({
  group,
  businessToday,
  initialAction,
  onClose,
  onSuccess,
}: {
  group: AcademicGroupDetail;
  businessToday?: string;
  initialAction: LifecycleAction;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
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
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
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

    setSubmitting(true);
    try {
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
      toast.success(`Updated ${res.data.label}.`);
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update academic group.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="detail-edit-group-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <div className="min-w-0">
            <h2
              id="detail-edit-group-title"
              className="text-lg font-semibold text-ink-strong"
            >
              Edit group lifecycle
            </h2>
            <p className="truncate text-xs text-ink-muted">{group.label}</p>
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
                htmlFor="detail-edit-group-from"
                className="block text-sm font-medium text-ink-strong"
              >
                Effective from
              </label>
              <input
                id="detail-edit-group-from"
                type="date"
                required
                value={effectiveFrom}
                onChange={(event) => setEffectiveFrom(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="detail-edit-group-to"
                className="block text-sm font-medium text-ink-strong"
              >
                Effective to (optional)
              </label>
              <input
                id="detail-edit-group-to"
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
    </dialog>
  );
}

function SubBatchesPanel({
  slug,
  canManage,
  subBatches,
  isPending,
  error,
  members,
  onChanged,
}: {
  slug: string;
  canManage: boolean;
  subBatches: AcademicSubBatch[];
  isPending: boolean;
  error: unknown;
  members: RosterMember[];
  onChanged: () => Promise<void>;
}) {
  const [newName, setNewName] = useState("");
  const [creating, setCreating] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingName, setEditingName] = useState("");
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [selectedStudentIds, setSelectedStudentIds] = useState<string[]>([]);
  const [bulkTarget, setBulkTarget] = useState("");
  const [bulkEffectiveAt, setBulkEffectiveAt] = useState("");
  const [bulkSubmitting, setBulkSubmitting] = useState(false);
  const [panelError, setPanelError] = useState<string | null>(null);

  const activeMembers = useMemo(
    () => members.filter((member) => member.is_active),
    [members],
  );

  const selectedSet = useMemo(
    () => new Set(selectedStudentIds),
    [selectedStudentIds],
  );

  const selectedTargetName = useMemo(() => {
    if (!bulkTarget) {
      return null;
    }
    if (bulkTarget === NONE_SUB_BATCH_VALUE) {
      return null;
    }
    return subBatches.find((sb) => sb.id === bulkTarget)?.name ?? null;
  }, [bulkTarget, subBatches]);

  const handleCreate = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setPanelError(null);
    const trimmed = newName.trim();
    if (!trimmed) {
      setPanelError("Sub-batch name is required.");
      return;
    }
    setCreating(true);
    try {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/{slug}/sub-batches",
        {
          params: { path: { slug } },
          body: { name: trimmed },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create sub-batch.",
        );
      }
      setNewName("");
      toast.success(`Created sub-batch ${res.data.name}.`);
      await onChanged();
    } catch (err) {
      setPanelError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create sub-batch.",
      );
    } finally {
      setCreating(false);
    }
  };

  const handleRename = async (
    event: FormEvent<HTMLFormElement>,
    subBatchId: string,
  ) => {
    event.preventDefault();
    setPanelError(null);
    const trimmed = editingName.trim();
    if (!trimmed) {
      setPanelError("Sub-batch name is required.");
      return;
    }
    setRenamingId(subBatchId);
    try {
      const res = await apiClient.PATCH(
        "/api/v1/academic-groups/{slug}/sub-batches/{subBatchId}",
        {
          params: { path: { slug, subBatchId } },
          body: { name: trimmed },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to rename sub-batch.",
        );
      }
      setEditingId(null);
      setEditingName("");
      toast.success(`Renamed sub-batch to ${res.data.name}.`);
      await onChanged();
    } catch (err) {
      setPanelError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to rename sub-batch.",
      );
    } finally {
      setRenamingId(null);
    }
  };

  const handleBulkAssign = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setPanelError(null);
    if (selectedStudentIds.length === 0) {
      setPanelError("Select at least one active student.");
      return;
    }
    if (!bulkTarget) {
      setPanelError("Select a target sub-batch or remove action.");
      return;
    }

    const subBatchId = bulkTarget === NONE_SUB_BATCH_VALUE ? null : bulkTarget;
    setBulkSubmitting(true);
    try {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/{slug}/sub-batches/memberships",
        {
          params: { path: { slug } },
          body: {
            assignments: selectedStudentIds.map((studentId) => ({
              student_id: studentId,
              sub_batch_id: subBatchId,
            })),
            effective_at: bulkEffectiveAt.trim()
              ? toIsoDateTime(bulkEffectiveAt)
              : null,
          },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update sub-batch memberships.",
        );
      }
      setSelectedStudentIds([]);
      setBulkTarget("");
      setBulkEffectiveAt("");
      toast.success(
        res.data.skipped_count > 0
          ? `Updated ${res.data.updated_count} students (${res.data.skipped_count} skipped).`
          : `Updated ${res.data.updated_count} ${res.data.updated_count === 1 ? "student" : "students"}.`,
      );
      await onChanged();
    } catch (err) {
      setPanelError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update sub-batch memberships.",
      );
    } finally {
      setBulkSubmitting(false);
    }
  };

  return (
    <section
      role="tabpanel"
      id="panel-sub-batches"
      aria-labelledby="tab-sub-batches"
      className="space-y-4"
    >
      {panelError ? <AlertBanner variant="error" message={panelError} /> : null}

      <div className="rounded-md border border-border-hairline bg-surface">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
          <h2 className="text-base font-semibold text-ink-strong">
            Sub-batches
          </h2>

          {canManage ? (
            <form
              onSubmit={(event) => {
                void handleCreate(event);
              }}
              className="flex flex-wrap items-end gap-2"
              noValidate
            >
              <div className="space-y-1">
                <label
                  htmlFor="new-sub-batch-name"
                  className="block text-xs font-medium text-ink-strong"
                >
                  Sub-batch name
                </label>
                <input
                  id="new-sub-batch-name"
                  type="text"
                  value={newName}
                  onChange={(event) => setNewName(event.target.value)}
                  placeholder="e.g. A1"
                  className="h-9 rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted"
                />
              </div>
              <button
                type="submit"
                disabled={creating}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
              >
                <Plus className="h-4 w-4" aria-hidden="true" />
                <span>{creating ? "Creating..." : "Create sub-batch"}</span>
              </button>
            </form>
          ) : null}
        </div>

        {isPending ? (
          <p className="p-6 text-sm text-ink-muted">Loading sub-batches...</p>
        ) : error ? (
          <div className="p-4">
            <AlertBanner
              variant="error"
              message={
                error instanceof ApiRequestError
                  ? error.message
                  : "Unable to load sub-batches."
              }
            />
          </div>
        ) : subBatches.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">
            No sub-batches defined for this cohort.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-sm">
              <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-4 py-3">
                    Sub-batch
                  </th>
                  <th scope="col" className="px-4 py-3">
                    ID
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Active students
                  </th>
                  {canManage ? (
                    <th scope="col" className="px-4 py-3 text-right">
                      Actions
                    </th>
                  ) : null}
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {subBatches.map((sb) => (
                  <tr key={sb.id} className="hover:bg-canvas">
                    <td className="px-4 py-3 font-medium text-ink-strong">
                      {canManage && editingId === sb.id ? (
                        <form
                          onSubmit={(event) => {
                            void handleRename(event, sb.id);
                          }}
                          className="flex flex-wrap items-center gap-2"
                          noValidate
                        >
                          <input
                            type="text"
                            aria-label={`Rename sub-batch ${sb.name}`}
                            value={editingName}
                            onChange={(event) =>
                              setEditingName(event.target.value)
                            }
                            className="h-8 rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                          />
                          <button
                            type="submit"
                            disabled={renamingId === sb.id}
                            className="inline-flex h-8 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
                          >
                            Save
                          </button>
                          <button
                            type="button"
                            onClick={() => {
                              setEditingId(null);
                              setEditingName("");
                            }}
                            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                          >
                            Cancel
                          </button>
                        </form>
                      ) : (
                        sb.name
                      )}
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-ink-muted">
                      {sb.anchor_id}
                    </td>
                    <td className="px-4 py-3 tabular-nums text-ink-body">
                      {sb.active_student_count}
                    </td>
                    {canManage ? (
                      <td className="px-4 py-3 text-right">
                        {editingId !== sb.id ? (
                          <button
                            type="button"
                            aria-label={`Rename ${sb.name}`}
                            onClick={() => {
                              setEditingId(sb.id);
                              setEditingName(sb.name);
                              setPanelError(null);
                            }}
                            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                          >
                            Rename
                          </button>
                        ) : null}
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {canManage ? (
        <div className="rounded-md border border-border-hairline bg-surface p-4 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline pb-3">
            <div>
              <h3 className="text-base font-semibold text-ink-strong">
                Assign sub-batch memberships
              </h3>
              <p className="text-xs text-ink-muted">
                Assign, switch, or clear sub-batches for active students in this
                cohort.
              </p>
            </div>

            {activeMembers.length > 0 ? (
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() =>
                    setSelectedStudentIds(
                      activeMembers.map((member) => member.student_id),
                    )
                  }
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Select all active
                </button>
                {selectedStudentIds.length > 0 ? (
                  <button
                    type="button"
                    onClick={() => setSelectedStudentIds([])}
                    className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                  >
                    Clear selection
                  </button>
                ) : null}
              </div>
            ) : null}
          </div>

          {activeMembers.length === 0 ? (
            <p className="text-sm text-ink-muted">
              No active students in this cohort to assign.
            </p>
          ) : (
            <form
              onSubmit={(event) => {
                void handleBulkAssign(event);
              }}
              className="space-y-4"
              noValidate
            >
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {activeMembers.map((member) => {
                  const checked = selectedSet.has(member.student_id);
                  return (
                    <label
                      key={member.membership_id}
                      className={`flex items-center justify-between gap-3 rounded-sm border px-3 py-2 text-sm cursor-pointer ${
                        checked
                          ? "border-primary bg-surface-tint"
                          : "border-border-hairline bg-canvas hover:bg-surface-muted"
                      }`}
                    >
                      <span className="flex items-center gap-2.5 min-w-0">
                        <input
                          type="checkbox"
                          checked={checked}
                          aria-label={`Select ${member.name}`}
                          onChange={(event) => {
                            const nextChecked = event.target.checked;
                            setSelectedStudentIds((prev) =>
                              nextChecked
                                ? [...prev, member.student_id]
                                : prev.filter((id) => id !== member.student_id),
                            );
                          }}
                          className="h-4 w-4 shrink-0 accent-primary"
                        />
                        <span className="min-w-0">
                          <span className="block truncate font-medium text-ink-strong">
                            {member.name}
                          </span>
                          <span className="block font-mono text-xs text-ink-muted">
                            {member.enrollment_number}
                          </span>
                        </span>
                      </span>

                      <span className="shrink-0 rounded-xs border border-border-hairline bg-surface px-2 py-0.5 text-xs font-medium text-ink-body">
                        {member.sub_batch
                          ? member.sub_batch.name
                          : "Unassigned"}
                      </span>
                    </label>
                  );
                })}
              </div>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <label
                    htmlFor="bulk-sub-batch-target"
                    className="block text-sm font-medium text-ink-strong"
                  >
                    Target sub-batch
                  </label>
                  <select
                    id="bulk-sub-batch-target"
                    value={bulkTarget}
                    onChange={(event) => setBulkTarget(event.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                  >
                    <option value="">Select target action...</option>
                    <option value={NONE_SUB_BATCH_VALUE}>
                      Remove from sub-batch (unassign)
                    </option>
                    {subBatches.map((sb) => (
                      <option key={sb.id} value={sb.id}>
                        {sb.name}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="space-y-1.5">
                  <label
                    htmlFor="bulk-sub-batch-effective-at"
                    className="block text-sm font-medium text-ink-strong"
                  >
                    Effective date and time (optional)
                  </label>
                  <input
                    id="bulk-sub-batch-effective-at"
                    type="datetime-local"
                    value={bulkEffectiveAt}
                    onChange={(event) => setBulkEffectiveAt(event.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                  />
                </div>
              </div>

              {selectedStudentIds.length > 0 && bulkTarget ? (
                <div className="rounded-sm border border-border-hairline bg-surface-tint px-3.5 py-2.5 text-sm text-ink-strong">
                  {bulkTarget === NONE_SUB_BATCH_VALUE
                    ? `Remove ${selectedStudentIds.length} active ${selectedStudentIds.length === 1 ? "student" : "students"} from their current sub-batch.`
                    : `Assign ${selectedStudentIds.length} active ${selectedStudentIds.length === 1 ? "student" : "students"} to sub-batch ${selectedTargetName ?? ""}.`}
                </div>
              ) : null}

              <div className="flex justify-end">
                <button
                  type="submit"
                  disabled={
                    bulkSubmitting ||
                    selectedStudentIds.length === 0 ||
                    !bulkTarget
                  }
                  className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
                >
                  {bulkSubmitting ? "Applying..." : "Apply sub-batch update"}
                </button>
              </div>
            </form>
          )}
        </div>
      ) : null}
    </section>
  );
}

/** Academic group detail page with canonical link, Sessions, Subjects, Roster, Sub-batches, and Instructors tabs. */
export function GroupDetailPage() {
  const { slug = "" } = useParams<{ slug: string }>();
  const { person } = useAuth();
  const queryClient = useQueryClient();

  const [activeTab, setActiveTab] = useState<GroupTab>("sessions");
  const [placementModal, setPlacementModal] =
    useState<PlacementModalState | null>(null);
  const [assignModalOpen, setAssignModalOpen] = useState(false);
  const [promoteModalOpen, setPromoteModalOpen] = useState(false);
  const [lifecycleAction, setLifecycleAction] =
    useState<LifecycleAction | null>(null);
  const [exportingRosterCsv, setExportingRosterCsv] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [revokingId, setRevokingId] = useState<string | null>(null);

  const canManage = person ? canManageAcademic(person.active_role) : false;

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

  const detailQuery = useQuery({
    queryKey: ["academic-group", slug],
    enabled: Boolean(slug),
    queryFn: async (): Promise<AcademicGroupDetail> => {
      const res = await apiClient.GET("/api/v1/academic-groups/{slug}", {
        params: { path: { slug } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic group.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const groupId = detailQuery.data?.id;

  const groupSessionsQuery = useQuery({
    queryKey: ["sessions", "academic-group", groupId],
    enabled: Boolean(groupId),
    queryFn: async (): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
    }> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { academic_group_id: groupId, limit: 200 } },
      });
      if (res.response.status === 404) {
        return { items: [], totalCount: 0 };
      }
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

  const rosterQuery = useQuery({
    queryKey: ["academic-group", slug, "roster"],
    enabled: Boolean(slug),
    queryFn: async (): Promise<AcademicGroupRosterResponse> => {
      const res = await apiClient.GET("/api/v1/academic-groups/{slug}/roster", {
        params: { path: { slug } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic group roster.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const subBatchesQuery = useQuery({
    queryKey: ["academic-group", slug, "sub-batches"],
    enabled: Boolean(slug),
    queryFn: async (): Promise<AcademicSubBatch[]> => {
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/sub-batches",
        {
          params: { path: { slug } },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load sub-batches.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const refreshGroup = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["academic-group", slug] }),
      queryClient.invalidateQueries({
        queryKey: ["academic-group", slug, "sub-batches"],
      }),
      queryClient.invalidateQueries({
        queryKey: ["academic-group", slug, "roster"],
      }),
      queryClient.invalidateQueries({ queryKey: ["academic-groups"] }),
      queryClient.invalidateQueries({ queryKey: ["workspace-summary"] }),
    ]);
  };

  const handleCopyCanonicalLink = async (groupSlug: string) => {
    const canonicalUrl = `${window.location.origin}/groups/${groupSlug}`;
    try {
      if (
        navigator.clipboard &&
        typeof navigator.clipboard.writeText === "function"
      ) {
        await navigator.clipboard.writeText(canonicalUrl);
      }
      toast.success("Canonical link copied.");
    } catch {
      toast.error("Unable to copy link.");
    }
  };

  const handleExportActiveRosterCsv = async (groupSlug: string) => {
    setActionError(null);
    setExportingRosterCsv(true);
    try {
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/roster.csv",
        {
          params: { path: { slug: groupSlug } },
          parseAs: "blob",
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to export active roster CSV.",
        );
      }
      const blob =
        res.data instanceof Blob
          ? res.data
          : new Blob([String(res.data)], { type: "text/csv;charset=utf-8" });
      const filename = parseDownloadFilename(
        res.response.headers.get("Content-Disposition"),
        `${groupSlug}-roster.csv`,
      );
      triggerCsvDownload(filename, blob);
      toast.success("Active roster CSV downloaded.");
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to export active roster CSV.",
      );
    } finally {
      setExportingRosterCsv(false);
    }
  };

  const handleRevokeInstructor = async (instructorId: string, name: string) => {
    setRevokingId(instructorId);
    setActionError(null);
    try {
      const res = await apiClient.DELETE(
        "/api/v1/academic-groups/{slug}/instructors/{instructorId}",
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
      await refreshGroup();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to revoke instructor.",
      );
    } finally {
      setRevokingId(null);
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
        title="Academic group unavailable"
        message={
          detailQuery.error instanceof ApiRequestError
            ? detailQuery.error.message
            : "Unable to load academic group."
        }
        action={
          <Link
            to="/groups"
            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
          >
            Back to Academic Groups
          </Link>
        }
      />
    );
  }

  const group = detailQuery.data;
  const members = rosterQuery.data?.members ?? [];
  const subBatches = subBatchesQuery.data ?? [];
  const allocatedIds = new Set(group.instructors.map((inst) => inst.id));

  const tabs: Array<{ id: GroupTab; label: string; count?: number }> = [
    { id: "sessions", label: "Sessions" },
    { id: "subjects", label: "Subjects", count: group.subjects.length },
    { id: "roster", label: "Roster", count: members.length },
    { id: "sub-batches", label: "Sub-batches", count: subBatches.length },
    {
      id: "instructors",
      label: "Instructors",
      count: group.instructors.length,
    },
  ];

  return (
    <div className="space-y-6">
      <header className="space-y-3 border-b border-border-hairline pb-4">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-2">
            <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
              {group.label}
            </h1>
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

          <div className="flex flex-wrap items-center gap-2">
            {canManage ? (
              <>
                <button
                  type="button"
                  onClick={() => setLifecycleAction("edit")}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Edit lifecycle
                </button>
                {group.lifecycle_state === "CLOSED" ? (
                  <button
                    type="button"
                    onClick={() => setLifecycleAction("reopen")}
                    className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                  >
                    Reopen cohort
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={() => setLifecycleAction("close")}
                    className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-status-red-border bg-surface px-3 text-sm font-medium text-status-red-text hover:bg-status-red-soft"
                  >
                    Close cohort
                  </button>
                )}
                <button
                  type="button"
                  disabled={exportingRosterCsv}
                  onClick={() => {
                    void handleExportActiveRosterCsv(group.slug);
                  }}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                >
                  {exportingRosterCsv
                    ? "Exporting CSV..."
                    : "Export active roster CSV"}
                </button>
                <button
                  type="button"
                  onClick={() => setPromoteModalOpen(true)}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
                >
                  Promote this cohort
                </button>
              </>
            ) : null}
            <button
              type="button"
              onClick={() => {
                void handleCopyCanonicalLink(group.slug);
              }}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              <Copy className="h-4 w-4" aria-hidden="true" />
              <span>Copy link</span>
            </button>
          </div>
        </div>

        <div
          role="tablist"
          aria-label="Academic group sections"
          className="sticky top-0 z-10 flex flex-wrap gap-1 border-t border-border-hairline bg-canvas/95 py-3 backdrop-blur-xs"
        >
          {tabs.map((tab) => {
            const selected = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                id={`tab-${tab.id}`}
                aria-selected={selected}
                aria-controls={`panel-${tab.id}`}
                onClick={() => setActiveTab(tab.id)}
                className={`inline-flex h-9 items-center gap-2 rounded-sm px-3 text-sm font-medium transition-colors duration-150 ${
                  selected
                    ? "bg-primary text-surface"
                    : "text-ink-strong hover:bg-surface-muted"
                }`}
              >
                <span>{tab.label}</span>
                {typeof tab.count === "number" ? (
                  <span
                    className={`rounded-xs px-1.5 py-0.5 text-xs tabular-nums ${
                      selected
                        ? "bg-surface text-primary"
                        : "bg-surface-muted text-ink-muted"
                    }`}
                  >
                    {tab.count}
                  </span>
                ) : null}
              </button>
            );
          })}
        </div>
      </header>

      {actionError ? (
        <AlertBanner variant="error" message={actionError} />
      ) : null}

      {activeTab === "sessions" ? (
        <section
          role="tabpanel"
          id="panel-sessions"
          aria-labelledby="tab-sessions"
          className="space-y-4"
        >
          <div className="rounded-md border border-border-hairline bg-surface">
            <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
              <h2 className="text-base font-semibold text-ink-strong">
                Teaching sessions
              </h2>

              {person &&
              canStartSession(person.active_role) &&
              group.lifecycle_state === "OPEN" ? (
                <Link
                  to={`/sessions?start=1&group_type=ACADEMIC&academic_group_id=${encodeURIComponent(group.id)}`}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
                >
                  <Plus className="h-4 w-4" aria-hidden="true" />
                  <span>Start session</span>
                </Link>
              ) : null}
            </div>

            {groupSessionsQuery.error ? (
              <div className="border-t border-border-hairline p-4">
                <AlertBanner
                  variant="error"
                  message={
                    groupSessionsQuery.error instanceof ApiRequestError
                      ? groupSessionsQuery.error.message
                      : "Unable to load teaching sessions."
                  }
                />
              </div>
            ) : person ? (
              <div className="border-t border-border-hairline p-4 space-y-3">
                {groupSessionsQuery.data &&
                groupSessionsQuery.data.totalCount >
                  groupSessionsQuery.data.items.length ? (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-sm border border-border-hairline bg-surface-tint px-3.5 py-2 text-xs text-ink-strong">
                    <span className="tabular-nums">
                      Showing {groupSessionsQuery.data.items.length} of{" "}
                      {groupSessionsQuery.data.totalCount} teaching sessions.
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
                  sessions={groupSessionsQuery.data?.items ?? []}
                  viewerRole={person.active_role}
                  viewerId={person.id}
                  emptyMessage="No teaching sessions recorded for this cohort."
                  showOpenButton
                />
              </div>
            ) : null}
          </div>

          <div className="rounded-md border border-border-hairline bg-surface p-5 space-y-3">
            <h2 className="text-base font-semibold text-ink-strong">
              Cohort tiers
            </h2>
            <dl className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              {Object.entries(group.tiers).map(([key, value]) => (
                <div
                  key={key}
                  className="rounded-sm border border-border-hairline bg-canvas px-3 py-2"
                >
                  <dt className="text-xs font-medium uppercase tracking-wide text-ink-muted">
                    {key}
                  </dt>
                  <dd className="mt-0.5 text-sm font-medium text-ink-strong">
                    {value ?? "(None)"}
                  </dd>
                </div>
              ))}
            </dl>
          </div>
        </section>
      ) : null}

      {activeTab === "subjects" ? (
        <section
          role="tabpanel"
          id="panel-subjects"
          aria-labelledby="tab-subjects"
          className="rounded-md border border-border-hairline bg-surface"
        >
          {group.subjects.length === 0 ? (
            <p className="p-6 text-sm text-ink-muted">
              No subjects mapped to this cohort.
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
                      Subject
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Mapped on
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {group.subjects.map((subject) => (
                    <tr key={subject.id} className="hover:bg-canvas">
                      <td className="px-4 py-3 font-mono text-xs font-medium text-ink-strong">
                        <Link
                          to={`/groups/${group.slug}/subjects/${encodeURIComponent(subject.subject_code)}`}
                          className="text-primary hover:underline"
                        >
                          {subject.subject_code}
                        </Link>
                      </td>
                      <td className="px-4 py-3 font-medium text-ink-strong">
                        <Link
                          to={`/groups/${group.slug}/subjects/${encodeURIComponent(subject.subject_code)}`}
                          className="hover:text-primary hover:underline"
                        >
                          {subject.name}
                        </Link>
                      </td>
                      <td className="px-4 py-3 tabular-nums text-ink-muted">
                        {formatDate(subject.mapped_at)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      ) : null}

      {activeTab === "roster" ? (
        <section
          role="tabpanel"
          id="panel-roster"
          aria-labelledby="tab-roster"
          className="rounded-md border border-border-hairline bg-surface"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
            <h2 className="text-base font-semibold text-ink-strong">
              Student placements
            </h2>

            {canManage ? (
              <button
                type="button"
                disabled={group.lifecycle_state !== "OPEN"}
                onClick={() => setPlacementModal({ kind: "place" })}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
              >
                <Plus className="h-4 w-4" aria-hidden="true" />
                <span>Place student</span>
              </button>
            ) : null}
          </div>

          {rosterQuery.isPending ? (
            <p className="p-6 text-sm text-ink-muted">Loading roster...</p>
          ) : rosterQuery.error ? (
            <div className="p-4">
              <AlertBanner
                variant="error"
                message={
                  rosterQuery.error instanceof ApiRequestError
                    ? rosterQuery.error.message
                    : "Unable to load roster."
                }
              />
            </div>
          ) : members.length === 0 ? (
            <p className="p-6 text-sm text-ink-muted">
              No student placements recorded in this group.
            </p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-sm">
                <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-4 py-3">
                      Student
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Enrollment ID
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Started
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Ended
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Status
                    </th>
                    {canManage ? (
                      <th scope="col" className="px-4 py-3 text-right">
                        Actions
                      </th>
                    ) : null}
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {members.map((member) => (
                    <tr key={member.membership_id} className="hover:bg-canvas">
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap items-center gap-2">
                          <Link
                            to={`/persons/${member.student_id}`}
                            className="font-medium text-primary hover:underline"
                          >
                            {member.name}
                          </Link>
                          {member.origin_intake ? (
                            <span className="inline-flex items-center rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium text-ink-body">
                              From {member.origin_intake}
                            </span>
                          ) : null}
                          {member.sub_batch ? (
                            <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-tint px-2 py-0.5 text-xs font-medium text-primary-hover">
                              Sub-batch: {member.sub_batch.name}
                            </span>
                          ) : null}
                        </div>
                        <p className="text-xs text-ink-muted">{member.email}</p>
                      </td>
                      <td className="px-4 py-3 font-mono text-xs text-ink-strong">
                        {member.enrollment_number}
                      </td>
                      <td className="px-4 py-3 tabular-nums text-ink-body">
                        {formatDate(member.started_at)}
                      </td>
                      <td className="px-4 py-3 tabular-nums text-ink-muted">
                        {formatDate(member.ended_at)}
                      </td>
                      <td className="px-4 py-3">
                        <span
                          className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${
                            member.is_active
                              ? "border-status-green-border bg-status-green-soft text-status-green-text"
                              : "border-status-slate-border bg-status-slate-soft text-status-slate-text"
                          }`}
                        >
                          {member.is_active ? "Current" : "Historical"}
                        </span>
                      </td>
                      {canManage ? (
                        <td className="px-4 py-3 text-right">
                          {member.is_active ? (
                            <div className="inline-flex flex-wrap justify-end gap-1.5">
                              <button
                                type="button"
                                onClick={() =>
                                  setPlacementModal({
                                    kind: "progression",
                                    member,
                                  })
                                }
                                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                              >
                                Progression
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  setPlacementModal({
                                    kind: "correction",
                                    member,
                                  })
                                }
                                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                              >
                                Correction
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  setPlacementModal({
                                    kind: "conclude",
                                    member,
                                  })
                                }
                                className="inline-flex h-8 items-center rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft"
                              >
                                Conclude
                              </button>
                            </div>
                          ) : (
                            <span className="text-xs text-ink-muted">—</span>
                          )}
                        </td>
                      ) : null}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      ) : null}

      {activeTab === "sub-batches" ? (
        <SubBatchesPanel
          slug={slug}
          canManage={canManage}
          subBatches={subBatches}
          isPending={subBatchesQuery.isPending}
          error={subBatchesQuery.error}
          members={members}
          onChanged={refreshGroup}
        />
      ) : null}

      {activeTab === "instructors" ? (
        <section
          role="tabpanel"
          id="panel-instructors"
          aria-labelledby="tab-instructors"
          className="rounded-md border border-border-hairline bg-surface"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
            <h2 className="text-base font-semibold text-ink-strong">
              Allocated guest instructors
            </h2>

            {canManage ? (
              <button
                type="button"
                onClick={() => setAssignModalOpen(true)}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
              >
                <UserPlus className="h-4 w-4" aria-hidden="true" />
                <span>Assign guest instructor</span>
              </button>
            ) : null}
          </div>

          {group.instructors.length === 0 ? (
            <p className="p-6 text-sm text-ink-muted">
              No guest instructors explicitly allocated to this cohort.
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
                      Allocated on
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
                        {formatDate(inst.allocated_at)}
                      </td>
                      {canManage ? (
                        <td className="px-4 py-3 text-right">
                          <button
                            type="button"
                            disabled={revokingId === inst.id}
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
      ) : null}

      {lifecycleAction ? (
        <EditGroupLifecycleDialog
          group={group}
          businessToday={businessToday}
          initialAction={lifecycleAction}
          onClose={() => setLifecycleAction(null)}
          onSuccess={refreshGroup}
        />
      ) : null}

      {placementModal ? (
        <PlacementDialog
          state={placementModal}
          group={group}
          onClose={() => setPlacementModal(null)}
          onSuccess={refreshGroup}
        />
      ) : null}

      {assignModalOpen ? (
        <AssignGuestInstructorDialog
          group={group}
          existingIds={allocatedIds}
          onClose={() => setAssignModalOpen(false)}
          onSuccess={refreshGroup}
        />
      ) : null}

      {promoteModalOpen ? (
        <SummaryGateModal
          mode="promote-cohorts"
          items={[group]}
          onClose={() => setPromoteModalOpen(false)}
          onSuccess={refreshGroup}
          onStageTargetGroups={(targetGroups) => {
            writeStagedBasketGroups(targetGroups);
            toast.success(
              `Staged ${targetGroups.length} target ${targetGroups.length === 1 ? "cohort" : "cohorts"} in basket.`,
            );
          }}
        />
      ) : null}
    </div>
  );
}
