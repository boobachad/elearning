import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Lock } from "lucide-react";
import { Link } from "react-router-dom";
import {
  apiClient,
  type CurrentPersonResponse,
  type SessionLifecycleState,
  type TeachingSessionSummary,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import {
  canInspectAllSessions,
  canManagePeople,
  canViewSessionContent,
  canViewSubjects,
} from "../auth/roles";

interface QuickLink {
  to: string;
  label: string;
  description: string;
}

function formatStartedAt(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return date.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function SessionStatusBadge({ state }: { state: SessionLifecycleState }) {
  if (state === "LIVE") {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-xs border border-status-green-border bg-status-green-soft px-2 py-0.5 text-xs font-semibold text-status-green-text">
        <span
          className="h-2 w-2 rounded-pill bg-status-green-border animate-pulse motion-reduce:animate-none"
          aria-hidden="true"
        />
        <span>LIVE</span>
      </span>
    );
  }
  if (state === "ENDED") {
    return (
      <span className="inline-flex items-center rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-semibold text-status-amber-text">
        ENDED
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1 rounded-xs border border-status-slate-border bg-status-slate-soft px-2 py-0.5 text-xs font-semibold text-status-slate-text">
      <Lock className="h-3 w-3" aria-hidden="true" />
      <span>LOCKED</span>
    </span>
  );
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

  if (role === "FACULTY" || role === "GUEST_INSTRUCTOR") {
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
      description: "Browse and manage academic subjects and group mappings.",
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
    links.push({
      to: "/manage/people",
      label: "Manage People",
      description: "Create accounts, grant or revoke roles, and manage access.",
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

/** Institutional launchpad displaying greeting, active live sessions, recent sessions, and role-scoped routes. */
export function HomePage() {
  const { person } = useAuth();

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

  const recentSessionsQuery = useQuery({
    queryKey: ["home", "recent-sessions", person?.id, person?.active_role],
    enabled: person !== null,
    queryFn: async (): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions");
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

  if (!person) {
    return null;
  }

  const liveSessions = liveSessionsQuery.data ?? [];
  const recentSessions = (recentSessionsQuery.data ?? []).slice(0, 5);
  const canViewSessionsRoute = person.active_role !== "STUDENT";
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
          className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        >
          <span>View profile</span>
          <ArrowRight className="h-4 w-4" aria-hidden="true" />
        </Link>
      </header>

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
                        <span className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs text-ink-strong">
                          <span className="font-mono font-semibold">
                            {session.subject_code}
                          </span>
                          {session.subject_name ? (
                            <span className="text-ink-muted">
                              {session.subject_name}
                            </span>
                          ) : null}
                        </span>
                      ) : null}
                    </div>

                    <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
                      <span>Instructor: {session.instructor_name}</span>
                      {session.groups.map((grp) => (
                        <span
                          key={grp.id}
                          className="rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs text-ink-body"
                        >
                          {grp.name}
                        </span>
                      ))}
                    </div>
                  </div>

                  {canOpen ? (
                    <Link
                      to={`/sessions/${session.slug}`}
                      className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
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

      {recentSessions.length > 0 ? (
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
            {canViewSessionsRoute ? (
              <Link
                to="/sessions"
                className="inline-flex items-center gap-1 text-sm font-medium text-primary hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                <span>View all sessions</span>
                <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
              </Link>
            ) : null}
          </div>

          <ul className="overflow-hidden rounded-md border border-border-hairline bg-surface divide-y divide-border-hairline">
            {recentSessions.map((session) => {
              const canOpen = canViewSessionContent(
                person.active_role,
                session.instructor_id,
                person.id,
              );
              return (
                <li
                  key={session.id}
                  className="flex flex-wrap items-center justify-between gap-4 px-5 py-3.5 hover:bg-canvas"
                >
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      {canOpen ? (
                        <Link
                          to={`/sessions/${session.slug}`}
                          className="text-sm font-semibold text-primary hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                        >
                          {session.title}
                        </Link>
                      ) : (
                        <span className="text-sm font-semibold text-ink-strong">
                          {session.title}
                        </span>
                      )}

                      <SessionStatusBadge state={session.lifecycle_state} />

                      {session.subject_code ? (
                        <span className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs text-ink-strong">
                          <span className="font-mono font-semibold">
                            {session.subject_code}
                          </span>
                          {session.subject_name ? (
                            <span className="text-ink-muted">
                              {session.subject_name}
                            </span>
                          ) : null}
                        </span>
                      ) : null}
                    </div>

                    <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
                      <span>Instructor: {session.instructor_name}</span>
                      <span aria-hidden="true">·</span>
                      <span className="tabular-nums">
                        {formatStartedAt(session.started_at)}
                      </span>
                      {session.groups.map((grp) => (
                        <span
                          key={grp.id}
                          className="rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs text-ink-body"
                        >
                          {grp.name}
                        </span>
                      ))}
                    </div>
                  </div>

                  {!canOpen ? (
                    <span className="text-xs text-ink-muted">
                      Metadata only
                    </span>
                  ) : null}
                </li>
              );
            })}
          </ul>
        </section>
      ) : null}

      <section aria-labelledby="workspace-links-heading" className="space-y-3">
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
              className="flex items-center justify-between gap-4 px-5 py-4 hover:bg-surface-muted transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <div className="min-w-0 space-y-0.5">
                <p className="text-sm font-semibold text-primary">
                  {item.label}
                </p>
                <p className="text-sm text-ink-muted">{item.description}</p>
              </div>
              <ArrowRight
                className="h-4 w-4 shrink-0 text-ink-muted"
                aria-hidden="true"
              />
            </Link>
          ))}
        </div>
      </section>
    </div>
  );
}
