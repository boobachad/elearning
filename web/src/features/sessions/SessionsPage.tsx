import {
  keepPreviousData,
  useInfiniteQuery,
  useQuery,
} from "@tanstack/react-query";
import {
  Calendar,
  ChevronLeft,
  ChevronRight,
  List,
  Plus,
  Search,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import {
  ApiRequestError,
  apiClient,
  type Role,
  type SessionCalendarDaySummary,
  type SessionGroupType,
  type SessionLifecycleFilter,
  type TeachingSessionSummary,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { canStartSession, type canViewSessionContent } from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import { SessionTimeline } from "@/components/SessionTimeline";
import { useHybridInfiniteScroll } from "@/hooks/useHybridInfiniteScroll";
import {
  addDaysToDateStr,
  formatDateInTz,
  getDayOfWeek,
  getLast30DaysFromIso,
  parseIsoDateParts,
  resolveBrowserTimeZone,
  startOfDayIsoInTz,
} from "@/lib/date";
import { pluralize } from "@/lib/format";
import { SESSIONS_LIST_PAGE_SIZE } from "@/lib/prefetch";
import { queryKeys } from "@/lib/queryKeys";

type GroupTypeFilter = "ALL" | SessionGroupType;

/** Shared session summary list enforcing No Peeping on peer instructor sessions. */
/** Shared session summary list rendering date-badged timeline rows with No Peeping enforcement. */
function SessionSummaryList({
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
  const [y, m] = parseIsoDateParts(dateStr);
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

  const [y, m] = parseIsoDateParts(cursorDate);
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

  const tz = useMemo(() => resolveBrowserTimeZone(), []);
  const todayStr = useMemo(() => formatDateInTz(new Date(), tz), [tz]);

  const activeRole = person?.active_role ?? null;
  const [prevRole, setPrevRole] = useState<Role | null>(activeRole);

  const [searchParams, setSearchParams] = useSearchParams();
  const [calendarGranularity, setCalendarGranularity] =
    useState<CalendarGranularity>("MONTH");
  const [cursorDate, setCursorDate] = useState<string>(() => todayStr);
  const [selectedCalendarDay, setSelectedCalendarDay] = useState<string | null>(
    null,
  );

  const defaultDateKind =
    activeRole && activeRole !== "STUDENT" ? "LAST_30_DAYS" : "ALL";

  const viewMode: SessionViewMode =
    searchParams.get("view") === "calendar" ? "CALENDAR" : "LIST";
  const q = searchParams.get("q") ?? "";
  const includeContent = searchParams.get("content") === "1";
  const rawGroupType = searchParams.get("group_type");
  const groupTypeFilter: GroupTypeFilter =
    rawGroupType === "ACADEMIC" || rawGroupType === "SPECIAL"
      ? rawGroupType
      : "ALL";
  const rawLifecycle = searchParams.get("lifecycle");
  const lifecycleFilter: SessionLifecycleFilter =
    rawLifecycle === "LIVE" ||
    rawLifecycle === "ENDED" ||
    rawLifecycle === "LOCKED"
      ? rawLifecycle
      : "ALL";
  const rawDate = searchParams.get("date");
  const dateFilter: DateFilterState =
    rawDate === "all"
      ? { kind: "ALL" }
      : rawDate === "30d"
        ? { kind: "LAST_30_DAYS" }
        : rawDate && /^\d{4}-\d{2}-\d{2}$/.test(rawDate)
          ? { kind: "DAY", date: rawDate }
          : defaultDateKind === "LAST_30_DAYS"
            ? { kind: "LAST_30_DAYS" }
            : { kind: "ALL" };

  const updateParams = (
    updater: (next: URLSearchParams) => void,
    resetOffset = true,
  ) => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        updater(next);
        if (resetOffset) {
          next.delete("offset");
        }
        return next;
      },
      { replace: true },
    );
  };

  const setViewMode = (mode: SessionViewMode) =>
    updateParams((next) => {
      if (mode === "CALENDAR") next.set("view", "calendar");
      else next.delete("view");
    }, false);
  const setQ = (val: string) =>
    updateParams((next) => {
      if (val) next.set("q", val);
      else next.delete("q");
    });
  const setIncludeContent = (val: boolean) =>
    updateParams((next) => {
      if (val) next.set("content", "1");
      else next.delete("content");
    });
  const setGroupTypeFilter = (val: GroupTypeFilter) =>
    updateParams((next) => {
      if (val !== "ALL") next.set("group_type", val);
      else next.delete("group_type");
    });
  const setLifecycleFilter = (val: SessionLifecycleFilter) =>
    updateParams((next) => {
      if (val !== "ALL") next.set("lifecycle", val);
      else next.delete("lifecycle");
    });
  const setDateFilter = (val: DateFilterState) =>
    updateParams((next) => {
      if (val.kind === "DAY") next.set("date", val.date);
      else if (val.kind === "ALL") next.set("date", "all");
      else next.set("date", "30d");
    });
  useEffect(() => {
    if (activeRole !== prevRole) {
      setPrevRole(activeRole);
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          next.delete("date");
          next.delete("offset");
          return next;
        },
        { replace: true },
      );
    }
  }, [activeRole, prevRole, setSearchParams]);

  const canStart = person ? canStartSession(person.active_role) : false;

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

  const sessionsFilterResetKey = `${q}|${includeContent}|${groupTypeFilter}|${lifecycleFilter}|${fromIso ?? ""}|${toIso ?? ""}`;

  const sessionsQuery = useInfiniteQuery({
    queryKey: queryKeys.sessionsInfinite({
      search: q,
      includeContent,
      lifecycle: lifecycleFilter,
      groupType: groupTypeFilter,
      from: fromIso ?? "",
      to: toIso ?? "",
    }),
    enabled: viewMode === "LIST",
    initialPageParam: 0,
    queryFn: async ({
      pageParam,
      signal,
    }): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
      nextOffset: number | null;
    }> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: {
          query: {
            ...(q.trim() ? { q: q.trim() } : {}),
            ...(includeContent ? { include_content: true } : {}),
            ...(groupTypeFilter !== "ALL"
              ? { group_type: groupTypeFilter }
              : {}),
            ...(lifecycleFilter !== "ALL"
              ? { lifecycle_state: lifecycleFilter }
              : {}),
            ...(fromIso ? { from: fromIso } : {}),
            ...(toIso ? { to: toIso } : {}),
            limit: SESSIONS_LIST_PAGE_SIZE,
            offset: pageParam,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load teaching sessions.",
        );
      }
      const totalCount = res.data.total_count ?? res.data.items.length;
      const loaded = pageParam + res.data.items.length;
      return {
        items: res.data.items,
        totalCount,
        nextOffset:
          loaded < totalCount && res.data.items.length > 0 ? loaded : null,
      };
    },
    getNextPageParam: (lastPage) => lastPage.nextOffset,
  });

  const { sentinelRef, showLoadMoreButton } = useHybridInfiniteScroll({
    hasNextPage: Boolean(sessionsQuery.hasNextPage),
    isFetching: sessionsQuery.isFetchingNextPage,
    fetchNextPage: sessionsQuery.fetchNextPage,
    resetKey: sessionsFilterResetKey,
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
      includeContent,
      groupTypeFilter,
      lifecycleFilter,
    ],
    enabled: viewMode === "CALENDAR",
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }): Promise<SessionCalendarDaySummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions/calendar-summary", {
        params: {
          query: {
            from: calendarFromIso,
            to: calendarToIso,
            tz,
            ...(q.trim() ? { q: q.trim() } : {}),
            ...(includeContent ? { include_content: true } : {}),
            ...(groupTypeFilter !== "ALL"
              ? { group_type: groupTypeFilter }
              : {}),
            ...(lifecycleFilter !== "ALL"
              ? { lifecycle_state: lifecycleFilter }
              : {}),
          },
        },
        signal,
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
  });

  const dayDrawerQuery = useQuery({
    queryKey: [
      "sessions",
      "calendar-day",
      selectedCalendarDay,
      tz,
      q,
      includeContent,
      groupTypeFilter,
      lifecycleFilter,
    ],
    enabled: viewMode === "CALENDAR" && Boolean(selectedCalendarDay),
    queryFn: async ({
      signal,
    }): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
    }> => {
      if (!selectedCalendarDay) {
        return { items: [], totalCount: 0 };
      }
      const day = selectedCalendarDay;
      const res = await apiClient.GET("/api/v1/sessions", {
        params: {
          query: {
            from: startOfDayIsoInTz(day, tz),
            to: startOfDayIsoInTz(addDaysToDateStr(day, 1), tz),
            limit: DAY_DRAWER_LIMIT,
            offset: 0,
            ...(q.trim() ? { q: q.trim() } : {}),
            ...(includeContent ? { include_content: true } : {}),
            ...(groupTypeFilter !== "ALL"
              ? { group_type: groupTypeFilter }
              : {}),
            ...(lifecycleFilter !== "ALL"
              ? { lifecycle_state: lifecycleFilter }
              : {}),
          },
        },
        signal,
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
  });

  const daySummaryByDate = useMemo(() => {
    const map = new Map<string, SessionCalendarDaySummary>();
    for (const day of calendarSummaryQuery.data ?? []) {
      map.set(day.date, day);
    }
    return map;
  }, [calendarSummaryQuery.data]);

  const sessions = useMemo(
    () => sessionsQuery.data?.pages.flatMap((page) => page.items) ?? [],
    [sessionsQuery.data],
  );
  const totalCount = sessionsQuery.data?.pages[0]?.totalCount ?? 0;
  const remainingCount = Math.max(0, totalCount - sessions.length);

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <div>
          <h1 className="page-title text-2xl sm:text-3xl">Teaching sessions</h1>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <fieldset
            aria-label="Session view mode"
            className="inline-flex h-9 items-center gap-0.5 rounded-sm border border-border-hairline bg-surface-muted p-0.5"
          >
            <button
              type="button"
              aria-pressed={viewMode === "LIST"}
              onClick={() => {
                setViewMode("LIST");
                setSelectedCalendarDay(null);
              }}
              className={`inline-flex h-full items-center gap-1.5 rounded-xs px-3 text-xs font-medium transition-colors duration-150 ${
                viewMode === "LIST"
                  ? "border border-border-hairline bg-surface text-ink-strong shadow-control"
                  : "border border-transparent text-ink-muted hover:text-ink-strong"
              }`}
            >
              <List className="h-3.5 w-3.5" aria-hidden="true" />
              <span>List</span>
            </button>
            <button
              type="button"
              aria-pressed={viewMode === "CALENDAR"}
              onClick={() => setViewMode("CALENDAR")}
              className={`inline-flex h-full items-center gap-1.5 rounded-xs px-3 text-xs font-medium transition-colors duration-150 ${
                viewMode === "CALENDAR"
                  ? "border border-border-hairline bg-surface text-ink-strong shadow-control"
                  : "border border-transparent text-ink-muted hover:text-ink-strong"
              }`}
            >
              <Calendar className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Calendar</span>
            </button>
          </fieldset>

          {canStart ? (
            <Link
              to="/sessions/new"
              className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover"
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Start session</span>
            </Link>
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
                }}
                placeholder="Search title, subject, or group..."
                className="h-9 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted"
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
                const value = event.target.value;
                if (
                  value === "ALL" ||
                  value === "ACADEMIC" ||
                  value === "SPECIAL"
                ) {
                  setGroupTypeFilter(value);
                }
              }}
              className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ALL">All groups</option>
              <option value="ACADEMIC">Academic</option>
              <option value="SPECIAL">Special</option>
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
                const value = event.target.value;
                if (
                  value === "ALL" ||
                  value === "LIVE" ||
                  value === "ENDED" ||
                  value === "LOCKED"
                ) {
                  setLifecycleFilter(value);
                }
              }}
              className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ALL">All statuses</option>
              <option value="LIVE">Live</option>
              <option value="ENDED">Ended</option>
              <option value="LOCKED">Locked</option>
            </select>
          </div>
        </div>

        <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-3">
            <label className="inline-flex h-8 cursor-pointer select-none items-center gap-2 text-xs font-medium text-ink-strong">
              <input
                id="sessions-include-content"
                type="checkbox"
                checked={includeContent}
                onChange={(event) => {
                  setIncludeContent(event.target.checked);
                }}
                className="h-4 w-4 rounded-xs border-border-control text-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
              <span>Search notes &amp; files</span>
            </label>
            {viewMode === "LIST" && dateFilter.kind !== "ALL" ? (
              <span className="inline-flex h-8 items-center gap-2 rounded-sm border border-border-hairline bg-surface-muted px-2.5 text-xs font-medium text-ink-strong">
                <span>
                  {dateFilter.kind === "LAST_30_DAYS"
                    ? "Last 30 days"
                    : `Date: ${dateFilter.date}`}
                </span>
                <button
                  type="button"
                  onClick={() => {
                    setDateFilter({ kind: "ALL" });
                  }}
                  className="inline-flex items-center gap-1 border-l border-border-hairline pl-2 text-xs font-medium text-ink-muted hover:text-ink-strong"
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
              updateParams((next) => {
                next.delete("q");
                next.delete("content");
                next.delete("group_type");
                next.delete("lifecycle");
                next.set("date", "all");
                next.delete("offset");
              }, false);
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
                <SessionSummaryList
                  sessions={sessions}
                  viewerRole={person.active_role}
                  viewerId={person.id}
                  emptyMessage="No teaching sessions match your current filters."
                />

                {totalCount > 0 ? (
                  <div
                    role="status"
                    aria-live="polite"
                    className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border-hairline bg-surface px-4 py-3 text-sm"
                  >
                    <span className="text-ink-muted tabular-nums">
                      Showing{" "}
                      <span className="tabular-nums">{sessions.length}</span> of{" "}
                      <span className="tabular-nums">{totalCount}</span>{" "}
                      {pluralize(totalCount, "session")}
                    </span>
                    {sessionsQuery.isFetchingNextPage ? (
                      <span className="text-xs text-ink-muted">
                        Loading more…
                      </span>
                    ) : showLoadMoreButton && remainingCount > 0 ? (
                      <button
                        type="button"
                        onClick={() => void sessionsQuery.fetchNextPage()}
                        className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                      >
                        Load more ({remainingCount} remaining)
                      </button>
                    ) : null}
                  </div>
                ) : null}
                <div
                  ref={sentinelRef}
                  className="h-px w-full"
                  aria-hidden="true"
                />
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

            <section
              className="divide-y divide-border-hairline sm:hidden"
              aria-label="Calendar agenda"
            >
              {(() => {
                const activeDays = calendarWindow.cells.filter(
                  (c) => (daySummaryByDate.get(c.date)?.total_count ?? 0) > 0,
                );
                if (activeDays.length === 0) {
                  return (
                    <p className="p-4 text-sm text-ink-muted">
                      No teaching sessions recorded in this period.
                    </p>
                  );
                }
                return activeDays.map((cell) => {
                  const summary = daySummaryByDate.get(cell.date);
                  const cellTotal = summary?.total_count ?? 0;
                  const cellLive = summary?.live_count ?? 0;
                  const isSelected = selectedCalendarDay === cell.date;
                  const isToday = cell.date === todayStr;
                  return (
                    <button
                      key={cell.date}
                      type="button"
                      aria-pressed={isSelected}
                      onClick={() => setSelectedCalendarDay(cell.date)}
                      className={`flex w-full items-center justify-between gap-3 px-4 py-3 text-left transition-colors ${
                        isSelected
                          ? "bg-surface-tint"
                          : "bg-surface hover:bg-canvas"
                      }`}
                    >
                      <span className="flex items-center gap-2 text-sm font-medium tabular-nums text-ink-strong">
                        <span>{cell.date}</span>
                        {isToday ? (
                          <span className="rounded-pill bg-primary px-2 py-0.5 text-xs font-semibold text-surface">
                            Today
                          </span>
                        ) : null}
                      </span>
                      <span className="flex items-center gap-1.5">
                        <span className="rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium tabular-nums text-ink-strong">
                          {cellTotal} {pluralize(cellTotal, "session")}
                        </span>
                        {cellLive > 0 ? (
                          <span className="rounded-xs border border-status-green-border bg-status-green-soft px-2 py-0.5 text-xs font-semibold tabular-nums text-status-green-text">
                            {cellLive} live
                          </span>
                        ) : null}
                      </span>
                    </button>
                  );
                });
              })()}
            </section>

            <div className="hidden sm:grid sm:grid-cols-7 border-b border-border-hairline bg-surface-muted text-center text-xs font-semibold uppercase tracking-wider text-ink-muted">
              {WEEKDAY_LABELS.map((label) => (
                <div key={label} className="py-2">
                  {label}
                </div>
              ))}
            </div>

            <div className="hidden sm:grid sm:grid-cols-7 gap-px bg-border-hairline">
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
                          updateParams((next) => {
                            next.set("date", selectedCalendarDay);
                            next.delete("offset");
                            next.delete("view");
                          }, false);
                          setSelectedCalendarDay(null);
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
    </div>
  );
}
