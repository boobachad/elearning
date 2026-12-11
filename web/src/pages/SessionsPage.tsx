import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Calendar,
  ChevronLeft,
  ChevronRight,
  List,
  Plus,
  Search,
  X,
} from "lucide-react";
import { type FormEvent, useEffect, useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicHierarchyResponse,
  type AcademicSubBatch,
  ApiRequestError,
  apiClient,
  type Role,
  type SessionCalendarDaySummary,
  type SessionGroupType,
  type SessionLifecycleFilter,
  type SpecialGroup,
  type Subject,
  type TeachingSessionSummary,
  type TierLevelOptions,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { canStartSession, type canViewSessionContent } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";
import { Combobox, type ComboboxOption } from "../components/Combobox";
import {
  PrefixFilterBar,
  type TierSelectionMap,
} from "../components/PrefixFilterBar";
import {
  formatStartedAt,
  SessionStatusBadge,
  SessionTimeline,
} from "../components/SessionTimeline";
import { fetchAllAcademicGroups } from "../lib/academicGroups";
import {
  addDaysToDateStr,
  formatDateInTz,
  getDayOfWeek,
  getLast30DaysFromIso,
  resolveBrowserTimeZone,
  SESSIONS_LIST_PAGE_SIZE,
  startOfDayIsoInTz,
} from "../lib/prefetch";

export { formatStartedAt, SessionStatusBadge };

type GroupTypeFilter = "ALL" | SessionGroupType;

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

function StartSessionDialog({
  viewerRole,
  initialGroupType,
  initialGroupId,
  initialSubjectId,
  onClose,
  onCreated,
}: {
  viewerRole: Role;
  initialGroupType: SessionGroupType;
  initialGroupId: string;
  initialSubjectId: string;
  onClose: () => void;
  onCreated: (slug: string) => Promise<void>;
}) {
  const [groupType, setGroupType] =
    useState<SessionGroupType>(initialGroupType);
  const [title, setTitle] = useState("");
  const [selectedGroupIds, setSelectedGroupIds] = useState<string[]>(() =>
    initialGroupId ? [initialGroupId] : [],
  );
  const [groupPickerValue, setGroupPickerValue] = useState("");
  const [selectedTiers, setSelectedTiers] = useState<TierSelectionMap>({});
  const [subBatchId, setSubBatchId] = useState("");
  const [subjectId, setSubjectId] = useState(initialSubjectId);
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const tierParams = useMemo(
    () =>
      Object.entries(selectedTiers)
        .filter(([, value]) => value !== "")
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([key, value]) => `${key}:${value}`),
    [selectedTiers],
  );

  const hierarchyQuery = useQuery({
    queryKey: ["academic-hierarchy"],
    enabled: groupType === "ACADEMIC",
    queryFn: async (): Promise<AcademicHierarchyResponse> => {
      const res = await apiClient.GET("/api/v1/academic-hierarchy");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic hierarchy.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const tierOptionsQuery = useQuery({
    queryKey: ["academic-groups", "tier-options", "start-session", tierParams],
    enabled: groupType === "ACADEMIC" && Boolean(hierarchyQuery.data),
    queryFn: async (): Promise<TierLevelOptions[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups/tier-options", {
        params: {
          query: {
            tier: tierParams.length > 0 ? tierParams : undefined,
            lifecycle: "OPEN",
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load tier options.",
        );
      }
      return res.data.levels;
    },
    retry: false,
  });

  const openAcademicGroupsQuery = useQuery({
    queryKey: ["academic-groups", "open-for-start-session", tierParams],
    enabled: groupType === "ACADEMIC",
    queryFn: async ({ signal }): Promise<AcademicGroup[]> => {
      const items = await fetchAllAcademicGroups(
        {
          tier: tierParams.length > 0 ? tierParams : undefined,
          lifecycle: "OPEN",
        },
        "Unable to load OPEN academic groups.",
        signal,
      );
      return items.filter((g) => g.lifecycle_state === "OPEN");
    },
    retry: false,
  });

  const openSpecialGroupsQuery = useQuery({
    queryKey: ["special-groups", "open-for-start-session"],
    enabled: groupType === "SPECIAL",
    queryFn: async (): Promise<SpecialGroup[]> => {
      const res = await apiClient.GET("/api/v1/special-groups", {
        params: { query: { lifecycle: "OPEN" } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load OPEN special groups.",
        );
      }
      return res.data.items.filter((g) => g.lifecycle_state === "OPEN");
    },
    retry: false,
  });

  const mappedSubjectsQuery = useQuery({
    queryKey: ["subjects", "mapped-to-groups", selectedGroupIds],
    enabled: groupType === "ACADEMIC" && selectedGroupIds.length > 0,
    queryFn: async (): Promise<Subject[]> => {
      const lists = await Promise.all(
        selectedGroupIds.map(async (gid) => {
          const res = await apiClient.GET("/api/v1/subjects", {
            params: { query: { academic_group_id: gid } },
          });
          if (res.error || !res.data) {
            throw toApiRequestError(
              res.response.status,
              res.error,
              "Unable to load mapped subjects.",
            );
          }
          return res.data.items;
        }),
      );
      if (lists.length === 0) {
        return [];
      }
      let common = lists[0];
      for (let i = 1; i < lists.length; i += 1) {
        const nextIds = new Set(lists[i].map((s) => s.id));
        common = common.filter((s) => nextIds.has(s.id));
      }
      return common;
    },
    retry: false,
  });

  const specialSubjectsQuery = useQuery({
    queryKey: ["subjects", "for-special-session", viewerRole],
    enabled: groupType === "SPECIAL",
    queryFn: async (): Promise<Subject[]> => {
      const res = await apiClient.GET("/api/v1/subjects", {
        params:
          viewerRole === "GUEST_INSTRUCTOR"
            ? { query: { for_session_start: true } }
            : undefined,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load subjects.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const selectedSet = useMemo(
    () => new Set(selectedGroupIds),
    [selectedGroupIds],
  );

  const availableGroups = useMemo(() => {
    if (groupType === "ACADEMIC") {
      return (openAcademicGroupsQuery.data ?? []).map((g) => ({
        id: g.id,
        slug: g.slug,
        label: g.label,
        hint: g.anchor_id,
      }));
    }
    return (openSpecialGroupsQuery.data ?? []).map((g) => ({
      id: g.id,
      slug: g.slug,
      label: g.name,
      hint: g.anchor_id,
    }));
  }, [groupType, openAcademicGroupsQuery.data, openSpecialGroupsQuery.data]);

  const singleAcademicGroupId =
    groupType === "ACADEMIC" && selectedGroupIds.length === 1
      ? selectedGroupIds[0]
      : null;

  const singleAcademicGroupSlug = useMemo(() => {
    if (!singleAcademicGroupId) {
      return null;
    }
    const match = (openAcademicGroupsQuery.data ?? []).find(
      (g) => g.id === singleAcademicGroupId,
    );
    return match?.slug ?? null;
  }, [singleAcademicGroupId, openAcademicGroupsQuery.data]);

  const subBatchesQuery = useQuery({
    queryKey: ["academic-group", singleAcademicGroupSlug, "sub-batches"],
    enabled: Boolean(singleAcademicGroupSlug),
    queryFn: async (): Promise<AcademicSubBatch[]> => {
      if (!singleAcademicGroupSlug) {
        return [];
      }
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/sub-batches",
        {
          params: { path: { slug: singleAcademicGroupSlug } },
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

  const subBatchOptions = useMemo<ComboboxOption[]>(() => {
    return (subBatchesQuery.data ?? []).map((sb) => ({
      value: sb.id,
      label: sb.name,
      hint: `${sb.active_student_count} active`,
    }));
  }, [subBatchesQuery.data]);

  const groupOptions = useMemo<ComboboxOption[]>(
    () =>
      availableGroups
        .filter((g) => !selectedSet.has(g.id))
        .map((g) => ({
          value: g.id,
          label: g.label,
          hint: g.hint,
        })),
    [availableGroups, selectedSet],
  );

  const selectedGroupDetails = useMemo(
    () =>
      selectedGroupIds.map((id) => {
        const match = availableGroups.find((g) => g.id === id);
        return { id, label: match?.label ?? id };
      }),
    [availableGroups, selectedGroupIds],
  );

  const subjectOptions = useMemo<ComboboxOption[]>(() => {
    const source =
      groupType === "ACADEMIC"
        ? (mappedSubjectsQuery.data ?? [])
        : (specialSubjectsQuery.data ?? []);
    return source.map((s) => ({
      value: s.id,
      label: `${s.subject_code} — ${s.name}`,
    }));
  }, [groupType, mappedSubjectsQuery.data, specialSubjectsQuery.data]);

  const handleGroupTypeChange = (nextType: SessionGroupType) => {
    setGroupType(nextType);
    setSelectedGroupIds([]);
    setGroupPickerValue("");
    setSelectedTiers({});
    setSubBatchId("");
    setSubjectId("");
    setErrorMessage(null);
  };

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    const trimmedTitle = title.trim();
    if (!trimmedTitle) {
      setErrorMessage("Session title is required.");
      return;
    }
    if (selectedGroupIds.length === 0) {
      setErrorMessage("Select at least one OPEN participating group.");
      return;
    }
    if (groupType === "ACADEMIC" && !subjectId) {
      setErrorMessage("Select a mapped subject for this academic session.");
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/sessions", {
        body:
          groupType === "ACADEMIC"
            ? {
                title: trimmedTitle,
                group_type: "ACADEMIC",
                subject_id: subjectId,
                academic_group_ids: selectedGroupIds,
                sub_batch_id:
                  selectedGroupIds.length === 1 && subBatchId
                    ? subBatchId
                    : null,
              }
            : {
                title: trimmedTitle,
                group_type: "SPECIAL",
                subject_id: subjectId ? subjectId : null,
                special_group_ids: selectedGroupIds,
              },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to start teaching session.",
        );
      }
      toast.success("Teaching session started.");
      await onCreated(res.data.slug);
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to start teaching session.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="start-session-dialog-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="start-session-dialog-title"
            className="text-lg font-semibold text-ink-strong"
          >
            Start session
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

        <form
          onSubmit={(event) => {
            void handleSubmit(event);
          }}
          className="space-y-4"
          noValidate
        >
          <div className="space-y-1.5">
            <label
              htmlFor="start-session-group-type"
              className="block text-sm font-medium text-ink-strong"
            >
              Group type
            </label>
            <select
              id="start-session-group-type"
              value={groupType}
              onChange={(event) =>
                handleGroupTypeChange(event.target.value as SessionGroupType)
              }
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ACADEMIC">Academic groups</option>
              <option value="SPECIAL">Special groups</option>
            </select>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="start-session-title"
              className="block text-sm font-medium text-ink-strong"
            >
              Session title
            </label>
            <input
              id="start-session-title"
              type="text"
              required
              value={title}
              onChange={(event) => setTitle(event.target.value)}
              placeholder="e.g. Week 3: Graph Traversal"
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted"
            />
          </div>

          {groupType === "ACADEMIC" &&
          hierarchyQuery.data &&
          hierarchyQuery.data.levels.length > 0 ? (
            <PrefixFilterBar
              levels={hierarchyQuery.data.levels}
              tierOptions={tierOptionsQuery.data ?? []}
              selectedTiers={selectedTiers}
              onTierChange={(next) => setSelectedTiers(next)}
              lifecycle="OPEN"
              onLifecycleChange={() => {}}
              searchQuery=""
              onSearchQueryChange={() => {}}
              totalResults={
                openAcademicGroupsQuery.isPending
                  ? undefined
                  : availableGroups.length
              }
              isLoading={openAcademicGroupsQuery.isPending}
              compact={true}
            />
          ) : null}

          <div className="space-y-2">
            <Combobox
              id="start-session-group-picker"
              label={
                groupType === "ACADEMIC"
                  ? "Participating OPEN academic groups"
                  : "Participating OPEN special groups"
              }
              value={groupPickerValue}
              options={groupOptions}
              onChange={(nextId) => {
                if (nextId && !selectedSet.has(nextId)) {
                  setSelectedGroupIds((prev) => [...prev, nextId]);
                  setGroupPickerValue("");
                  if (groupType === "ACADEMIC") {
                    setSubBatchId("");
                    setSubjectId("");
                  }
                }
              }}
              placeholder="Search OPEN groups to add..."
              emptyText="No OPEN groups available"
            />

            {selectedGroupDetails.length > 0 ? (
              <div className="flex flex-wrap gap-2">
                {selectedGroupDetails.map((grp) => (
                  <span
                    key={grp.id}
                    className={
                      selectedGroupDetails.length === 1
                        ? "inline-flex items-center gap-1.5 rounded-sm border border-primary bg-surface-tint px-3.5 py-1.5 text-sm font-semibold text-primary-hover"
                        : "inline-flex items-center gap-1.5 rounded-sm border border-border-hairline bg-surface-muted px-3 py-1 text-sm font-medium text-ink-strong"
                    }
                  >
                    <span>{grp.label}</span>
                    <button
                      type="button"
                      aria-label={`Remove ${grp.label}`}
                      onClick={() => {
                        setSelectedGroupIds((prev) =>
                          prev.filter((id) => id !== grp.id),
                        );
                        if (groupType === "ACADEMIC") {
                          setSubBatchId("");
                          setSubjectId("");
                        }
                      }}
                      className="inline-flex h-5 w-5 items-center justify-center rounded-xs text-ink-muted hover:text-status-red-text"
                    >
                      <X className="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                  </span>
                ))}
              </div>
            ) : null}
          </div>

          {groupType === "ACADEMIC" && selectedGroupIds.length === 1 ? (
            <Combobox
              id="start-session-sub-batch"
              label="Sub-batch (optional)"
              value={subBatchId}
              options={subBatchOptions}
              onChange={setSubBatchId}
              clearable={true}
              placeholder="Whole cohort (all students)"
              emptyText="No sub-batches defined for this cohort"
              helperText={
                subBatchOptions.length === 0 && !subBatchesQuery.isFetching
                  ? "No sub-batches defined for this cohort. Session will include all students."
                  : "Optional. Target one sub-batch or leave blank for the whole cohort."
              }
              required={false}
            />
          ) : null}

          {groupType === "ACADEMIC" ? (
            <Combobox
              id="start-session-subject"
              label="Subject"
              value={subjectId}
              options={subjectOptions}
              onChange={setSubjectId}
              disabled={selectedGroupIds.length === 0}
              placeholder={
                selectedGroupIds.length === 0
                  ? "Select an OPEN group first"
                  : "Search mapped subjects..."
              }
              helperText={
                selectedGroupIds.length === 0
                  ? "Select at least one OPEN academic group to load mapped subjects."
                  : subjectOptions.length === 0 &&
                      !mappedSubjectsQuery.isFetching
                    ? "No mapped subjects shared across selected groups."
                    : undefined
              }
              required={true}
            />
          ) : (
            <Combobox
              id="start-session-subject"
              label="Subject (optional)"
              value={subjectId}
              options={subjectOptions}
              onChange={setSubjectId}
              clearable={true}
              placeholder="Search subjects (optional)..."
              helperText={
                specialSubjectsQuery.isError
                  ? "Optional. Leave blank if this special session has no subject tag."
                  : "Optional. Tag a subject or leave blank."
              }
              required={false}
            />
          )}

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            <button
              type="button"
              disabled={submitting}
              onClick={onClose}
              className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
            >
              {submitting ? "Starting..." : "Start session"}
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

/** Shared session summary list enforcing No Peeping on peer instructor sessions. */
/** Shared session summary list rendering date-badged timeline rows with No Peeping enforcement. */
export function SessionSummaryList({
  sessions,
  viewerRole,
  viewerId,
  emptyMessage,
}: {
  sessions: readonly TeachingSessionSummary[];
  viewerRole: Parameters<typeof canViewSessionContent>[0];
  viewerId: string;
  emptyMessage: string;
}) {
  return (
    <SessionTimeline
      sessions={sessions}
      viewerRole={viewerRole}
      viewerId={viewerId}
      emptyMessage={emptyMessage}
      showOpenButton={true}
      datePrefix="Started"
    />
  );
}

type SessionViewMode = "LIST" | "CALENDAR";
type CalendarGranularity = "MONTH" | "WEEK";
type DateFilterState =
  | { kind: "LAST_30_DAYS" }
  | { kind: "ALL" }
  | { kind: "DAY"; date: string };

const WEEKDAY_LABELS = [
  "Sun",
  "Mon",
  "Tue",
  "Wed",
  "Thu",
  "Fri",
  "Sat",
] as const;
const DAY_DRAWER_LIMIT = 200;

function shiftMonthDateStr(dateStr: string, deltaMonths: number): string {
  const [y, m] = dateStr.split("-").map(Number);
  const shifted = new Date(Date.UTC(y, m - 1 + deltaMonths, 1));
  return `${shifted.getUTCFullYear()}-${String(shifted.getUTCMonth() + 1).padStart(2, "0")}-01`;
}

function buildCalendarWindow(
  cursorDate: string,
  granularity: CalendarGranularity,
): {
  gridStart: string;
  gridEndExclusive: string;
  periodLabel: string;
  cells: Array<{ date: string; dayNum: number; inMonth: boolean }>;
} {
  if (granularity === "WEEK") {
    const startOffset = getDayOfWeek(cursorDate);
    const gridStart = addDaysToDateStr(cursorDate, -startOffset);
    const gridEndExclusive = addDaysToDateStr(gridStart, 7);
    const weekEnd = addDaysToDateStr(gridStart, 6);
    const cells = Array.from({ length: 7 }, (_, i) => {
      const date = addDaysToDateStr(gridStart, i);
      return {
        date,
        dayNum: Number(date.slice(8, 10)),
        inMonth: true,
      };
    });
    return {
      gridStart,
      gridEndExclusive,
      periodLabel: `${gridStart} – ${weekEnd}`,
      cells,
    };
  }

  const [y, m] = cursorDate.split("-").map(Number);
  const yearMonth = cursorDate.slice(0, 7);
  const firstOfMonth = `${yearMonth}-01`;
  const startOffset = getDayOfWeek(firstOfMonth);
  const gridStart = addDaysToDateStr(firstOfMonth, -startOffset);
  const daysInMonth = new Date(Date.UTC(y, m, 0)).getUTCDate();
  const totalCells = Math.ceil((startOffset + daysInMonth) / 7) * 7;
  const gridEndExclusive = addDaysToDateStr(gridStart, totalCells);
  const periodLabel = new Intl.DateTimeFormat("en-US", {
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  }).format(new Date(Date.UTC(y, m - 1, 1)));
  const cells = Array.from({ length: totalCells }, (_, i) => {
    const date = addDaysToDateStr(gridStart, i);
    return {
      date,
      dayNum: Number(date.slice(8, 10)),
      inMonth: date.startsWith(yearMonth),
    };
  });
  return { gridStart, gridEndExclusive, periodLabel, cells };
}

/** Teaching sessions list & calendar with search, group/lifecycle filters, No Peeping enforcement, and Start Session modal. */
export function SessionsPage() {
  const { person } = useAuth();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const tz = useMemo(() => resolveBrowserTimeZone(), []);
  const todayStr = useMemo(() => formatDateInTz(new Date(), tz), [tz]);

  const activeRole = person?.active_role ?? null;
  const [prevRole, setPrevRole] = useState<Role | null>(activeRole);

  const [viewMode, setViewMode] = useState<SessionViewMode>("LIST");
  const [calendarGranularity, setCalendarGranularity] =
    useState<CalendarGranularity>("MONTH");
  const [cursorDate, setCursorDate] = useState<string>(() => todayStr);
  const [selectedCalendarDay, setSelectedCalendarDay] = useState<string | null>(
    null,
  );

  const [q, setQ] = useState("");
  const [groupTypeFilter, setGroupTypeFilter] =
    useState<GroupTypeFilter>("ALL");
  const [lifecycleFilter, setLifecycleFilter] =
    useState<SessionLifecycleFilter>("ALL");
  const [dateFilter, setDateFilter] = useState<DateFilterState>(() =>
    activeRole && activeRole !== "STUDENT"
      ? { kind: "LAST_30_DAYS" }
      : { kind: "ALL" },
  );
  const [offset, setOffset] = useState(0);
  const [startModalOpen, setStartModalOpen] = useState(
    () => searchParams.get("start") === "1",
  );

  if (activeRole !== prevRole) {
    setPrevRole(activeRole);
    setDateFilter(
      activeRole && activeRole !== "STUDENT"
        ? { kind: "LAST_30_DAYS" }
        : { kind: "ALL" },
    );
    setOffset(0);
  }

  const canStart = person ? canStartSession(person.active_role) : false;

  useEffect(() => {
    if (searchParams.get("start") === "1" && canStart) {
      setStartModalOpen(true);
    }
  }, [canStart, searchParams]);

  useEffect(() => {
    if (!selectedCalendarDay) {
      return;
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setSelectedCalendarDay(null);
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [selectedCalendarDay]);

  const initialGroupType: SessionGroupType =
    searchParams.get("group_type") === "SPECIAL" ? "SPECIAL" : "ACADEMIC";
  const initialGroupId =
    initialGroupType === "SPECIAL"
      ? (searchParams.get("special_group_id") ?? "")
      : (searchParams.get("academic_group_id") ?? "");
  const initialSubjectId = searchParams.get("subject_id") ?? "";

  const { fromIso, toIso } = useMemo(() => {
    if (dateFilter.kind === "LAST_30_DAYS") {
      return { fromIso: getLast30DaysFromIso(tz), toIso: undefined };
    }
    if (dateFilter.kind === "DAY") {
      return {
        fromIso: startOfDayIsoInTz(dateFilter.date, tz),
        toIso: startOfDayIsoInTz(addDaysToDateStr(dateFilter.date, 1), tz),
      };
    }
    return { fromIso: undefined, toIso: undefined };
  }, [dateFilter, tz]);

  const sessionsQuery = useQuery({
    queryKey: [
      "sessions",
      "list",
      q,
      groupTypeFilter,
      lifecycleFilter,
      fromIso ?? "",
      toIso ?? "",
      SESSIONS_LIST_PAGE_SIZE,
      offset,
    ],
    enabled: viewMode === "LIST",
    queryFn: async (): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
    }> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: {
          query: {
            q: q.trim() || undefined,
            group_type: groupTypeFilter === "ALL" ? undefined : groupTypeFilter,
            lifecycle_state:
              lifecycleFilter === "ALL" ? undefined : lifecycleFilter,
            from: fromIso,
            to: toIso,
            limit: SESSIONS_LIST_PAGE_SIZE,
            offset,
          },
        },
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

  const calendarWindow = useMemo(
    () => buildCalendarWindow(cursorDate, calendarGranularity),
    [calendarGranularity, cursorDate],
  );

  const calendarFromIso = useMemo(
    () => startOfDayIsoInTz(calendarWindow.gridStart, tz),
    [calendarWindow.gridStart, tz],
  );
  const calendarToIso = useMemo(
    () => startOfDayIsoInTz(calendarWindow.gridEndExclusive, tz),
    [calendarWindow.gridEndExclusive, tz],
  );

  const calendarSummaryQuery = useQuery({
    queryKey: [
      "sessions",
      "calendar-summary",
      calendarFromIso,
      calendarToIso,
      tz,
      q,
      groupTypeFilter,
      lifecycleFilter,
    ],
    enabled: viewMode === "CALENDAR",
    queryFn: async (): Promise<SessionCalendarDaySummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions/calendar-summary", {
        params: {
          query: {
            from: calendarFromIso,
            to: calendarToIso,
            tz,
            q: q.trim() || undefined,
            group_type: groupTypeFilter === "ALL" ? undefined : groupTypeFilter,
            lifecycle_state:
              lifecycleFilter === "ALL" ? undefined : lifecycleFilter,
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load calendar summary.",
        );
      }
      return res.data.days;
    },
    retry: false,
  });

  const dayDrawerQuery = useQuery({
    queryKey: [
      "sessions",
      "calendar-day",
      selectedCalendarDay,
      tz,
      q,
      groupTypeFilter,
      lifecycleFilter,
    ],
    enabled: viewMode === "CALENDAR" && Boolean(selectedCalendarDay),
    queryFn: async (): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
    }> => {
      const day = selectedCalendarDay as string;
      const res = await apiClient.GET("/api/v1/sessions", {
        params: {
          query: {
            from: startOfDayIsoInTz(day, tz),
            to: startOfDayIsoInTz(addDaysToDateStr(day, 1), tz),
            limit: DAY_DRAWER_LIMIT,
            offset: 0,
            q: q.trim() || undefined,
            group_type: groupTypeFilter === "ALL" ? undefined : groupTypeFilter,
            lifecycle_state:
              lifecycleFilter === "ALL" ? undefined : lifecycleFilter,
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load sessions for selected day.",
        );
      }
      return {
        items: res.data.items,
        totalCount: res.data.total_count ?? res.data.items.length,
      };
    },
    retry: false,
  });

  const daySummaryByDate = useMemo(() => {
    const map = new Map<string, SessionCalendarDaySummary>();
    for (const day of calendarSummaryQuery.data ?? []) {
      map.set(day.date, day);
    }
    return map;
  }, [calendarSummaryQuery.data]);

  const closeStartModal = () => {
    setStartModalOpen(false);
    if (searchParams.has("start")) {
      const next = new URLSearchParams(searchParams);
      next.delete("start");
      next.delete("group_type");
      next.delete("academic_group_id");
      next.delete("special_group_id");
      next.delete("subject_id");
      setSearchParams(next, { replace: true });
    }
  };

  const sessions = sessionsQuery.data?.items ?? [];
  const totalCount = sessionsQuery.data?.totalCount ?? 0;
  const rangeStart = totalCount === 0 ? 0 : offset + 1;
  const rangeEnd = Math.min(offset + sessions.length, totalCount);
  const canPrevPage = offset > 0;
  const canNextPage = offset + SESSIONS_LIST_PAGE_SIZE < totalCount;

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
            Teaching sessions
          </h1>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <fieldset
            aria-label="Session view mode"
            className="inline-flex rounded-sm border border-border-hairline bg-surface-muted p-0.5"
          >
            <button
              type="button"
              aria-pressed={viewMode === "LIST"}
              onClick={() => {
                setViewMode("LIST");
                setSelectedCalendarDay(null);
              }}
              className={`inline-flex h-8 items-center gap-1.5 rounded-xs px-3 text-xs font-medium transition-colors duration-150 ${
                viewMode === "LIST"
                  ? "bg-surface text-ink-strong shadow-control"
                  : "text-ink-muted hover:text-ink-strong"
              }`}
            >
              <List className="h-3.5 w-3.5" aria-hidden="true" />
              <span>List</span>
            </button>
            <button
              type="button"
              aria-pressed={viewMode === "CALENDAR"}
              onClick={() => setViewMode("CALENDAR")}
              className={`inline-flex h-8 items-center gap-1.5 rounded-xs px-3 text-xs font-medium transition-colors duration-150 ${
                viewMode === "CALENDAR"
                  ? "bg-surface text-ink-strong shadow-control"
                  : "text-ink-muted hover:text-ink-strong"
              }`}
            >
              <Calendar className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Calendar</span>
            </button>
          </fieldset>

          {canStart ? (
            <button
              type="button"
              onClick={() => setStartModalOpen(true)}
              className="inline-flex h-10 items-center gap-1.5 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Start session</span>
            </button>
          ) : null}
        </div>
      </header>

      <section
        aria-label="Filter sessions"
        className="rounded-md border border-border-hairline bg-surface p-4"
      >
        <div className="grid grid-cols-1 gap-4 md:grid-cols-4 md:items-end">
          <div className="md:col-span-2 space-y-1.5">
            <label
              htmlFor="sessions-search-q"
              className="block text-sm font-medium text-ink-strong"
            >
              Search sessions
            </label>
            <div className="relative">
              <Search
                className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
                aria-hidden="true"
              />
              <input
                id="sessions-search-q"
                type="search"
                value={q}
                onChange={(event) => {
                  setQ(event.target.value);
                  setOffset(0);
                }}
                placeholder="Search title, subject, or group..."
                className="h-10 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="sessions-group-type-filter"
              className="block text-sm font-medium text-ink-strong"
            >
              Group type
            </label>
            <select
              id="sessions-group-type-filter"
              value={groupTypeFilter}
              onChange={(event) => {
                setGroupTypeFilter(event.target.value as GroupTypeFilter);
                setOffset(0);
              }}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ALL">ALL</option>
              <option value="ACADEMIC">ACADEMIC</option>
              <option value="SPECIAL">SPECIAL</option>
            </select>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="sessions-lifecycle-filter"
              className="block text-sm font-medium text-ink-strong"
            >
              Lifecycle
            </label>
            <select
              id="sessions-lifecycle-filter"
              value={lifecycleFilter}
              onChange={(event) => {
                setLifecycleFilter(
                  event.target.value as SessionLifecycleFilter,
                );
                setOffset(0);
              }}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ALL">ALL</option>
              <option value="LIVE">LIVE</option>
              <option value="ENDED">ENDED</option>
              <option value="LOCKED">LOCKED</option>
            </select>
          </div>
        </div>

        <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            {viewMode === "LIST" && dateFilter.kind !== "ALL" ? (
              <span className="inline-flex items-center gap-2 rounded-sm border border-border-hairline bg-surface-tint px-2.5 py-1 text-xs font-medium text-ink-strong">
                <span>
                  {dateFilter.kind === "LAST_30_DAYS"
                    ? "Last 30 days"
                    : `Date: ${dateFilter.date}`}
                </span>
                <button
                  type="button"
                  onClick={() => {
                    setDateFilter({ kind: "ALL" });
                    setOffset(0);
                  }}
                  className="inline-flex items-center gap-1 rounded-xs px-1.5 py-0.5 text-xs font-semibold text-primary hover:bg-primary-soft"
                >
                  <span>All dates</span>
                  <X className="h-3 w-3" aria-hidden="true" />
                </button>
              </span>
            ) : null}
          </div>

          <button
            type="button"
            onClick={() => {
              setQ("");
              setGroupTypeFilter("ALL");
              setLifecycleFilter("ALL");
              setDateFilter({ kind: "ALL" });
              setOffset(0);
            }}
            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
          >
            Clear filters
          </button>
        </div>
      </section>

      {viewMode === "LIST" ? (
        <>
          {sessionsQuery.error ? (
            <AlertBanner
              variant="error"
              message={
                sessionsQuery.error instanceof ApiRequestError
                  ? sessionsQuery.error.message
                  : "Unable to load teaching sessions."
              }
            />
          ) : null}

          <section aria-label="Teaching sessions list" className="space-y-4">
            {sessionsQuery.isPending ? (
              <div
                className="space-y-3 rounded-md border border-border-hairline bg-surface p-5"
                aria-busy="true"
              >
                <div className="h-5 w-1/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                <div className="h-14 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                <div className="h-14 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
              </div>
            ) : person ? (
              <>
                {sessions.length === 0 ? (
                  <div className="rounded-md border border-border-hairline bg-surface">
                    <SessionSummaryList
                      sessions={sessions}
                      viewerRole={person.active_role}
                      viewerId={person.id}
                      emptyMessage="No teaching sessions match your current filters."
                    />
                  </div>
                ) : (
                  <SessionSummaryList
                    sessions={sessions}
                    viewerRole={person.active_role}
                    viewerId={person.id}
                    emptyMessage="No teaching sessions match your current filters."
                  />
                )}

                {totalCount > 0 ? (
                  <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border-hairline bg-surface px-4 py-3 text-sm">
                    <span className="text-ink-muted tabular-nums">
                      Showing {rangeStart}–{rangeEnd} of {totalCount} sessions
                    </span>
                    {totalCount > SESSIONS_LIST_PAGE_SIZE ? (
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          disabled={!canPrevPage}
                          onClick={() =>
                            setOffset((prev) =>
                              Math.max(0, prev - SESSIONS_LIST_PAGE_SIZE),
                            )
                          }
                          className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                        >
                          Previous
                        </button>
                        <button
                          type="button"
                          disabled={!canNextPage}
                          onClick={() =>
                            setOffset((prev) => prev + SESSIONS_LIST_PAGE_SIZE)
                          }
                          className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                        >
                          Next
                        </button>
                      </div>
                    ) : null}
                  </div>
                ) : null}
              </>
            ) : null}
          </section>
        </>
      ) : (
        <section aria-label="Teaching sessions calendar" className="space-y-4">
          {calendarSummaryQuery.error ? (
            <AlertBanner
              variant="error"
              message={
                calendarSummaryQuery.error instanceof ApiRequestError
                  ? calendarSummaryQuery.error.message
                  : "Unable to load calendar summary."
              }
            />
          ) : null}

          <div className="rounded-md border border-border-hairline bg-surface">
            <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  aria-label="Previous period"
                  onClick={() => {
                    setSelectedCalendarDay(null);
                    setCursorDate((prev) =>
                      calendarGranularity === "MONTH"
                        ? shiftMonthDateStr(prev, -1)
                        : addDaysToDateStr(prev, -7),
                    );
                  }}
                  className="inline-flex h-8 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
                >
                  <ChevronLeft className="h-4 w-4" aria-hidden="true" />
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setSelectedCalendarDay(null);
                    setCursorDate(todayStr);
                  }}
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Today
                </button>
                <button
                  type="button"
                  aria-label="Next period"
                  onClick={() => {
                    setSelectedCalendarDay(null);
                    setCursorDate((prev) =>
                      calendarGranularity === "MONTH"
                        ? shiftMonthDateStr(prev, 1)
                        : addDaysToDateStr(prev, 7),
                    );
                  }}
                  className="inline-flex h-8 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
                >
                  <ChevronRight className="h-4 w-4" aria-hidden="true" />
                </button>
                <h2 className="ml-2 text-base font-semibold text-ink-strong tabular-nums">
                  {calendarWindow.periodLabel}
                </h2>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <span className="mono-id rounded-xs border border-border-hairline bg-canvas-well px-2 py-1 text-xs text-ink-muted">
                  {tz}
                </span>
                <fieldset
                  aria-label="Calendar granularity"
                  className="inline-flex rounded-sm border border-border-hairline bg-surface-muted p-0.5"
                >
                  <button
                    type="button"
                    aria-pressed={calendarGranularity === "MONTH"}
                    onClick={() => setCalendarGranularity("MONTH")}
                    className={`inline-flex h-7 items-center rounded-xs px-2.5 text-xs font-medium ${
                      calendarGranularity === "MONTH"
                        ? "bg-surface text-ink-strong shadow-control"
                        : "text-ink-muted hover:text-ink-strong"
                    }`}
                  >
                    Month
                  </button>
                  <button
                    type="button"
                    aria-pressed={calendarGranularity === "WEEK"}
                    onClick={() => setCalendarGranularity("WEEK")}
                    className={`inline-flex h-7 items-center rounded-xs px-2.5 text-xs font-medium ${
                      calendarGranularity === "WEEK"
                        ? "bg-surface text-ink-strong shadow-control"
                        : "text-ink-muted hover:text-ink-strong"
                    }`}
                  >
                    Week
                  </button>
                </fieldset>
              </div>
            </div>

            <div className="grid grid-cols-7 border-b border-border-hairline bg-surface-muted text-center text-xs font-semibold uppercase tracking-wider text-ink-muted">
              {WEEKDAY_LABELS.map((label) => (
                <div key={label} className="py-2">
                  {label}
                </div>
              ))}
            </div>

            <div className="grid grid-cols-7 gap-px bg-border-hairline">
              {calendarWindow.cells.map((cell) => {
                const daySummary = daySummaryByDate.get(cell.date);
                const cellTotal = daySummary?.total_count ?? 0;
                const cellLive = daySummary?.live_count ?? 0;
                const isSelected = selectedCalendarDay === cell.date;
                const isToday = cell.date === todayStr;

                return (
                  <button
                    key={cell.date}
                    type="button"
                    aria-pressed={isSelected}
                    aria-label={`${cell.date} — ${cellTotal === 1 ? "1 session" : `${cellTotal} sessions`}${cellLive > 0 ? `, ${cellLive} live` : ""}`}
                    onClick={() => setSelectedCalendarDay(cell.date)}
                    className={`flex min-h-24 flex-col items-start justify-between p-2.5 text-left transition-colors duration-150 focus-visible:z-10 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${
                      isSelected
                        ? "bg-surface-tint"
                        : cell.inMonth
                          ? "bg-surface hover:bg-canvas"
                          : "bg-canvas-well text-ink-muted hover:bg-surface-muted"
                    }`}
                  >
                    <span
                      className={`inline-flex h-6 min-w-6 items-center justify-center rounded-pill px-1.5 text-xs font-semibold tabular-nums ${
                        isToday
                          ? "bg-primary text-surface"
                          : cell.inMonth
                            ? "text-ink-strong"
                            : "text-ink-muted"
                      }`}
                    >
                      {cell.dayNum}
                    </span>

                    {cellTotal > 0 ? (
                      <div className="flex w-full flex-wrap items-center gap-1 pt-2">
                        <span className="rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 text-xs font-medium text-ink-strong tabular-nums">
                          {cellTotal}
                        </span>
                        {cellLive > 0 ? (
                          <span className="rounded-xs border border-status-green-border bg-status-green-soft px-1.5 py-0.5 text-xs font-semibold text-status-green-text tabular-nums">
                            {cellLive} live
                          </span>
                        ) : null}
                      </div>
                    ) : null}
                  </button>
                );
              })}
            </div>
          </div>

          {selectedCalendarDay && person ? (
            <aside
              aria-label={`Sessions on ${selectedCalendarDay}`}
              className="rounded-md border border-border-hairline bg-surface p-4 space-y-4"
            >
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline pb-3">
                <div>
                  <p className="eyebrow-label">Day sessions</p>
                  <h3 className="text-base font-semibold text-ink-strong tabular-nums">
                    {selectedCalendarDay}
                  </h3>
                </div>
                <button
                  type="button"
                  aria-label="Close day drawer"
                  onClick={() => setSelectedCalendarDay(null)}
                  className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                >
                  <X className="h-4 w-4" aria-hidden="true" />
                </button>
              </div>

              {dayDrawerQuery.error ? (
                <AlertBanner
                  variant="error"
                  message={
                    dayDrawerQuery.error instanceof ApiRequestError
                      ? dayDrawerQuery.error.message
                      : "Unable to load sessions for selected day."
                  }
                />
              ) : dayDrawerQuery.isPending ? (
                <div className="space-y-2" aria-busy="true">
                  <div className="h-12 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                  <div className="h-12 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                </div>
              ) : (
                <>
                  {dayDrawerQuery.data &&
                  dayDrawerQuery.data.totalCount > DAY_DRAWER_LIMIT ? (
                    <div className="flex flex-wrap items-center justify-between gap-3 rounded-sm border border-status-amber-border bg-status-amber-soft px-3.5 py-2.5 text-xs text-status-amber-text">
                      <span className="font-medium tabular-nums">
                        Showing {DAY_DRAWER_LIMIT} of{" "}
                        {dayDrawerQuery.data.totalCount}
                      </span>
                      <button
                        type="button"
                        onClick={() => {
                          setDateFilter({
                            kind: "DAY",
                            date: selectedCalendarDay,
                          });
                          setOffset(0);
                          setSelectedCalendarDay(null);
                          setViewMode("LIST");
                        }}
                        className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-semibold text-ink-strong hover:bg-surface-muted"
                      >
                        View day in List
                      </button>
                    </div>
                  ) : null}

                  <SessionSummaryList
                    sessions={dayDrawerQuery.data?.items ?? []}
                    viewerRole={person.active_role}
                    viewerId={person.id}
                    emptyMessage="No teaching sessions recorded on this day."
                  />
                </>
              )}
            </aside>
          ) : null}
        </section>
      )}

      {canStart && startModalOpen && person ? (
        <StartSessionDialog
          viewerRole={person.active_role}
          initialGroupType={initialGroupType}
          initialGroupId={initialGroupId}
          initialSubjectId={initialSubjectId}
          onClose={closeStartModal}
          onCreated={async (createdSlug) => {
            closeStartModal();
            await queryClient.invalidateQueries({ queryKey: ["sessions"] });
            navigate(`/sessions/${createdSlug}`);
          }}
        />
      ) : null}
    </div>
  );
}
