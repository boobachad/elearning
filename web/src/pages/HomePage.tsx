import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowRight,
  ArrowUpRight,
  BookOpen,
  CalendarClock,
  CheckCircle2,
  Clock,
  FolderKanban,
  GraduationCap,
  Plus,
  Radio,
  Users,
} from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { CountdownClock } from "@/components/CountdownClock";
import { formatRoleLabel } from "@/lib/nav";
import {
  apiClient,
  type CurrentPersonResponse,
  type TeachingSessionSummary,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import {
  canManageAcademic,
  canManagePeople,
  canMutateSessionContent,
  canViewSessionContent,
  canViewSubjects,
} from "../auth/roles";
import { ParticipatingGroups } from "../components/ParticipatingGroups";
import {
  formatStartedAt,
  prefetchSessionDetail,
  SessionTimeline,
} from "../components/SessionTimeline";
import { prefetchRouteIntent } from "../lib/prefetch";

const TWENTY_FOUR_HOURS_MS = 24 * 60 * 60 * 1000;

function isEditableEndedSession(
  session: TeachingSessionSummary,
  person: CurrentPersonResponse,
  nowMs: number,
): boolean {
  if (session.lifecycle_state !== "ENDED") {
    return false;
  }
  if (
    !canMutateSessionContent(
      person.active_role,
      session.instructor_id,
      person.id,
      session.lifecycle_state,
    )
  ) {
    return false;
  }
  if (session.editable_until) {
    const deadlineMs = new Date(session.editable_until).getTime();
    return !Number.isNaN(deadlineMs) && deadlineMs > nowMs;
  }
  if (session.ended_at) {
    const endedMs = new Date(session.ended_at).getTime();
    return (
      !Number.isNaN(endedMs) &&
      nowMs >= endedMs &&
      nowMs - endedMs < TWENTY_FOUR_HOURS_MS
    );
  }
  return false;
}

/** Action-oriented editorial LMS workspace home with role-aware metrics, live spotlight, editable window, and guided onboarding. */
export function HomePage() {
  const { person } = useAuth();
  const queryClient = useQueryClient();
  const [nowMs, setNowMs] = useState(() => Date.now());

  useEffect(() => {
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 60_000);
    return () => window.clearInterval(timer);
  }, []);

  const isStudent = person?.active_role === "STUDENT";

  const liveSessionsQuery = useQuery({
    queryKey: ["home", "sessions", "live", person?.id, person?.active_role],
    enabled: person !== null,
    queryFn: async (): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { lifecycle_state: "LIVE", limit: 50 } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load live sessions.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const endedSessionsQuery = useQuery({
    queryKey: ["home", "sessions", "ended", person?.id, person?.active_role],
    enabled: person !== null && !isStudent,
    queryFn: async (): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { lifecycle_state: "ENDED", limit: 50 } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load editable sessions.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const sessionsQuery = useQuery({
    queryKey: ["home", "sessions", "recent", person?.id, person?.active_role],
    enabled: person !== null,
    queryFn: async (): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { limit: 20 } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load sessions.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const workspaceSummaryQuery = useQuery({
    queryKey: ["workspace-summary", person?.id, person?.active_role],
    enabled: person !== null,
    staleTime: 30_000,
    queryFn: async () => {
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

  if (!person) {
    return null;
  }

  const allSessions = sessionsQuery.data ?? [];
  const liveSessions = liveSessionsQuery.data ?? [];
  const editableEndedSessions = isStudent
    ? []
    : (endedSessionsQuery.data ?? []).filter((session) =>
        isEditableEndedSession(session, person, nowMs),
      );
  const spotlightIds = new Set([
    ...liveSessions.map((item) => item.id),
    ...editableEndedSessions.map((item) => item.id),
  ]);
  const recentSessions = allSessions
    .filter((item) => !spotlightIds.has(item.id))
    .slice(0, 5);
  const sessionsPending =
    sessionsQuery.isPending ||
    liveSessionsQuery.isPending ||
    (!isStudent && endedSessionsQuery.isPending);
  const sessionsErrored =
    sessionsQuery.isError ||
    liveSessionsQuery.isError ||
    (!isStudent && endedSessionsQuery.isError);
  const showDayZeroLaunchpad =
    !sessionsPending &&
    !sessionsErrored &&
    liveSessions.length === 0 &&
    editableEndedSessions.length === 0 &&
    recentSessions.length === 0;
  const feedPending =
    sessionsPending ||
    (showDayZeroLaunchpad && workspaceSummaryQuery.isPending);
  const workspaceSummary = workspaceSummaryQuery.data;

  const isAcademicManager = canManageAcademic(person.active_role);
  const isInstructor =
    person.active_role === "FACULTY" ||
    person.active_role === "GUEST_INSTRUCTOR";

  const summaryMetrics = [
    {
      label: isStudent ? "Academic cohort" : "Academic groups",
      value: workspaceSummary ? workspaceSummary.academic_group_count : "—",
      to: "/groups",
      Icon: GraduationCap,
    },
    {
      label: "Special groups",
      value: workspaceSummary ? workspaceSummary.special_group_count : "—",
      to: "/special-groups",
      Icon: FolderKanban,
    },
    {
      label: "Sessions",
      value: workspaceSummary ? workspaceSummary.session_count : "—",
      to: "/sessions",
      Icon: CalendarClock,
    },
    ...(canViewSubjects(person.active_role)
      ? [
          {
            label: "Subjects",
            value:
              workspaceSummary && workspaceSummary.subject_count !== null
                ? workspaceSummary.subject_count
                : "—",
            to: "/subjects",
            Icon: BookOpen,
          },
        ]
      : []),
    ...(canManagePeople(person.active_role)
      ? [
          {
            label: "People",
            value:
              workspaceSummary && workspaceSummary.person_count !== null
                ? workspaceSummary.person_count
                : "—",
            to: "/people",
            Icon: Users,
          },
        ]
      : []),
  ];

  const readinessSteps = isAcademicManager
    ? [
        {
          step: "01",
          title: "Configure academic hierarchy",
          description:
            "Define institutional tiers such as Program, Branch, and Semester.",
          to: "/groups/hierarchy",
          cta: "Hierarchy",
          done: Boolean(workspaceSummary?.hierarchy_configured),
        },
        {
          step: "02",
          title: "Create cohorts or import rosters",
          description: "Generate academic groups or upload CSV/XLSX rosters.",
          to:
            (workspaceSummary?.academic_group_count ?? 0) > 0
              ? "/imports"
              : "/groups",
          cta:
            (workspaceSummary?.academic_group_count ?? 0) > 0
              ? "Imports"
              : "Groups",
          done:
            (workspaceSummary?.academic_group_count ?? 0) > 0 &&
            (workspaceSummary?.person_count ?? 0) > 1,
        },
        {
          step: "03",
          title: "Add subjects & allocate instructors",
          description:
            "Map subjects to cohorts so instructors can start live sessions.",
          to: "/subjects",
          cta: "Subjects",
          done: (workspaceSummary?.subject_count ?? 0) > 0,
        },
      ]
    : isStudent
      ? [
          {
            step: "01",
            title: "Check your academic cohort",
            description:
              "Confirm your active group memberships and mapped subjects.",
            to: "/groups",
            cta: "Groups",
            done: person.academic_group_count > 0,
          },
          {
            step: "02",
            title: "Review special groups",
            description: "Cross-cohort workshops, labs, and elective rosters.",
            to: "/special-groups",
            cta: "Special groups",
            done: person.special_group_count > 0,
          },
          {
            step: "03",
            title: "Browse teaching sessions",
            description:
              "Live streams, notes, and course files appear here once published.",
            to: "/sessions",
            cta: "Sessions",
            done: (workspaceSummary?.session_count ?? 0) > 0,
          },
        ]
      : [
          {
            step: "01",
            title: "Review allocated cohorts",
            description:
              "Verify the academic and special groups assigned to you.",
            to: "/groups",
            cta: "Groups",
            done:
              person.academic_group_count > 0 || person.special_group_count > 0,
          },
          {
            step: "02",
            title: "Start a live teaching session",
            description:
              "Open a session to publish notes and upload course materials.",
            to: "/sessions/new",
            cta: "Start session",
            done: (workspaceSummary?.session_count ?? 0) > 0,
          },
          {
            step: "03",
            title: "Finalize within 24 hours",
            description:
              "Ended sessions remain editable for 24 hours before locking.",
            to: "/sessions",
            cta: "Sessions",
            done:
              allSessions.some((item) => item.lifecycle_state === "LOCKED") ||
              (workspaceSummary?.session_count ?? 0) >
                liveSessions.length + editableEndedSessions.length,
          },
        ];

  const completedSteps = readinessSteps.filter((step) => step.done).length;
  const progressPercent = Math.round(
    (completedSteps / readinessSteps.length) * 100,
  );

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4 border-b border-border-hairline pb-5">
        <div className="min-w-0 space-y-1.5">
          <p className="eyebrow-label">
            {formatRoleLabel(person.active_role)} workspace
          </p>
          <h1 className="page-title text-2xl sm:text-3xl">
            Welcome, {person.name}
          </h1>
          <p className="inline-flex items-center gap-2 text-xs text-ink-muted tabular-nums">
            <span>Workspace date</span>
            <span className="mono-id rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 font-medium text-ink-body">
              {workspaceSummary?.business_today ?? "—"}
            </span>
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {isInstructor ? (
            <Link
              to="/sessions/new"
              onPointerEnter={() =>
                prefetchRouteIntent(queryClient, "/sessions/new", person)
              }
              onFocus={() =>
                prefetchRouteIntent(queryClient, "/sessions/new", person)
              }
              className="btn-tactile inline-flex h-9 shrink-0 items-center gap-1.5 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <Plus className="h-4 w-4 shrink-0" aria-hidden="true" />
              <span>Start session</span>
            </Link>
          ) : null}

          <Link
            to={`/persons/${person.id}`}
            onPointerEnter={() =>
              prefetchRouteIntent(queryClient, `/persons/${person.id}`, person)
            }
            onFocus={() =>
              prefetchRouteIntent(queryClient, `/persons/${person.id}`, person)
            }
            className="btn-tactile group inline-flex h-9 shrink-0 items-center gap-1.5 rounded-sm border border-border-hairline bg-surface px-3.5 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            <span>View profile</span>
            <ArrowRight
              className="h-3.5 w-3.5 shrink-0 text-ink-muted transition-transform duration-150 ease-[var(--ease-out)] group-hover:translate-x-0.5"
              aria-hidden="true"
            />
          </Link>
        </div>
      </header>

      <section
        aria-label="Workspace metrics"
        className={`grid grid-cols-2 gap-3 sm:grid-cols-3 ${
          summaryMetrics.length >= 5
            ? "lg:grid-cols-5"
            : summaryMetrics.length === 4
              ? "lg:grid-cols-4"
              : "lg:grid-cols-3"
        }`}
      >
        {summaryMetrics.map(({ label, value, to, Icon }) => (
          <Link
            key={label}
            to={to}
            onPointerEnter={() => prefetchRouteIntent(queryClient, to, person)}
            onFocus={() => prefetchRouteIntent(queryClient, to, person)}
            className="card-surface card-interactive group flex flex-col justify-between p-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="inline-flex h-7 w-7 items-center justify-center rounded-sm bg-canvas-well text-ink-muted transition-colors duration-150 group-hover:bg-surface-tint group-hover:text-primary">
                <Icon className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
              </span>
              <ArrowUpRight
                className="h-3.5 w-3.5 shrink-0 text-ink-muted/60 transition-transform duration-150 ease-[var(--ease-out)] group-hover:translate-x-0.5 group-hover:-translate-y-0.5 group-hover:text-ink-strong"
                aria-hidden="true"
              />
            </div>
            <div className="mt-3">
              <p className="text-2xl font-semibold tracking-tight text-ink-strong tabular-nums">
                {value}
              </p>
              <p className="mt-0.5 truncate text-xs font-medium text-ink-muted">
                {label}
              </p>
            </div>
          </Link>
        ))}
      </section>

      {feedPending ? (
        <section
          key="home-feed-loading"
          aria-busy="true"
          aria-label="Loading sessions"
          className="card-surface space-y-3 p-6"
        >
          <div className="h-5 w-40 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          <div className="h-4 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          <div className="h-4 w-3/4 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
        </section>
      ) : (
        <div key="home-feed-ready" className="space-y-6">
          {liveSessions.length > 0 ? (
            <section
              aria-labelledby="live-now-heading"
              className="overflow-hidden rounded-md border border-status-green-border bg-surface shadow-card"
            >
              <div className="flex items-center justify-between gap-2 border-b border-status-green-border/40 bg-status-green-soft px-4 py-2.5">
                <div className="flex items-center gap-2">
                  <Radio
                    className="h-3.5 w-3.5 shrink-0 text-status-green-text"
                    aria-hidden="true"
                  />
                  <h2
                    id="live-now-heading"
                    className="text-sm font-semibold text-status-green-text"
                  >
                    Live now
                  </h2>
                </div>
                <span className="mono-id text-xs font-medium text-status-green-text tabular-nums">
                  {liveSessions.length} active
                </span>
              </div>

              <ul className="divide-y divide-border-hairline">
                {liveSessions.map((session) => {
                  const canOpen = canViewSessionContent(
                    person.active_role,
                    session.instructor_id,
                    person.id,
                  );
                  const visibleGroups =
                    session.groups.length > 3
                      ? session.groups.slice(0, 3)
                      : session.groups;
                  const hiddenCount =
                    session.groups.length - visibleGroups.length;
                  const handlePrefetch = () => {
                    if (canOpen) {
                      prefetchSessionDetail(queryClient, session.slug);
                    }
                  };

                  return (
                    <li
                      key={session.id}
                      className="flex flex-wrap items-center justify-between gap-4 px-5 py-4"
                    >
                      <div className="min-w-0 flex-1 space-y-1.5">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-base font-semibold text-ink-strong">
                            {session.title}
                          </span>
                          {session.subject_code ? (
                            <span className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs text-ink-strong">
                              <span className="mono-id font-semibold">
                                {session.subject_code}
                              </span>
                              {session.subject_name ? (
                                <span className="text-ink-muted">
                                  {session.subject_name}
                                </span>
                              ) : null}
                            </span>
                          ) : null}
                          <CountdownClock
                            mode="elapsed"
                            startedAt={session.started_at}
                          />
                        </div>

                        <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
                          <span>Instructor: {session.instructor_name}</span>
                        </div>

                        {visibleGroups.length > 0 ? (
                          <div className="flex flex-wrap items-center gap-2 pt-0.5">
                            <ParticipatingGroups groups={visibleGroups} />
                            {hiddenCount > 0 ? (
                              <span className="text-xs font-medium text-ink-muted tabular-nums">
                                +{hiddenCount} more
                              </span>
                            ) : null}
                          </div>
                        ) : null}
                      </div>

                      {canOpen ? (
                        <Link
                          to={`/sessions/${session.slug}`}
                          onPointerEnter={handlePrefetch}
                          onFocus={handlePrefetch}
                          className="btn-tactile group inline-flex h-9 shrink-0 items-center gap-1.5 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                        >
                          <span>Open session</span>
                          <ArrowRight
                            className="h-3.5 w-3.5 shrink-0 transition-transform duration-150 ease-[var(--ease-out)] group-hover:translate-x-0.5"
                            aria-hidden="true"
                          />
                        </Link>
                      ) : (
                        <span className="text-xs font-medium text-ink-muted">
                          Metadata only
                        </span>
                      )}
                    </li>
                  );
                })}
              </ul>
            </section>
          ) : null}

          {editableEndedSessions.length > 0 ? (
            <section
              aria-labelledby="editable-window-heading"
              className="overflow-hidden rounded-md border border-status-amber-border bg-surface shadow-card"
            >
              <div className="flex items-center justify-between gap-2 border-b border-status-amber-border/40 bg-status-amber-soft px-4 py-2.5">
                <div className="flex items-center gap-2">
                  <Clock
                    className="h-3.5 w-3.5 shrink-0 text-status-amber-text"
                    aria-hidden="true"
                  />
                  <h2
                    id="editable-window-heading"
                    className="text-sm font-semibold text-status-amber-text"
                  >
                    Editable window
                  </h2>
                </div>
                <span className="text-xs font-medium text-status-amber-text tabular-nums">
                  &lt; 24h edit window
                </span>
              </div>

              <ul className="divide-y divide-border-hairline">
                {editableEndedSessions.map((session) => {
                  const handlePrefetch = () => {
                    prefetchSessionDetail(queryClient, session.slug);
                  };
                  return (
                    <li
                      key={session.id}
                      className="flex flex-wrap items-center justify-between gap-4 px-5 py-3.5"
                    >
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <Link
                            to={`/sessions/${session.slug}`}
                            onPointerEnter={handlePrefetch}
                            onFocus={handlePrefetch}
                            className="text-sm font-semibold text-primary hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                          >
                            {session.title}
                          </Link>
                          {session.subject_code ? (
                            <span className="mono-id rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-semibold text-ink-strong">
                              {session.subject_code}
                            </span>
                          ) : null}
                        </div>
                        <p className="text-xs text-ink-muted tabular-nums">
                          {session.editable_until
                            ? `Editable until ${formatStartedAt(session.editable_until)}`
                            : `Ended ${formatStartedAt(session.ended_at ?? "")}`}
                        </p>
                      </div>

                      <Link
                        to={`/sessions/${session.slug}`}
                        onPointerEnter={handlePrefetch}
                        onFocus={handlePrefetch}
                        className="btn-tactile group inline-flex h-8 shrink-0 items-center gap-1.5 rounded-sm border border-border-hairline bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      >
                        <span>Continue editing</span>
                        <ArrowRight
                          className="h-3.5 w-3.5 shrink-0 text-ink-muted transition-transform duration-150 ease-[var(--ease-out)] group-hover:translate-x-0.5"
                          aria-hidden="true"
                        />
                      </Link>
                    </li>
                  );
                })}
              </ul>
            </section>
          ) : null}

          {recentSessions.length > 0 ? (
            <section
              aria-labelledby="recent-sessions-heading"
              className="space-y-3"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2
                  id="recent-sessions-heading"
                  className="text-base font-semibold tracking-tight text-ink-strong"
                >
                  Recent sessions
                </h2>
                <Link
                  to="/sessions"
                  onPointerEnter={() =>
                    prefetchRouteIntent(queryClient, "/sessions", person)
                  }
                  onFocus={() =>
                    prefetchRouteIntent(queryClient, "/sessions", person)
                  }
                  className="group inline-flex items-center gap-1 text-xs font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                >
                  <span>View all sessions</span>
                  <ArrowRight
                    className="h-3.5 w-3.5 shrink-0 transition-transform duration-150 ease-[var(--ease-out)] group-hover:translate-x-0.5"
                    aria-hidden="true"
                  />
                </Link>
              </div>

              <SessionTimeline
                sessions={recentSessions}
                viewerRole={person.active_role}
                viewerId={person.id}
                emptyMessage=""
              />
            </section>
          ) : showDayZeroLaunchpad ? (
            <section
              aria-labelledby="day-zero-heading"
              className="card-surface overflow-hidden"
            >
              <div className="border-b border-border-hairline px-5 py-4">
                <div className="flex flex-wrap items-start justify-between gap-4">
                  <div className="space-y-1">
                    <h2
                      id="day-zero-heading"
                      className="text-base font-semibold tracking-tight text-ink-strong"
                    >
                      {isAcademicManager &&
                      workspaceSummary &&
                      !workspaceSummary.hierarchy_configured
                        ? "Getting started"
                        : "No teaching sessions yet"}
                    </h2>
                    <p className="text-sm text-ink-muted">
                      {isAcademicManager
                        ? workspaceSummary &&
                          !workspaceSummary.hierarchy_configured
                          ? "Complete the initial workspace setup so instructors can start sessions."
                          : "Sessions will appear here once instructors go live."
                        : isStudent
                          ? "Live streams, notes, and course files will appear here once an instructor starts a session."
                          : "Start a session from any open academic or special group to publish notes and files."}
                    </p>
                  </div>
                  <span className="mono-id shrink-0 rounded-xs border border-border-hairline bg-canvas-well px-2 py-1 text-xs font-medium text-ink-body tabular-nums">
                    {completedSteps} of {readinessSteps.length} ready
                  </span>
                </div>
                <div
                  aria-hidden="true"
                  className="mt-3.5 h-1.5 w-full overflow-hidden rounded-pill bg-surface-muted"
                >
                  <div
                    style={{ width: `${progressPercent}%` }}
                    className="h-full rounded-pill bg-primary transition-[width] duration-300 ease-[var(--ease-out)]"
                  />
                </div>
              </div>

              <ol className="divide-y divide-border-hairline">
                {readinessSteps.map(
                  ({ step, title, description, to, cta, done }) => (
                    <li
                      key={step}
                      className="flex flex-wrap items-center justify-between gap-3 px-5 py-4 transition-colors duration-150 hover:bg-canvas/50"
                    >
                      <div className="flex min-w-0 flex-1 items-start gap-3.5">
                        {done ? (
                          <span className="mt-0.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-pill bg-status-green-soft text-status-green-text">
                            <CheckCircle2
                              className="h-4 w-4 shrink-0"
                              aria-hidden="true"
                            />
                          </span>
                        ) : (
                          <span className="mono-id mt-0.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-pill border border-border-hairline bg-canvas-well text-xs font-semibold text-ink-muted tabular-nums">
                            {step}
                          </span>
                        )}
                        <div className="min-w-0 space-y-0.5">
                          <p className="text-sm font-medium text-ink-strong">
                            {title}
                          </p>
                          <p className="text-xs text-ink-muted">
                            {description}
                          </p>
                        </div>
                      </div>
                      <Link
                        to={to}
                        onPointerEnter={() =>
                          prefetchRouteIntent(queryClient, to, person)
                        }
                        onFocus={() =>
                          prefetchRouteIntent(queryClient, to, person)
                        }
                        className={`btn-tactile group inline-flex h-8 min-w-28 shrink-0 items-center justify-between gap-2 rounded-sm px-3 text-xs font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${
                          done
                            ? "border border-border-hairline bg-surface text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                            : "border border-border-hairline bg-surface text-ink-strong shadow-control hover:bg-surface-muted"
                        }`}
                      >
                        <span>{done ? "Review" : cta}</span>
                        <ArrowRight
                          className="h-3 w-3 shrink-0 transition-transform duration-150 ease-[var(--ease-out)] group-hover:translate-x-0.5"
                          aria-hidden="true"
                        />
                      </Link>
                    </li>
                  ),
                )}
              </ol>
            </section>
          ) : null}
        </div>
      )}
    </div>
  );
}
