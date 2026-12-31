import { useQuery } from "@tanstack/react-query";
import { ArrowRight, CalendarClock } from "lucide-react";
import { Link } from "react-router-dom";
import {
  apiClient,
  type StudentAttendanceSummaryResponse,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import {
  AttendanceBreakdownBar,
  TONE_BADGE_CLASS,
} from "@/components/AttendanceBreakdownBar";
import { EmptyState } from "@/components/EmptyState";
import { queryKeys } from "@/lib/queryKeys";

function formatSessionDate(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return new Intl.DateTimeFormat(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
  }).format(date);
}

/** Student self-only attendance overview and taken-only session history (/attendance). */
export function StudentAttendancePage() {
  const summaryQuery = useQuery({
    queryKey: queryKeys.myAttendanceSummary(),
    queryFn: async ({ signal }): Promise<StudentAttendanceSummaryResponse> => {
      const res = await apiClient.GET("/api/v1/students/me/attendance", {
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load your attendance summary.",
        );
      }
      return res.data;
    },
  });

  if (summaryQuery.isPending) {
    return (
      <section
        className="mx-auto max-w-4xl space-y-5"
        aria-busy="true"
        aria-label="Loading attendance"
      >
        <div className="h-8 w-44 rounded-sm bg-surface-muted animate-pulse motion-reduce:animate-none" />
        <div className="h-28 rounded-md border border-border-hairline bg-surface animate-pulse motion-reduce:animate-none" />
        <div className="h-44 rounded-md border border-border-hairline bg-surface animate-pulse motion-reduce:animate-none" />
      </section>
    );
  }

  if (summaryQuery.error || !summaryQuery.data) {
    return (
      <div className="mx-auto max-w-4xl space-y-4">
        <AlertBanner
          variant="error"
          message={
            summaryQuery.error instanceof Error
              ? summaryQuery.error.message
              : "Unable to load your attendance record."
          }
          action={
            <button
              type="button"
              onClick={() => void summaryQuery.refetch()}
              className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
            >
              Retry
            </button>
          }
        />
      </div>
    );
  }

  const data = summaryQuery.data;

  return (
    <div className="mx-auto max-w-4xl space-y-6">
      <header className="space-y-1.5 border-b border-border-hairline pb-4">
        <h1 className="page-title text-2xl sm:text-3xl">My Attendance</h1>
        <p className="text-sm text-ink-muted">
          Raw counts and percentages across sessions where attendance was taken.
        </p>
      </header>

      <section
        aria-labelledby="attendance-overview-heading"
        className="card-surface p-5 space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2
            id="attendance-overview-heading"
            className="text-sm font-semibold text-ink-strong"
          >
            Overall breakdown
          </h2>
          <span className="text-xs text-ink-muted tabular-nums">
            {data.sessions_conducted}{" "}
            {data.sessions_conducted === 1 ? "session" : "sessions"} conducted
          </span>
        </div>

        <AttendanceBreakdownBar
          sessionsConducted={data.sessions_conducted}
          statusCounts={data.status_counts}
        />
      </section>

      <section
        aria-labelledby="attendance-history-heading"
        className="space-y-3"
      >
        <div className="flex items-center justify-between gap-2">
          <h2
            id="attendance-history-heading"
            className="text-base font-semibold text-ink-strong"
          >
            Session log
          </h2>
          <span className="text-xs text-ink-muted tabular-nums">
            {data.sessions.length}
          </span>
        </div>

        {data.sessions.length === 0 ? (
          <EmptyState
            icon={<CalendarClock className="h-5 w-5" aria-hidden="true" />}
            title="No attendance recorded yet"
            description="Sessions appear here once an instructor takes attendance."
          />
        ) : (
          <div className="card-surface overflow-hidden">
            <ul className="divide-y divide-border-hairline">
              {data.sessions.map((row) => (
                <li
                  key={row.session_id}
                  className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5 transition-colors duration-150 hover:bg-canvas/50"
                >
                  <div className="min-w-0 flex-1 space-y-1">
                    <Link
                      to={`/sessions/${encodeURIComponent(row.session_slug)}`}
                      className="group inline-flex max-w-full items-center gap-1.5 text-sm font-medium text-primary hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      <span className="line-clamp-2">{row.session_title}</span>
                      <ArrowRight
                        className="h-3.5 w-3.5 shrink-0 opacity-60 transition-transform duration-150 ease-[var(--ease-out)] group-hover:translate-x-0.5"
                        aria-hidden="true"
                      />
                    </Link>
                    <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-xs text-ink-muted">
                      <span className="tabular-nums">
                        {formatSessionDate(row.started_at)}
                      </span>
                      {row.subject_name || row.subject_code ? (
                        <>
                          <span className="hidden sm:inline" aria-hidden="true">
                            ·
                          </span>
                          <span>
                            {row.subject_code
                              ? `${row.subject_code} ${row.subject_name ?? ""}`.trim()
                              : row.subject_name}
                          </span>
                        </>
                      ) : null}
                    </div>
                    {row.note ? (
                      <p className="text-xs text-ink-muted [overflow-wrap:anywhere]">
                        Note: {row.note}
                      </p>
                    ) : null}
                  </div>

                  {row.status ? (
                    <span
                      className={`inline-flex shrink-0 items-center whitespace-nowrap rounded-xs border px-2 py-0.5 text-xs font-medium ${TONE_BADGE_CLASS[row.status.tone]}`}
                    >
                      {row.status.label}
                    </span>
                  ) : (
                    <span className="inline-flex shrink-0 items-center whitespace-nowrap rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-muted">
                      Unmarked
                    </span>
                  )}
                </li>
              ))}
            </ul>
          </div>
        )}
      </section>
    </div>
  );
}
