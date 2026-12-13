import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, Clock } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import {
  apiClient,
  type CurrentPersonResponse,
  type TeachingSessionSummary,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import {
  canInspectAllSessions,
  canManageAcademic,
  canManagePeople,
  canMutateSessionContent,
  canReadAuditLogs,
  canViewSessionContent,
  canViewSubjects,
} from "../auth/roles";
import { DelayedSkeleton } from "../components/DelayedSkeleton";
import { ParticipatingGroups } from "../components/ParticipatingGroups";
import {
  formatStartedAt,
  prefetchSessionDetail,
  SessionTimeline,
} from "../components/SessionTimeline";
import { prefetchRouteIntent } from "../lib/prefetch";

const TWENTY_FOUR_HOURS_MS = 24 * 60 * 60 * 1000;

interface QuickLink {
  to: string;
  label: string;
  description: string;
}

function formatElapsedDuration(startedAt: string, nowMs: number): string {
  const startMs = new Date(startedAt).getTime();
  if (Number.isNaN(startMs)) {
    return "—";
  }
  const totalSeconds = Math.max(0, Math.floor((nowMs - startMs) / 1000));
  const hours = String(Math.floor(totalSeconds / 3600)).padStart(2, "0");
  const minutes = String(Math.floor((totalSeconds % 3600) / 60)).padStart(
    2,
    "0",
  );
  const seconds = String(totalSeconds % 60).padStart(2, "0");
  return `${hours}:${minutes}:${seconds}`;
}

/** Isolated 1-second timer leaf so LIVE duration ticks never re-render HomePage. */
function LiveElapsedTimer({ startedAt }: { startedAt: string }) {
  const [nowMs, setNowMs] = useState(() => Date.now());

  useEffect(() => {
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, []);

  return (
    <span className="mono-id inline-flex items-center gap-1 rounded-xs border border-status-green-border/40 bg-status-green-soft px-2 py-0.5 text-xs font-medium text-status-green-text tabular-nums">
      <Clock className="h-3 w-3" aria-hidden="true" />
      <span>{formatElapsedDuration(startedAt, nowMs)}</span>
    </span>
  );
}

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

function buildWorkspaceLinks(person: CurrentPersonResponse): QuickLink[] {
  const role = person.active_role;
  const links: QuickLink[] = [
    {
      to: `/persons/${person.id}`,
      label: "My Profile",
      description:
        "View your identity record, group memberships, and session activity.",
    },
  ];

  if (role === "STUDENT") {
    links.push({
      to: "/sessions",
      label: "Sessions",
      description:
        "Browse live and past teaching sessions, notes, and materials.",
    });
  } else if (role === "FACULTY" || role === "GUEST_INSTRUCTOR") {
    links.push({
      to: "/sessions",
      label: "My Sessions",
      description:
        "Start teaching sessions, add text blocks, and upload materials.",
    });
  }

  links.push({
    to: "/groups",
    label: role === "STUDENT" ? "Academic Cohort" : "Academic Groups",
    description:
      role === "STUDENT"
        ? "Browse your academic cohort, subjects, and teaching sessions."
        : "Browse academic groups, hierarchies, and student rosters.",
  });

  if (role === "STUDENT") {
    links.push({
      to: "/subjects",
      label: "Subjects",
      description: "Browse subjects mapped to your academic cohort.",
    });
  }

  links.push({
    to: "/special-groups",
    label: "Special Groups",
    description: "View workshops, electives, and cross-cohort special groups.",
  });

  if (role !== "STUDENT" && canViewSubjects(role)) {
    links.push({
      to: "/subjects",
      label: "Subjects",
      description: canManageAcademic(role)
        ? "Browse and manage academic subjects and group mappings."
        : "Browse academic subjects and group mappings.",
    });
  }

  if (canInspectAllSessions(role)) {
    links.push({
      to: "/sessions",
      label: "Sessions",
      description: "Inspect teaching sessions across groups and instructors.",
    });
  }

  links.push({
    to: "/people",
    label: "People",
    description:
      "Search the institutional directory and open person dashboards.",
  });

  if (canManagePeople(role)) {
    links.push(
      {
        to: "/manage/people",
        label: "Manage People",
        description:
          "Create accounts, grant or revoke roles, and manage access.",
      },
      {
        to: "/imports",
        label: "Bulk Imports",
        description:
          "Bulk import cohorts, students, placements, subjects, and staff via CSV or Excel (.xlsx).",
      },
    );
  }

  if (canReadAuditLogs(role)) {
    links.push({
      to: "/audit-logs",
      label: "Audit Logs",
      description:
        "Inspect append-only mutation and sign-in records across the workspace.",
    });
  }

  links.push({
    to: "/settings",
    label: "Settings",
    description: person.has_password
      ? "Change your account password."
      : "Set an optional password for your account.",
  });

  return links;
}

/** Asymmetric 8/4 institutional launchpad with live/editable session insets, shared date-badged timeline, and workspace directory. */
export function HomePage() {
  const { person } = useAuth();
  const queryClient = useQueryClient();

  const isStudent = person?.active_role === "STUDENT";

  const liveSessionsQuery = useQuery({
    queryKey: ["home", "live-sessions", person?.id, person?.active_role],
    enabled: person !== null,
    queryFn: async (): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { lifecycle_state: "LIVE" } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load live sessions.",
        );
      }
      return res.data.items.filter((item) => item.lifecycle_state === "LIVE");
    },
    retry: false,
  });

  const editableEndedQuery = useQuery({
    queryKey: [
      "home",
      "editable-ended-sessions",
      person?.id,
      person?.active_role,
    ],
    enabled: person !== null && !isStudent,
    queryFn: async (): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { lifecycle_state: "ENDED", limit: 100 } },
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

  const recentSessionsQuery = useQuery({
    queryKey: ["home", "recent-sessions", person?.id, person?.active_role],
    enabled: person !== null,
    queryFn: async (): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { limit: 5 } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load recent sessions.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const workspaceSummaryQuery = useQuery({
    queryKey: ["workspace-summary", person?.id, person?.active_role],
    enabled: person !== null,
    staleTime: 0,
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

  const liveSessions = liveSessionsQuery.data ?? [];
  const allSessions = recentSessionsQuery.data ?? [];
  const recentSessions = allSessions.slice(0, 5);
  const nowMs = Date.now();
  const editableEndedSessions = isStudent
    ? []
    : (editableEndedQuery.data ?? []).filter((session) =>
        isEditableEndedSession(session, person, nowMs),
      );
  const sessionsPending =
    liveSessionsQuery.isPending ||
    recentSessionsQuery.isPending ||
    (!isStudent && editableEndedQuery.isPending);
  const sessionsErrored =
    liveSessionsQuery.isError || recentSessionsQuery.isError;
  const showDayZeroLaunchpad =
    !sessionsPending &&
    !sessionsErrored &&
    liveSessions.length === 0 &&
    editableEndedSessions.length === 0 &&
    recentSessions.length === 0;
  const workspaceSummary = workspaceSummaryQuery.data;
  const quickLinks = buildWorkspaceLinks(person);

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
            Welcome, {person.name}
          </h1>
          <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2.5 py-0.5 text-xs font-medium text-ink-strong">
            {person.active_role}
          </span>
        </div>

        <Link
          to={`/persons/${person.id}`}
          onPointerEnter={() =>
            prefetchRouteIntent(queryClient, `/persons/${person.id}`, person)
          }
          onFocus={() =>
            prefetchRouteIntent(queryClient, `/persons/${person.id}`, person)
          }
          className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        >
          <span>View profile</span>
          <ArrowRight className="h-4 w-4" aria-hidden="true" />
        </Link>
      </header>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12 lg:items-start">
        <div className="space-y-6 lg:col-span-8">
          {liveSessions.length > 0 ? (
            <section
              aria-labelledby="live-now-heading"
              className="overflow-hidden rounded-md border border-status-green-border bg-surface"
            >
              <div className="flex items-center gap-2 border-b border-status-green-border/40 bg-status-green-soft px-4 py-2.5">
                <span
                  className="h-2.5 w-2.5 rounded-pill bg-status-green-border animate-pulse motion-reduce:animate-none"
                  aria-hidden="true"
                />
                <h2
                  id="live-now-heading"
                  className="text-sm font-semibold text-status-green-text"
                >
                  Live now
                </h2>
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
                          <LiveElapsedTimer startedAt={session.started_at} />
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
                          className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                        >
                          <span>Open session</span>
                          <ArrowRight className="h-4 w-4" aria-hidden="true" />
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
              className="overflow-hidden rounded-md border border-status-amber-border bg-surface"
            >
              <div className="flex items-center justify-between gap-2 border-b border-status-amber-border/40 bg-status-amber-soft px-4 py-2.5">
                <h2
                  id="editable-window-heading"
                  className="text-sm font-semibold text-status-amber-text"
                >
                  Editable window
                </h2>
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
                        className="btn-tactile inline-flex h-8 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      >
                        <span>Continue editing</span>
                        <ArrowRight
                          className="h-3.5 w-3.5"
                          aria-hidden="true"
                        />
                      </Link>
                    </li>
                  );
                })}
              </ul>
            </section>
          ) : null}

          {recentSessionsQuery.isPending && allSessions.length === 0 ? (
            <DelayedSkeleton label="Loading recent sessions" />
          ) : recentSessions.length > 0 ? (
            <section
              aria-labelledby="recent-sessions-heading"
              className="space-y-3"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2
                  id="recent-sessions-heading"
                  className="text-lg font-semibold text-ink-strong"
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
                  className="inline-flex items-center gap-1 text-sm font-medium text-primary hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                >
                  <span>View all sessions</span>
                  <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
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
              className="space-y-4 rounded-md border border-border-hairline bg-surface p-6"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="eyebrow-label">Workspace overview</p>
                {workspaceSummary?.business_today ? (
                  <span className="mono-id rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium text-ink-muted tabular-nums">
                    {workspaceSummary.business_today}
                  </span>
                ) : null}
              </div>

              <div className="space-y-1.5">
                <h2
                  id="day-zero-heading"
                  className="text-lg font-semibold text-ink-strong"
                >
                  {canManageAcademic(person.active_role) &&
                  workspaceSummary &&
                  !workspaceSummary.hierarchy_configured
                    ? "Set up your institutional workspace"
                    : "No teaching sessions recorded yet"}
                </h2>
                <p className="text-sm text-ink-muted">
                  {canManageAcademic(person.active_role)
                    ? workspaceSummary && !workspaceSummary.hierarchy_configured
                      ? "Configure your academic hierarchy, cohorts, subjects, and people directory so instructors can start live sessions."
                      : "Cohorts are ready. Create additional groups, manage subjects, or inspect teaching sessions as instructors go live."
                    : person.active_role === "STUDENT"
                      ? "When instructors start sessions for your cohort or special groups, live streams, notes, and materials will appear here."
                      : "Start a live teaching session for an open academic cohort or special group to publish notes and materials."}
                </p>
              </div>

              {workspaceSummary ? (
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                  <div className="rounded-sm border border-border-hairline bg-canvas-well p-3">
                    <p className="text-xs font-medium text-ink-muted">
                      Academic groups
                    </p>
                    <p className="mt-1 text-lg font-semibold text-ink-strong tabular-nums">
                      {workspaceSummary.academic_group_count}
                    </p>
                  </div>
                  <div className="rounded-sm border border-border-hairline bg-canvas-well p-3">
                    <p className="text-xs font-medium text-ink-muted">
                      Special groups
                    </p>
                    <p className="mt-1 text-lg font-semibold text-ink-strong tabular-nums">
                      {workspaceSummary.special_group_count}
                    </p>
                  </div>
                  <div className="rounded-sm border border-border-hairline bg-canvas-well p-3">
                    <p className="text-xs font-medium text-ink-muted">
                      Sessions
                    </p>
                    <p className="mt-1 text-lg font-semibold text-ink-strong tabular-nums">
                      {workspaceSummary.session_count}
                    </p>
                  </div>
                  {workspaceSummary.subject_count !== null ? (
                    <div className="rounded-sm border border-border-hairline bg-canvas-well p-3">
                      <p className="text-xs font-medium text-ink-muted">
                        Subjects
                      </p>
                      <p className="mt-1 text-lg font-semibold text-ink-strong tabular-nums">
                        {workspaceSummary.subject_count}
                      </p>
                    </div>
                  ) : null}
                  {workspaceSummary.person_count !== null ? (
                    <div className="rounded-sm border border-border-hairline bg-canvas-well p-3">
                      <p className="text-xs font-medium text-ink-muted">
                        People
                      </p>
                      <p className="mt-1 text-lg font-semibold text-ink-strong tabular-nums">
                        {workspaceSummary.person_count}
                      </p>
                    </div>
                  ) : null}
                </div>
              ) : null}

              <div className="flex flex-wrap items-center gap-3 pt-1">
                {canManageAcademic(person.active_role) ? (
                  <>
                    <Link
                      to="/groups"
                      className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      <span>Configure cohorts</span>
                      <ArrowRight className="h-4 w-4" aria-hidden="true" />
                    </Link>
                    <Link
                      to="/imports"
                      className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                    >
                      Bulk import
                    </Link>
                  </>
                ) : person.active_role === "STUDENT" ? (
                  <>
                    <Link
                      to="/sessions"
                      className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      <span>Browse sessions</span>
                      <ArrowRight className="h-4 w-4" aria-hidden="true" />
                    </Link>
                    <Link
                      to="/groups"
                      className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                    >
                      Academic Cohort
                    </Link>
                  </>
                ) : (
                  <>
                    <Link
                      to="/sessions?start=1"
                      className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      <span>Start session</span>
                      <ArrowRight className="h-4 w-4" aria-hidden="true" />
                    </Link>
                    <Link
                      to="/sessions"
                      className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                    >
                      Browse sessions
                    </Link>
                  </>
                )}
              </div>
            </section>
          ) : null}
        </div>

        <aside className="space-y-6 lg:col-span-4">
          <section
            aria-label="Cohort summary"
            className="space-y-3 rounded-md border border-border-hairline bg-canvas-well p-4"
          >
            <p className="eyebrow-label">Memberships</p>
            <div className="grid grid-cols-2 gap-3">
              <div className="rounded-sm bg-surface p-3">
                <p className="text-xs font-medium text-ink-muted">
                  Academic groups
                </p>
                <p className="mt-1 text-xl font-semibold text-ink-strong tabular-nums">
                  {person.academic_group_count}
                </p>
              </div>
              <div className="rounded-sm bg-surface p-3">
                <p className="text-xs font-medium text-ink-muted">
                  Special groups
                </p>
                <p className="mt-1 text-xl font-semibold text-ink-strong tabular-nums">
                  {person.special_group_count}
                </p>
              </div>
            </div>
          </section>

          <section
            aria-labelledby="workspace-links-heading"
            className="space-y-3"
          >
            <h2
              id="workspace-links-heading"
              className="text-lg font-semibold text-ink-strong"
            >
              Workspace
            </h2>

            <div className="overflow-hidden rounded-md border border-border-hairline bg-surface divide-y divide-border-hairline">
              {quickLinks.map((item) => (
                <Link
                  key={item.to}
                  to={item.to}
                  onPointerEnter={() =>
                    prefetchRouteIntent(queryClient, item.to, person)
                  }
                  onFocus={() =>
                    prefetchRouteIntent(queryClient, item.to, person)
                  }
                  className="flex items-center justify-between gap-3 px-4 py-3.5 transition-colors duration-150 hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                >
                  <div className="min-w-0 space-y-0.5">
                    <p className="text-sm font-semibold text-primary">
                      {item.label}
                    </p>
                    <p className="text-xs text-ink-muted">{item.description}</p>
                  </div>
                  <ArrowRight
                    className="h-4 w-4 shrink-0 text-ink-muted"
                    aria-hidden="true"
                  />
                </Link>
              ))}
            </div>
          </section>
        </aside>
      </div>
    </div>
  );
}
