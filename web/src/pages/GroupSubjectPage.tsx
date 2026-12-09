import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, Plus } from "lucide-react";
import { Link, useParams } from "react-router-dom";
import {
  type AcademicGroupDetail,
  ApiRequestError,
  apiClient,
  type GroupLifecycleState,
  type Subject,
  type TeachingSessionSummary,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { canStartSession, canViewSubjects } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";
import { SessionTimeline } from "../components/SessionTimeline";

const LIFECYCLE_BADGE_CLASSES: Record<GroupLifecycleState, string> = {
  OPEN: "border-status-green-border bg-status-green-soft text-status-green-text",
  NOT_STARTED:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  CLOSED:
    "border-status-slate-border bg-status-slate-soft text-status-slate-text",
};

/** Subject-within-cohort workspace page displaying academic group context and mapped subject metadata. */
export function GroupSubjectPage() {
  const { slug = "", code = "" } = useParams<{ slug: string; code: string }>();
  const { person } = useAuth();

  const decodedCode = decodeURIComponent(code);

  const groupQuery = useQuery({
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

  const groupId = groupQuery.data?.id;

  const subjectsQuery = useQuery({
    queryKey: ["subjects", "for-group", groupId],
    enabled: Boolean(groupId),
    queryFn: async (): Promise<Subject[]> => {
      const res = await apiClient.GET("/api/v1/subjects", {
        params: { query: { academic_group_id: groupId } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load subject mapping.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const matchedSubjectFromGroup = groupQuery.data?.subjects.find(
    (s) => s.subject_code.toLowerCase() === decodedCode.toLowerCase(),
  );
  const matchedSubjectFromQuery = (subjectsQuery.data ?? []).find(
    (s) => s.subject_code.toLowerCase() === decodedCode.toLowerCase(),
  );
  const resolvedSubjectId =
    matchedSubjectFromQuery?.id ?? matchedSubjectFromGroup?.id;

  const sessionsQuery = useQuery({
    queryKey: ["sessions", "group-subject", groupId, resolvedSubjectId],
    enabled: Boolean(groupId && resolvedSubjectId),
    queryFn: async (): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
    }> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: {
          query: {
            academic_group_id: groupId,
            subject_id: resolvedSubjectId,
            limit: 200,
          },
        },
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

  if (groupQuery.isPending) {
    return (
      <div className="space-y-4" aria-busy="true">
        <div className="h-6 w-1/4 rounded-xs bg-surface-muted animate-pulse" />
        <div className="h-32 w-full rounded-md bg-surface-muted animate-pulse" />
      </div>
    );
  }

  if (groupQuery.error || !groupQuery.data) {
    return (
      <AlertBanner
        variant="error"
        message={
          groupQuery.error instanceof ApiRequestError
            ? groupQuery.error.message
            : "Unable to load cohort subject view."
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

  const group = groupQuery.data;
  const matchedSubject =
    (subjectsQuery.data ?? []).find(
      (s) => s.subject_code.toLowerCase() === decodedCode.toLowerCase(),
    ) ??
    group.subjects.find(
      (s) => s.subject_code.toLowerCase() === decodedCode.toLowerCase(),
    );

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Link
          to={`/groups/${group.slug}`}
          className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to {group.label}</span>
        </Link>

        {person && canViewSubjects(person.active_role) ? (
          <Link
            to="/subjects"
            className="text-sm font-medium text-primary hover:underline"
          >
            All subjects
          </Link>
        ) : null}
      </div>

      <header className="space-y-2 border-b border-border-hairline pb-4">
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 font-mono text-xs font-medium text-ink-strong">
            {matchedSubject?.subject_code ?? decodedCode}
          </span>
          <span
            className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${LIFECYCLE_BADGE_CLASSES[group.lifecycle_state]}`}
          >
            {group.lifecycle_state}
          </span>
          <span className="text-sm tabular-nums text-ink-muted">
            {group.effective_from} – {group.effective_to ?? "Ongoing"}
          </span>
        </div>

        <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
          {matchedSubject?.name ?? decodedCode}
        </h1>
        <p className="text-sm text-ink-muted">{group.label}</p>
      </header>

      {subjectsQuery.error ? (
        <AlertBanner
          variant="error"
          message={
            subjectsQuery.error instanceof ApiRequestError
              ? subjectsQuery.error.message
              : "Unable to load subject details."
          }
        />
      ) : null}

      <section className="rounded-md border border-border-hairline bg-surface">
        <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
          <h2 className="text-base font-semibold text-ink-strong">
            Teaching sessions
          </h2>

          {person &&
          canStartSession(person.active_role) &&
          group.lifecycle_state === "OPEN" ? (
            <Link
              to={`/sessions?start=1&group_type=ACADEMIC&academic_group_id=${encodeURIComponent(group.id)}${resolvedSubjectId ? `&subject_id=${encodeURIComponent(resolvedSubjectId)}` : ""}`}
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
              emptyMessage="No teaching sessions recorded for this subject in this cohort."
              showOpenButton
            />
          </div>
        ) : null}
      </section>

      <section className="rounded-md border border-border-hairline bg-surface p-5 space-y-3">
        <h2 className="text-base font-semibold text-ink-strong">
          Allocated guest instructors
        </h2>
        {group.instructors.length === 0 ? (
          <p className="text-sm text-ink-muted">
            No guest instructors allocated to this cohort.
          </p>
        ) : (
          <ul className="divide-y divide-border-hairline border-t border-border-hairline">
            {group.instructors.map((inst) => (
              <li
                key={inst.id}
                className="flex items-center justify-between py-2.5 text-sm"
              >
                <span className="font-medium text-ink-strong">{inst.name}</span>
                <span className="text-ink-muted">{inst.email}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}
