import {
  useMutation,
  useMutationState,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { Check, ChevronDown, Lock, MoreHorizontal, Users } from "lucide-react";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useTransition,
} from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  type AttendanceStatus,
  apiClient,
  type Role,
  type SaveSessionAttendanceRequest,
  type SessionAttendanceMarkInput,
  type SessionAttendanceResponse,
  type SessionAttendanceStudentRow,
  type SessionLifecycleState,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import {
  AttendanceBreakdownBar,
  TONE_BADGE_CLASS,
} from "@/components/AttendanceBreakdownBar";
import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Kbd } from "@/components/ui/kbd";
import { queryKeys } from "@/lib/queryKeys";

const SYNTHETIC_UNMARKED_ID = "00000000-0000-0000-0000-000000000000";
const TOP_SCROLL_COMFORT_PX = 140;
const BOTTOM_SCROLL_COMFORT_RATIO = 0.22;

function scrollRowComfortably(el: HTMLLIElement, isRepeat: boolean) {
  const rect = el.getBoundingClientRect();
  const vh = window.innerHeight || document.documentElement.clientHeight;
  const bottomLimit = vh * (1 - BOTTOM_SCROLL_COMFORT_RATIO);
  if (rect.top >= TOP_SCROLL_COMFORT_PX && rect.bottom <= bottomLimit) {
    return;
  }
  const prefersReducedMotion = Boolean(
    window.matchMedia?.("(prefers-reduced-motion: reduce)").matches,
  );
  el.scrollIntoView({
    block: "center",
    behavior: isRepeat || prefersReducedMotion ? "auto" : "smooth",
  });
}

interface SessionAttendanceTabProps {
  sessionId: string;
  lifecycleState: SessionLifecycleState;
  viewerRole: Role;
  canEditWindow: boolean;
}

interface SaveAttendanceMutationVars {
  marks: SessionAttendanceMarkInput[];
  removeStudentIds?: string[];
  overrideReason?: string;
}

function getGroupBucketLabel(row: SessionAttendanceStudentRow): string {
  if (row.special_group_name) {
    return row.special_group_name;
  }
  if (row.academic_group_label && row.sub_batch_name) {
    return `${row.academic_group_label} · ${row.sub_batch_name}`;
  }
  if (row.academic_group_label) {
    return row.academic_group_label;
  }
  return "Eligible roster";
}

function applyMarksOptimistically(
  prev: SessionAttendanceResponse,
  vars: SaveAttendanceMutationVars,
  statusById: ReadonlyMap<string, AttendanceStatus>,
): SessionAttendanceResponse {
  const markMap = new Map(vars.marks.map((m) => [m.student_id, m]));
  const removeSet = new Set(vars.removeStudentIds ?? []);
  const nowIso = new Date().toISOString();

  const nextStudents = prev.students.map((stu) => {
    if (removeSet.has(stu.student_id)) {
      return {
        ...stu,
        status_id: null,
        status_code: null,
        status_label: null,
        status_tone: null,
        note: "",
        marked_at: null,
      };
    }
    const mark = markMap.get(stu.student_id);
    if (!mark) {
      return stu;
    }
    const st = statusById.get(mark.status_id);
    return {
      ...stu,
      status_id: mark.status_id,
      status_code: st?.code ?? stu.status_code ?? null,
      status_label: st?.label ?? stu.status_label ?? null,
      status_tone: st?.tone ?? stu.status_tone ?? null,
      note: mark.note ?? stu.note,
      marked_at: nowIso,
    };
  });

  const hasAnyMarked = nextStudents.some((stu) => stu.status_id !== null);

  return {
    ...prev,
    state: hasAnyMarked ? "TAKEN" : "NOT_TAKEN",
    last_updated_at: nowIso,
    students: nextStudents,
  };
}

/**
 * Staff roll-call attendance tab for SessionDetailPage (SSOT §5 & §7).
 * - Optimistic `onMutate` + `context.client.isMutating({ mutationKey }) === 1` in `onSettled`
 * - `role="radiogroup"` per student with >=44px coarse touch targets and >=8px gap
 * - Adaptive bulk-mark with Sonner Undo toast (`duration: 6000`)
 * - `@container` mobile collapse (<640px) into stacked cards with Present/Absent + DropdownMenu
 * - Post-lock override dialog for ADMIN/MANAGEMENT requiring >=10 char `override_reason`
 */
export function SessionAttendanceTab({
  sessionId,
  lifecycleState,
  viewerRole,
  canEditWindow,
}: SessionAttendanceTabProps) {
  const queryClient = useQueryClient();
  const [focusedIndex, setFocusedIndex] = useState(0);
  const focusedIndexRef = useRef(0);
  const rowRefs = useRef<Map<string, HTMLLIElement>>(new Map());
  const [triageFilter, setTriageFilter] = useState<
    "all" | "unmarked" | "marked"
  >("all");
  const [isFiltering, startFilterTransition] = useTransition();
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [overrideDialogOpen, setOverrideDialogOpen] = useState(false);
  const [overrideReasonDraft, setOverrideReasonDraft] = useState("");
  const [pendingOverrideVars, setPendingOverrideVars] =
    useState<SaveAttendanceMutationVars | null>(null);

  const isLocked = lifecycleState === "LOCKED";
  const isElevated = viewerRole === "ADMIN" || viewerRole === "MANAGEMENT";
  const canMutateDirect = !isLocked && canEditWindow;
  const canOverrideLocked = isLocked && isElevated;
  const canInteract = canMutateDirect || canOverrideLocked;

  const attendanceQueryKey = queryKeys.sessionAttendance(sessionId);
  const mutationKey = useMemo(
    () => ["attendance", "save", sessionId] as const,
    [sessionId],
  );

  const attendanceQuery = useQuery({
    queryKey: attendanceQueryKey,
    queryFn: async ({ signal }): Promise<SessionAttendanceResponse> => {
      const res = await apiClient.GET("/api/v1/sessions/{id}/attendance", {
        params: { path: { id: sessionId } },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load session attendance roster.",
        );
      }
      return res.data;
    },
  });

  const selectableStatuses = useMemo(
    () =>
      (attendanceQuery.data?.statuses ?? []).filter(
        (s) =>
          s.is_active &&
          s.id !== SYNTHETIC_UNMARKED_ID &&
          s.code !== "UNMARKED",
      ),
    [attendanceQuery.data?.statuses],
  );

  const statusById = useMemo(
    () => new Map(selectableStatuses.map((s) => [s.id, s])),
    [selectableStatuses],
  );

  const presentStatus = useMemo(
    () =>
      selectableStatuses.find((s) => s.code === "PRESENT") ??
      selectableStatuses[0] ??
      null,
    [selectableStatuses],
  );
  const absentStatus = useMemo(
    () => selectableStatuses.find((s) => s.code === "ABSENT") ?? null,
    [selectableStatuses],
  );
  const customStatuses = useMemo(
    () =>
      selectableStatuses.filter(
        (s) => s.id !== presentStatus?.id && s.id !== absentStatus?.id,
      ),
    [absentStatus?.id, presentStatus?.id, selectableStatuses],
  );

  const students = attendanceQuery.data?.students ?? [];

  const visibleStudents = useMemo(() => {
    if (triageFilter === "unmarked") {
      return students.filter((s) => !s.status_id);
    }
    if (triageFilter === "marked") {
      return students.filter((s) => Boolean(s.status_id));
    }
    return students;
  }, [students, triageFilter]);

  const groupedStudents = useMemo(() => {
    const groups = new Map<
      string,
      Array<{ row: SessionAttendanceStudentRow; flatIndex: number }>
    >();
    visibleStudents.forEach((row, flatIndex) => {
      const key = getGroupBucketLabel(row);
      const list = groups.get(key) ?? [];
      list.push({ row, flatIndex });
      groups.set(key, list);
    });
    return Array.from(groups.entries());
  }, [visibleStudents]);

  const pendingMutationVars = useMutationState({
    filters: { mutationKey, status: "pending" },
    select: (mutation) =>
      mutation.state.variables as SaveAttendanceMutationVars | undefined,
  });

  const pendingStudentIds = useMemo(() => {
    const ids = new Set<string>();
    for (const vars of pendingMutationVars) {
      if (!vars) continue;
      for (const mark of vars.marks) {
        ids.add(mark.student_id);
      }
      for (const id of vars.removeStudentIds ?? []) {
        ids.add(id);
      }
    }
    return ids;
  }, [pendingMutationVars]);

  const unmarkedStudents = useMemo(
    () => students.filter((s) => !s.status_id),
    [students],
  );
  const markedCount = students.length - unmarkedStudents.length;

  const saveMutation = useMutation({
    mutationKey,
    mutationFn: async (vars: SaveAttendanceMutationVars) => {
      const body: SaveSessionAttendanceRequest = {
        marks: vars.marks,
        ...(vars.removeStudentIds && vars.removeStudentIds.length > 0
          ? { remove_student_ids: vars.removeStudentIds }
          : {}),
        ...(vars.overrideReason
          ? { override_reason: vars.overrideReason }
          : {}),
      };
      const res = await apiClient.PUT("/api/v1/sessions/{id}/attendance", {
        params: { path: { id: sessionId } },
        body,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to save attendance.",
        );
      }
      return res.data;
    },
    onMutate: async (vars, context) => {
      setErrorMessage(null);
      await context.client.cancelQueries({ queryKey: attendanceQueryKey });
      const previous =
        context.client.getQueryData<SessionAttendanceResponse>(
          attendanceQueryKey,
        );
      if (previous) {
        context.client.setQueryData<SessionAttendanceResponse>(
          attendanceQueryKey,
          applyMarksOptimistically(previous, vars, statusById),
        );
      }
      return { previous };
    },
    onError: (err, _vars, onMutateResult, context) => {
      if (onMutateResult?.previous) {
        context.client.setQueryData(
          attendanceQueryKey,
          onMutateResult.previous,
        );
      }
      const message =
        err instanceof ApiRequestError
          ? err.message
          : "Unable to save attendance.";
      setErrorMessage(message);
      toast.error(message);
    },
    onSettled: () => {
      if (queryClient.isMutating({ mutationKey }) === 1) {
        void queryClient.invalidateQueries({ queryKey: attendanceQueryKey });
      }
    },
  });

  const dispatchSave = useCallback(
    (vars: SaveAttendanceMutationVars) => {
      if (!canInteract) {
        return;
      }
      if (canOverrideLocked && !vars.overrideReason) {
        setPendingOverrideVars(vars);
        setOverrideDialogOpen(true);
        return;
      }
      saveMutation.mutate(vars);
    },
    [canInteract, canOverrideLocked, saveMutation],
  );

  const handleMarkSingle = useCallback(
    (student: SessionAttendanceStudentRow, statusId: string) => {
      if (!canInteract || statusId === SYNTHETIC_UNMARKED_ID) {
        return;
      }
      if (student.status_id === statusId) {
        return;
      }
      dispatchSave({
        marks: [
          {
            student_id: student.student_id,
            status_id: statusId,
            note: student.note ?? "",
          },
        ],
      });
    },
    [canInteract, dispatchSave],
  );

  const handleAdaptiveBulkPresent = useCallback(() => {
    if (!canInteract || !presentStatus || students.length === 0) {
      return;
    }
    const targetRows =
      unmarkedStudents.length > 0 && markedCount > 0
        ? unmarkedStudents
        : students.filter((s) => s.status_id !== presentStatus.id);
    if (targetRows.length === 0) {
      return;
    }

    const previousSnapshot = targetRows.map((s) => ({
      student_id: s.student_id,
      status_id: s.status_id ?? null,
      note: s.note ?? "",
    }));

    const marks: SessionAttendanceMarkInput[] = targetRows.map((s) => ({
      student_id: s.student_id,
      status_id: presentStatus.id,
      note: s.note ?? "",
    }));

    if (canOverrideLocked) {
      setPendingOverrideVars({ marks });
      setOverrideDialogOpen(true);
      return;
    }

    saveMutation.mutate(
      { marks },
      {
        onSuccess: () => {
          toast.success(
            `Marked ${marks.length} ${marks.length === 1 ? "student" : "students"} ${presentStatus.label}.`,
            {
              duration: 6000,
              action: {
                label: "Undo",
                onClick: () => {
                  const restoreMarks: SessionAttendanceMarkInput[] = [];
                  const removeIds: string[] = [];
                  for (const snap of previousSnapshot) {
                    if (snap.status_id) {
                      restoreMarks.push({
                        student_id: snap.student_id,
                        status_id: snap.status_id,
                        note: snap.note,
                      });
                    } else {
                      removeIds.push(snap.student_id);
                    }
                  }
                  saveMutation.mutate({
                    marks: restoreMarks,
                    removeStudentIds: removeIds,
                  });
                },
              },
            },
          );
        },
      },
    );
  }, [
    canInteract,
    canOverrideLocked,
    markedCount,
    presentStatus,
    saveMutation,
    students,
    unmarkedStudents,
  ]);

  useEffect(() => {
    if (!canInteract || visibleStudents.length === 0 || overrideDialogOpen) {
      return;
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.altKey) {
        return;
      }
      const target = event.target instanceof HTMLElement ? event.target : null;
      const tag = target?.tagName;
      if (
        tag === "INPUT" ||
        tag === "TEXTAREA" ||
        tag === "SELECT" ||
        target?.isContentEditable
      ) {
        return;
      }
      const key = event.key.toLowerCase();
      if (key === "j" || key === "k") {
        event.preventDefault();
        const next =
          key === "j"
            ? Math.min(visibleStudents.length - 1, focusedIndexRef.current + 1)
            : Math.max(0, focusedIndexRef.current - 1);
        focusedIndexRef.current = next;
        setFocusedIndex(next);
        const student = visibleStudents[next];
        if (student) {
          const el = rowRefs.current.get(student.student_id);
          if (el) {
            scrollRowComfortably(el, event.repeat);
          }
        }
      } else if (key === "p" && presentStatus) {
        const stu = visibleStudents[focusedIndex];
        if (stu) {
          event.preventDefault();
          handleMarkSingle(stu, presentStatus.id);
        }
      } else if (key === "a" && absentStatus) {
        const stu = visibleStudents[focusedIndex];
        if (stu) {
          event.preventDefault();
          handleMarkSingle(stu, absentStatus.id);
        }
      } else if (key >= "1" && key <= "9") {
        const idx = Number.parseInt(key, 10) - 1;
        const status = selectableStatuses[idx];
        const stu = visibleStudents[focusedIndex];
        if (status && stu) {
          event.preventDefault();
          handleMarkSingle(stu, status.id);
        }
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [
    absentStatus,
    canInteract,
    focusedIndex,
    handleMarkSingle,
    overrideDialogOpen,
    presentStatus,
    selectableStatuses,
    visibleStudents,
  ]);

  useEffect(() => {
    focusedIndexRef.current = focusedIndex;
  }, [focusedIndex]);

  if (attendanceQuery.isPending) {
    return (
      <section
        className="space-y-3"
        aria-busy="true"
        aria-label="Loading attendance roster"
      >
        <div className="h-12 rounded-md border border-border-hairline bg-surface animate-pulse motion-reduce:animate-none" />
        <div className="h-44 rounded-md border border-border-hairline bg-surface animate-pulse motion-reduce:animate-none" />
      </section>
    );
  }

  if (attendanceQuery.error || !attendanceQuery.data) {
    return (
      <AlertBanner
        variant="error"
        message={
          attendanceQuery.error instanceof Error
            ? attendanceQuery.error.message
            : "Unable to load session attendance."
        }
      />
    );
  }

  const bulkLabel =
    markedCount > 0 && unmarkedStudents.length > 0
      ? `Mark remaining Present (${unmarkedStudents.length})`
      : "Mark all Present";
  const allAlreadyPresent =
    presentStatus !== null &&
    students.length > 0 &&
    students.every((s) => s.status_id === presentStatus.id);

  const sessionBreakdownCounts = (() => {
    if (students.length === 0) {
      return [];
    }
    const countsById = new Map<string, number>();
    let unmarkedTotal = 0;
    for (const s of students) {
      if (s.status_id) {
        countsById.set(s.status_id, (countsById.get(s.status_id) ?? 0) + 1);
      } else {
        unmarkedTotal += 1;
      }
    }
    const rawItems = attendanceQuery.data.statuses
      .filter((st) => (countsById.get(st.id) ?? 0) > 0)
      .map((st) => ({
        status_id: st.id,
        code: st.code,
        label: st.label,
        tone: st.tone,
        display_order: st.display_order,
        count: countsById.get(st.id) ?? 0,
      }));
    if (unmarkedTotal > 0) {
      rawItems.push({
        status_id: "00000000-0000-0000-0000-000000000000",
        code: "UNMARKED",
        label: "Unmarked",
        tone: "neutral" as const,
        display_order: 999,
        count: unmarkedTotal,
      });
    }
    // Hamilton Largest Remainder rounding so displayed percentages sum to 100%.
    const denom = students.length;
    const withRemainders = rawItems.map((item, idx) => {
      const exact = (item.count * 100) / denom;
      const floor = Math.floor(exact);
      return { item, idx, floor, rem: exact - floor };
    });
    const remaining = 100 - withRemainders.reduce((acc, r) => acc + r.floor, 0);
    const byRemainder = [...withRemainders].sort((a, b) => {
      if (b.rem !== a.rem) return b.rem - a.rem;
      if (a.item.display_order !== b.item.display_order) {
        return a.item.display_order - b.item.display_order;
      }
      return a.item.code.localeCompare(b.item.code);
    });
    const bonusByIdx = new Set<number>();
    for (let i = 0; i < remaining && i < byRemainder.length; i += 1) {
      const target = byRemainder[i];
      if (target) {
        bonusByIdx.add(target.idx);
      }
    }
    return withRemainders.map(({ item, idx, floor }) => ({
      ...item,
      percentage: floor + (bonusByIdx.has(idx) ? 1 : 0),
    }));
  })();

  return (
    <section
      aria-label="Session attendance roll call"
      className="@container space-y-4"
    >
      {errorMessage ? (
        <AlertBanner variant="error" message={errorMessage} />
      ) : null}

      {isLocked ? (
        <AlertBanner
          variant={canOverrideLocked ? "warning" : "info"}
          message={
            canOverrideLocked
              ? "This session is locked. Any attendance change requires an override reason (minimum 10 characters) and is recorded in the audit log."
              : "This session is locked after the 24-hour edit window. Attendance is read-only."
          }
        />
      ) : null}

      <div className="space-y-3 rounded-md border border-border-hairline bg-surface px-4 py-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2.5 text-sm">
            <span
              className={`inline-flex items-center gap-1 rounded-xs border px-2 py-0.5 text-xs font-medium ${
                attendanceQuery.data.state === "TAKEN"
                  ? "border-status-green-border bg-status-green-soft text-status-green-text"
                  : "border-border-hairline bg-surface-muted text-ink-muted"
              }`}
            >
              {isLocked ? (
                <Lock className="h-3 w-3" aria-hidden="true" />
              ) : null}
              {attendanceQuery.data.state === "TAKEN" ? "Taken" : "Not taken"}
            </span>
            <span className="text-xs text-ink-muted tabular-nums">
              {markedCount} of {students.length} marked
            </span>
            {students.length > 0 ? (
              <fieldset
                aria-label="Filter students by attendance status"
                className="inline-flex h-8 pointer-coarse:min-h-11 items-center gap-0.5 rounded-sm border border-border-hairline bg-surface-muted p-0.5"
              >
                <legend className="sr-only">
                  Filter students by attendance status
                </legend>
                {(
                  [
                    { key: "all", label: `All (${students.length})` },
                    {
                      key: "unmarked",
                      label: `Unmarked (${unmarkedStudents.length})`,
                    },
                    { key: "marked", label: `Marked (${markedCount})` },
                  ] as const
                ).map((tab) => {
                  const active = triageFilter === tab.key;
                  return (
                    <button
                      key={tab.key}
                      type="button"
                      aria-pressed={active}
                      onClick={() => {
                        startFilterTransition(() => {
                          setTriageFilter(tab.key);
                          focusedIndexRef.current = 0;
                          setFocusedIndex(0);
                        });
                      }}
                      className={`inline-flex h-full items-center whitespace-nowrap rounded-xs px-2 text-xs font-medium tabular-nums transition-colors duration-150 ${
                        active
                          ? "border border-border-hairline bg-surface text-ink-strong shadow-control"
                          : "border border-transparent text-ink-muted hover:text-ink-strong"
                      }`}
                    >
                      {tab.label}
                    </button>
                  );
                })}
              </fieldset>
            ) : null}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {canInteract && presentStatus && students.length > 0 ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={allAlreadyPresent || saveMutation.isPending}
                onClick={handleAdaptiveBulkPresent}
              >
                <Check className="h-3.5 w-3.5" aria-hidden="true" />
                <span>{bulkLabel}</span>
              </Button>
            ) : null}

            {canInteract && students.length > 0 ? (
              <div className="hidden pointer-fine:inline-flex items-center gap-1.5 text-xs text-ink-muted">
                <Kbd>J</Kbd>
                <Kbd>K</Kbd>
                <span>move</span>
                <Kbd>P</Kbd>
                <span>present</span>
                <Kbd>A</Kbd>
                <span>absent</span>
                <Kbd>1–9</Kbd>
                <span>status</span>
              </div>
            ) : null}
          </div>
        </div>
        {attendanceQuery.data.state === "TAKEN" &&
        sessionBreakdownCounts.length > 0 ? (
          <div className="border-t border-border-hairline pt-2.5">
            <AttendanceBreakdownBar
              sessionsConducted={students.length}
              totalLabel="Roster"
              statusCounts={sessionBreakdownCounts}
              compact
            />
          </div>
        ) : null}
      </div>

      {students.length === 0 ? (
        <EmptyState
          icon={<Users className="h-5 w-5" aria-hidden="true" />}
          title="No eligible students"
          description="No students were actively enrolled in this session's audience at session start."
        />
      ) : groupedStudents.length === 0 ? (
        <EmptyState
          icon={<Users className="h-5 w-5" aria-hidden="true" />}
          title={
            triageFilter === "unmarked"
              ? "All students marked"
              : "No marked students yet"
          }
          description={
            triageFilter === "unmarked"
              ? "Every student in this session's roster has an attendance status."
              : "Mark students from the All or Unmarked view to record attendance."
          }
        />
      ) : (
        <div
          aria-busy={isFiltering}
          className={`space-y-4 transition-opacity duration-150 ${
            isFiltering ? "opacity-60" : ""
          }`}
        >
          {groupedStudents.map(([bucketLabel, bucketRows]) => (
            <div
              key={bucketLabel}
              className="overflow-hidden rounded-md border border-border-hairline bg-surface"
            >
              <div className="flex items-center justify-between gap-2 border-b border-border-hairline bg-canvas-well px-4 py-2">
                <h3 className="min-w-0 text-xs font-semibold text-ink-muted">
                  {bucketLabel}
                </h3>
                <span className="shrink-0 whitespace-nowrap text-xs text-ink-muted tabular-nums">
                  {bucketRows.length}{" "}
                  {bucketRows.length === 1 ? "student" : "students"}
                </span>
              </div>

              <ul className="divide-y divide-border-hairline">
                {bucketRows.map(({ row, flatIndex }) => {
                  const isFocused = flatIndex === focusedIndex;
                  const isRowPending = pendingStudentIds.has(row.student_id);
                  const activeCustom = customStatuses.find(
                    (s) => s.id === row.status_id,
                  );

                  return (
                    <li
                      key={row.student_id}
                      ref={(el) => {
                        if (el) {
                          rowRefs.current.set(row.student_id, el);
                        } else {
                          rowRefs.current.delete(row.student_id);
                        }
                      }}
                      aria-busy={isRowPending}
                      onMouseEnter={() => {
                        focusedIndexRef.current = flatIndex;
                        setFocusedIndex(flatIndex);
                      }}
                      className={`scroll-mt-28 flex flex-col gap-3 px-4 py-3 transition-[background-color,opacity] duration-150 @sm:flex-row @sm:items-center @sm:justify-between ${
                        isFocused ? "bg-canvas/70" : "hover:bg-canvas/40"
                      } ${isRowPending ? "opacity-75" : ""}`}
                    >
                      <div className="min-w-0 flex-1 space-y-0.5">
                        <div className="flex items-center gap-2">
                          <p className="truncate text-sm font-medium text-ink-strong">
                            {row.name}
                          </p>
                          {isRowPending ? (
                            <span className="shrink-0 text-xs text-ink-muted">
                              Saving…
                            </span>
                          ) : null}
                        </div>
                        <p className="mono-id truncate text-xs text-ink-muted">
                          {row.enrollment_number || row.email}
                        </p>
                      </div>

                      {canInteract ? (
                        <>
                          {/* Desktop / wide container (>= 640px): full inline radiogroup */}
                          <div
                            role="radiogroup"
                            aria-label={`Attendance status for ${row.name}`}
                            className="hidden @sm:flex flex-wrap items-center gap-2"
                          >
                            {selectableStatuses.map((status) => {
                              const checked = row.status_id === status.id;
                              return (
                                <label
                                  key={status.id}
                                  className={`inline-flex h-8 pointer-coarse:min-h-11 cursor-pointer items-center rounded-sm border px-3 text-xs font-medium transition-colors duration-150 has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-primary ${
                                    checked
                                      ? TONE_BADGE_CLASS[status.tone]
                                      : "border-border-control bg-surface text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                                  }`}
                                >
                                  <input
                                    type="radio"
                                    name={`attendance-desktop-${row.student_id}`}
                                    value={status.id}
                                    checked={checked}
                                    onChange={() =>
                                      handleMarkSingle(row, status.id)
                                    }
                                    className="sr-only"
                                  />
                                  <span>{status.label}</span>
                                </label>
                              );
                            })}
                          </div>

                          {/* Compact container (< 640px): Present + Absent + DropdownMenu for custom statuses */}
                          <div
                            role="radiogroup"
                            aria-label={`Attendance status for ${row.name}`}
                            className="flex @sm:hidden flex-wrap items-center gap-2"
                          >
                            {presentStatus ? (
                              <label
                                className={`inline-flex min-h-11 flex-1 cursor-pointer items-center justify-center rounded-sm border px-3 text-xs font-medium has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-primary ${
                                  row.status_id === presentStatus.id
                                    ? TONE_BADGE_CLASS[presentStatus.tone]
                                    : "border-border-control bg-surface text-ink-muted"
                                }`}
                              >
                                <input
                                  type="radio"
                                  name={`attendance-mobile-${row.student_id}`}
                                  value={presentStatus.id}
                                  checked={row.status_id === presentStatus.id}
                                  onChange={() =>
                                    handleMarkSingle(row, presentStatus.id)
                                  }
                                  className="sr-only"
                                />
                                <span>{presentStatus.label}</span>
                              </label>
                            ) : null}
                            {absentStatus ? (
                              <label
                                className={`inline-flex min-h-11 flex-1 cursor-pointer items-center justify-center rounded-sm border px-3 text-xs font-medium has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-primary ${
                                  row.status_id === absentStatus.id
                                    ? TONE_BADGE_CLASS[absentStatus.tone]
                                    : "border-border-control bg-surface text-ink-muted"
                                }`}
                              >
                                <input
                                  type="radio"
                                  name={`attendance-mobile-${row.student_id}`}
                                  value={absentStatus.id}
                                  checked={row.status_id === absentStatus.id}
                                  onChange={() =>
                                    handleMarkSingle(row, absentStatus.id)
                                  }
                                  className="sr-only"
                                />
                                <span>{absentStatus.label}</span>
                              </label>
                            ) : null}
                            {customStatuses.length > 0 ? (
                              <DropdownMenu>
                                <DropdownMenuTrigger asChild>
                                  <button
                                    type="button"
                                    aria-label={`More statuses for ${row.name}`}
                                    className={`inline-flex min-h-11 items-center gap-1 rounded-sm border px-2.5 text-xs font-medium ${
                                      activeCustom
                                        ? TONE_BADGE_CLASS[activeCustom.tone]
                                        : "border-border-control bg-surface text-ink-muted"
                                    }`}
                                  >
                                    <span>
                                      {activeCustom
                                        ? activeCustom.label
                                        : "More"}
                                    </span>
                                    {activeCustom ? (
                                      <ChevronDown
                                        className="h-3.5 w-3.5"
                                        aria-hidden="true"
                                      />
                                    ) : (
                                      <MoreHorizontal
                                        className="h-4 w-4"
                                        aria-hidden="true"
                                      />
                                    )}
                                  </button>
                                </DropdownMenuTrigger>
                                <DropdownMenuContent align="end">
                                  {customStatuses.map((status) => (
                                    <DropdownMenuItem
                                      key={status.id}
                                      onSelect={() =>
                                        handleMarkSingle(row, status.id)
                                      }
                                    >
                                      <span>{status.label}</span>
                                    </DropdownMenuItem>
                                  ))}
                                </DropdownMenuContent>
                              </DropdownMenu>
                            ) : null}
                          </div>
                        </>
                      ) : row.status_label && row.status_tone ? (
                        <span
                          className={`inline-flex shrink-0 items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${TONE_BADGE_CLASS[row.status_tone]}`}
                        >
                          {row.status_label}
                        </span>
                      ) : (
                        <span className="inline-flex shrink-0 items-center rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-muted">
                          Unmarked
                        </span>
                      )}
                    </li>
                  );
                })}
              </ul>
            </div>
          ))}
        </div>
      )}

      <Dialog
        open={overrideDialogOpen}
        onOpenChange={(open) => {
          setOverrideDialogOpen(open);
          if (!open) {
            setPendingOverrideVars(null);
            setOverrideReasonDraft("");
          }
        }}
      >
        <DialogContent
          className="sm:max-w-md"
          onInteractOutside={(event) => {
            if (overrideReasonDraft.trim().length > 0) {
              event.preventDefault();
            }
          }}
        >
          <DialogHeader>
            <DialogTitle>Override locked attendance</DialogTitle>
            <DialogDescription>
              This session is locked. Provide a clear reason (10–500 characters)
              for the audit log before saving changes.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-1.5">
            <label
              htmlFor="attendance-override-reason"
              className="block text-sm font-medium text-ink-strong"
            >
              Override reason
            </label>
            <textarea
              id="attendance-override-reason"
              rows={3}
              maxLength={500}
              value={overrideReasonDraft}
              onChange={(event) => setOverrideReasonDraft(event.target.value)}
              onKeyDown={(event) => {
                if (
                  (event.metaKey || event.ctrlKey) &&
                  event.key === "Enter" &&
                  !event.nativeEvent.isComposing &&
                  event.keyCode !== 229
                ) {
                  if (
                    overrideReasonDraft.trim().length >= 10 &&
                    !saveMutation.isPending &&
                    pendingOverrideVars
                  ) {
                    event.preventDefault();
                    const reason = overrideReasonDraft.trim();
                    const vars = {
                      ...pendingOverrideVars,
                      overrideReason: reason,
                    };
                    setOverrideDialogOpen(false);
                    setPendingOverrideVars(null);
                    setOverrideReasonDraft("");
                    saveMutation.mutate(vars, {
                      onSuccess: () => {
                        toast.success("Attendance override saved.");
                      },
                    });
                  }
                }
              }}
              placeholder="e.g. Late medical certificate verified by department office."
              className="w-full rounded-sm border border-border-control bg-surface p-2.5 text-sm text-ink-strong placeholder:text-ink-muted"
            />
            <p className="text-xs text-ink-muted tabular-nums">
              {overrideReasonDraft.trim().length} / 500 characters (minimum 10)
            </p>
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOverrideDialogOpen(false);
                setPendingOverrideVars(null);
                setOverrideReasonDraft("");
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              disabled={
                overrideReasonDraft.trim().length < 10 ||
                saveMutation.isPending ||
                !pendingOverrideVars
              }
              onClick={() => {
                if (!pendingOverrideVars) {
                  return;
                }
                const reason = overrideReasonDraft.trim();
                const vars = { ...pendingOverrideVars, overrideReason: reason };
                setOverrideDialogOpen(false);
                setPendingOverrideVars(null);
                setOverrideReasonDraft("");
                saveMutation.mutate(vars, {
                  onSuccess: () => {
                    toast.success("Attendance override saved.");
                  },
                });
              }}
            >
              Save override
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  );
}
