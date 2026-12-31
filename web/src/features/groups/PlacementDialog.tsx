import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicGroupDetail,
  type AcademicSubBatch,
  ApiRequestError,
  apiClient,
  type PersonSummary,
  type PlacementCorrectionRequest,
  type RosterMember,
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
import { formatIsoDate, nowDateTimeLocal, toIsoDateTime } from "@/lib/date";

export type PlacementModalState =
  | { kind: "place" }
  | { kind: "progression"; member: RosterMember }
  | { kind: "correction"; member: RosterMember }
  | { kind: "conclude"; member: RosterMember };

const PICKER_LIMIT = 50;

/** Dialog for placing a student, transitioning cohorts, correcting placement, or concluding enrollment. */
export function PlacementDialog({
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
  const [studentSearch, setStudentSearch] = useState("");
  const [targetGroupId, setTargetGroupId] = useState("");
  const [targetGroupSearch, setTargetGroupSearch] = useState("");
  const [selectedTargetSlug, setSelectedTargetSlug] = useState<string | null>(
    null,
  );
  const [selectedSubBatchId, setSelectedSubBatchId] = useState("");
  const [clearSubBatch, setClearSubBatch] = useState(false);
  const [effectiveAt, setEffectiveAt] = useState(nowDateTimeLocal);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const needsStudentPicker = state.kind === "place";
  const needsTargetGroup =
    state.kind === "progression" || state.kind === "correction";
  const needsDateTime =
    state.kind === "place" ||
    state.kind === "progression" ||
    state.kind === "conclude";

  const trimmedStudentSearch = studentSearch.trim();
  const trimmedGroupSearch = targetGroupSearch.trim();

  const studentsQuery = useQuery({
    queryKey: ["people", "students-for-placement", trimmedStudentSearch],
    enabled: needsStudentPicker,
    queryFn: async ({ signal }): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            status: "ACTIVE",
            role: "STUDENT",
            ...(trimmedStudentSearch ? { q: trimmedStudentSearch } : {}),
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
          "Unable to load students.",
        );
      }
      return res.data.items.filter((p) => p.roles.includes("STUDENT"));
    },
  });

  const openGroupsQuery = useQuery({
    queryKey: ["academic-groups", "open-targets", trimmedGroupSearch],
    enabled: needsTargetGroup,
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }): Promise<AcademicGroup[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: {
          query: {
            lifecycle: "OPEN",
            ...(trimmedGroupSearch ? { q: trimmedGroupSearch } : {}),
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
          "Unable to load open academic groups.",
        );
      }
      const openItems = res.data.items.filter(
        (g) => g.lifecycle_state === "OPEN",
      );
      return state.kind === "correction"
        ? openItems
        : openItems.filter((g) => g.id !== group.id);
    },
  });

  const targetSubBatchSlug = useMemo(() => {
    if (state.kind === "place") {
      return group.slug;
    }
    if (needsTargetGroup && targetGroupId) {
      return (
        (openGroupsQuery.data ?? []).find((g) => g.id === targetGroupId)
          ?.slug ??
        selectedTargetSlug ??
        null
      );
    }
    return null;
  }, [
    state.kind,
    group.slug,
    needsTargetGroup,
    targetGroupId,
    openGroupsQuery.data,
    selectedTargetSlug,
  ]);

  const subBatchesQuery = useQuery({
    queryKey: ["academic-group", targetSubBatchSlug, "sub-batches"],
    enabled: Boolean(targetSubBatchSlug),
    queryFn: async ({ signal }): Promise<AcademicSubBatch[]> => {
      if (!targetSubBatchSlug) {
        return [];
      }
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/sub-batches",
        {
          params: { path: { slug: targetSubBatchSlug } },
          signal,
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

  const placementMutation = useMutation({
    mutationFn: async () => {
      if (state.kind === "place") {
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
        return "Student placed in cohort.";
      }
      if (state.kind === "progression") {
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
        return `Progressed ${state.member.name}.`;
      }
      if (state.kind === "correction") {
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
        return `Corrected placement for ${state.member.name}.`;
      }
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
      return `Concluded placement for ${state.member.name}.`;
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
          : "Unable to update student placement.",
      );
    },
  });

  const submitting = placementMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (needsDateTime && !effectiveAt.trim()) {
      setErrorMessage("Effective date and time is required.");
      return;
    }
    if (state.kind === "place" && !selectedStudentId) {
      setErrorMessage("Select a student.");
      return;
    }
    if (
      (state.kind === "progression" || state.kind === "correction") &&
      !targetGroupId
    ) {
      setErrorMessage("Select a target open academic group.");
      return;
    }

    placementMutation.mutate();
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
        aria-labelledby="placement-dialog-title"
        onInteractOutside={(event) => {
          event.preventDefault();
        }}
        className="m-auto w-full sm:max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
      >
        <DialogTitle className="sr-only">{title}</DialogTitle>
        <DialogDescription className="sr-only">
          Manage student placement in this academic group.
        </DialogDescription>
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
              message={`Reassigns the current placement in place while keeping the original start date (${formatIsoDate(state.member.started_at)}).`}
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
                onQueryChange={setStudentSearch}
                isLoading={studentsQuery.isFetching}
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
                onQueryChange={setTargetGroupSearch}
                isLoading={openGroupsQuery.isFetching}
                onChange={(nextGroupId) => {
                  setTargetGroupId(nextGroupId);
                  const match = (openGroupsQuery.data ?? []).find(
                    (g) => g.id === nextGroupId,
                  );
                  setSelectedTargetSlug(match?.slug ?? null);
                  setSelectedSubBatchId("");
                  setClearSubBatch(false);
                }}
                placeholder="Select open target group"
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
                {submitting
                  ? "Saving…"
                  : state.kind === "place"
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
      </DialogContent>
    </Dialog>
  );
}
