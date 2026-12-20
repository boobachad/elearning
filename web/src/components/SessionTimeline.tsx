import { type QueryClient, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, Lock } from "lucide-react";
import { Link } from "react-router-dom";
import {
  apiClient,
  type Role,
  type TeachingSessionDetail,
  type TeachingSessionSummary,
  toApiRequestError,
} from "../api/client";
import { canViewSessionContent } from "../auth/roles";
import { prefetchRouteChunk } from "../lib/prefetch";
import { ParticipatingGroups } from "./ParticipatingGroups";

const SESSION_PREFETCH_STALE_MS = 30_000;

/** Formats an ISO timestamp for session timeline cards, degrading invalid/missing dates gracefully. */
export function formatStartedAt(iso: string): string {
  if (!iso) {
    return "—";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  return date.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function getDateBadgeParts(iso: string): { month: string; day: string } {
  if (!iso) {
    return { month: "—", day: "—" };
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return { month: "—", day: "—" };
  }
  const month = date.toLocaleString("en-US", { month: "short" }).toUpperCase();
  const day = String(date.getDate()).padStart(2, "0");
  return { month, day };
}

/** Prefetches both the SessionDetailPage route chunk and session-detail query payload. */
export function prefetchSessionDetail(
  queryClient: QueryClient,
  slug: string,
): void {
  prefetchRouteChunk(`/sessions/${slug}`);
  void queryClient.prefetchQuery({
    queryKey: ["session-detail", slug],
    staleTime: SESSION_PREFETCH_STALE_MS,
    queryFn: async (): Promise<TeachingSessionDetail> => {
      const res = await apiClient.GET("/api/v1/sessions/{slug}", {
        params: { path: { slug } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to prefetch teaching session.",
        );
      }
      return res.data;
    },
  });
}

/** Semantic status badge for LIVE, ENDED, and LOCKED teaching sessions. */
function SessionStatusBadge({
  state,
}: {
  state: TeachingSessionSummary["lifecycle_state"];
}) {
  if (state === "LIVE") {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-xs border border-status-green-border bg-status-green-soft px-2 py-0.5 text-xs font-semibold tracking-wide text-status-green-text tabular-nums">
        <span
          className="h-1.5 w-1.5 shrink-0 rounded-pill bg-status-green-border"
          aria-hidden="true"
        />
        <span>LIVE</span>
      </span>
    );
  }
  if (state === "ENDED") {
    return (
      <span className="inline-flex items-center rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-semibold tracking-wide text-status-amber-text tabular-nums">
        ENDED
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1 rounded-xs border border-status-slate-border bg-status-slate-soft px-2 py-0.5 text-xs font-semibold tracking-wide text-status-slate-text tabular-nums">
      <Lock className="h-3 w-3" aria-hidden="true" />
      <span>LOCKED</span>
    </span>
  );
}

export interface SessionTimelineProps {
  sessions: readonly TeachingSessionSummary[];
  viewerRole: Role;
  viewerId: string;
  emptyMessage: string;
  showOpenButton?: boolean;
  datePrefix?: string;
}

/** Shared date-badged vertical session timeline with No Peeping enforcement and intent prefetching. */
export function SessionTimeline({
  sessions,
  viewerRole,
  viewerId,
  emptyMessage,
  showOpenButton = false,
  datePrefix,
}: SessionTimelineProps) {
  const queryClient = useQueryClient();

  if (sessions.length === 0) {
    return <p className="p-6 text-sm text-ink-muted">{emptyMessage}</p>;
  }

  return (
    <ol className="space-y-2.5">
      {sessions.map((sess, index) => {
        const canOpen = canViewSessionContent(
          viewerRole,
          sess.instructor_id,
          viewerId,
        );
        const { month, day } = getDateBadgeParts(sess.started_at);
        const visibleGroups =
          sess.groups.length > 3 ? sess.groups.slice(0, 3) : sess.groups;
        const hiddenGroupCount = sess.groups.length - visibleGroups.length;
        const hasNext = index < sessions.length - 1;

        const handlePrefetch = () => {
          if (canOpen) {
            prefetchSessionDetail(queryClient, sess.slug);
          }
        };

        return (
          <li
            key={sess.id}
            className="cv-row card-surface card-interactive flex gap-4 p-4"
          >
            <div className="flex shrink-0 flex-col items-center">
              <div
                aria-hidden="true"
                className="flex h-11 w-11 flex-col items-center justify-center rounded-sm border border-border-hairline bg-canvas-well tabular-nums"
              >
                <span className="text-xs font-semibold uppercase leading-none tracking-wider text-ink-muted">
                  {month}
                </span>
                <span className="mt-0.5 text-sm font-semibold leading-none text-ink-strong">
                  {day}
                </span>
              </div>
              {hasNext ? (
                <span
                  aria-hidden="true"
                  className="mt-2 w-px flex-1 bg-border-hairline"
                />
              ) : null}
            </div>

            <div className="min-w-0 flex-1 flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0 flex-1 space-y-1.5">
                <div className="flex flex-wrap items-center gap-2">
                  {canOpen ? (
                    <Link
                      to={`/sessions/${sess.slug}`}
                      onPointerEnter={handlePrefetch}
                      onFocus={handlePrefetch}
                      className="text-sm font-semibold text-ink-strong transition-colors duration-150 hover:text-primary hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      {sess.title}
                    </Link>
                  ) : (
                    <span className="text-sm font-semibold text-ink-strong">
                      {sess.title}
                    </span>
                  )}

                  <SessionStatusBadge state={sess.lifecycle_state} />

                  {sess.subject_code ? (
                    <span className="inline-flex items-center gap-1.5 rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs text-ink-strong">
                      <span className="mono-id font-semibold">
                        {sess.subject_code}
                      </span>
                      {sess.subject_name ? (
                        <span className="text-ink-muted">
                          {sess.subject_name}
                        </span>
                      ) : null}
                    </span>
                  ) : null}

                  {sess.sub_batch ? (
                    <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-tint px-2 py-0.5 text-xs font-medium text-primary">
                      Sub-batch: {sess.sub_batch.name}
                    </span>
                  ) : null}
                </div>

                <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
                  <span>Instructor: {sess.instructor_name}</span>
                  <span aria-hidden="true">·</span>
                  <span className="tabular-nums">
                    {datePrefix
                      ? `${datePrefix} ${formatStartedAt(sess.started_at)}`
                      : formatStartedAt(sess.started_at)}
                  </span>
                </div>

                {visibleGroups.length > 0 ? (
                  <div className="flex flex-wrap items-center gap-2 pt-0.5">
                    <ParticipatingGroups groups={visibleGroups} />
                    {hiddenGroupCount > 0 ? (
                      <span className="text-xs font-medium text-ink-muted tabular-nums">
                        +{hiddenGroupCount} more
                      </span>
                    ) : null}
                  </div>
                ) : null}
              </div>

              {!canOpen ? (
                <span className="shrink-0 text-xs font-medium text-ink-muted">
                  Metadata only
                </span>
              ) : showOpenButton ? (
                <Link
                  to={`/sessions/${sess.slug}`}
                  onPointerEnter={handlePrefetch}
                  onFocus={handlePrefetch}
                  className="btn-tactile group inline-flex h-8 shrink-0 items-center gap-1.5 rounded-sm border border-border-hairline bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                >
                  <span>Open session</span>
                  <ArrowRight
                    className="h-3 w-3 shrink-0 text-ink-muted transition-transform duration-150 ease-[var(--ease-out)] group-hover:translate-x-0.5"
                    aria-hidden="true"
                  />
                </Link>
              ) : null}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
