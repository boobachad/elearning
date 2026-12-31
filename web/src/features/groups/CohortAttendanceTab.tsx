import { useInfiniteQuery } from "@tanstack/react-query";
import { Users } from "lucide-react";
import { useMemo, useState } from "react";
import {
  type AcademicSubBatch,
  apiClient,
  type CohortAttendanceResponse,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { AttendanceBreakdownBar } from "@/components/AttendanceBreakdownBar";
import { EmptyState } from "@/components/EmptyState";
import { useHybridInfiniteScroll } from "@/hooks/useHybridInfiniteScroll";
import { pluralize } from "@/lib/format";
import { queryKeys } from "@/lib/queryKeys";

const COHORT_ATTENDANCE_PAGE_SIZE = 50;

interface CohortAttendanceTabProps {
  slug: string;
  subjects: readonly { id: string; subject_code: string; name: string }[];
  subBatches: readonly AcademicSubBatch[];
}

/**
 * Staff Cohort Attendance matrix tab for GroupDetailPage (SSOT §5.4 & §8 Phase 4.3).
 * Uses hybrid infinite loading (`useInfiniteQuery` + `useHybridInfiniteScroll`), subject & sub-batch filters,
 * and calm `AttendanceBreakdownBar` per student.
 */
export function CohortAttendanceTab({
  slug,
  subjects,
  subBatches,
}: CohortAttendanceTabProps) {
  const [subjectId, setSubjectId] = useState("");
  const [subBatchId, setSubBatchId] = useState("");

  const filterKey = `${subjectId}|${subBatchId}`;

  const attendanceQuery = useInfiniteQuery({
    queryKey: queryKeys.cohortAttendance(slug, filterKey),
    initialPageParam: 0,
    queryFn: async ({
      pageParam,
      signal,
    }): Promise<CohortAttendanceResponse & { nextOffset: number | null }> => {
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/attendance",
        {
          params: {
            path: { slug },
            query: {
              ...(subjectId ? { subject_id: subjectId } : {}),
              ...(subBatchId ? { sub_batch_id: subBatchId } : {}),
              limit: COHORT_ATTENDANCE_PAGE_SIZE,
              ...(pageParam > 0 ? { offset: pageParam } : {}),
            },
          },
          signal,
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load cohort attendance.",
        );
      }
      const loaded = pageParam + res.data.items.length;
      return {
        ...res.data,
        nextOffset:
          loaded < res.data.total_count && res.data.items.length > 0
            ? loaded
            : null,
      };
    },
    getNextPageParam: (lastPage) => lastPage.nextOffset,
  });

  const rows = useMemo(
    () => attendanceQuery.data?.pages.flatMap((page) => page.items) ?? [],
    [attendanceQuery.data],
  );
  const firstPage = attendanceQuery.data?.pages[0];
  const totalCount = firstPage?.total_count ?? rows.length;
  const remainingCount = Math.max(0, totalCount - rows.length);
  const unassignedCount = firstPage?.unassigned_student_count ?? 0;

  const { sentinelRef, showLoadMoreButton } = useHybridInfiniteScroll({
    hasNextPage: Boolean(attendanceQuery.hasNextPage),
    isFetching: attendanceQuery.isFetchingNextPage,
    fetchNextPage: attendanceQuery.fetchNextPage,
    resetKey: filterKey,
  });

  return (
    <section aria-label="Cohort attendance" className="space-y-4">
      <div className="flex flex-wrap items-end gap-3 rounded-md border border-border-hairline bg-surface p-4">
        <div className="min-w-0 w-full sm:w-56 space-y-1">
          <label
            htmlFor="cohort-attendance-subject"
            className="block text-xs font-medium text-ink-muted"
          >
            Subject
          </label>
          <select
            id="cohort-attendance-subject"
            value={subjectId}
            onChange={(event) => setSubjectId(event.target.value)}
            className="h-9 pointer-coarse:min-h-11 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
          >
            <option value="">All subjects</option>
            {subjects.map((sub) => (
              <option key={sub.id} value={sub.id}>
                {sub.subject_code} — {sub.name}
              </option>
            ))}
          </select>
        </div>

        {subBatches.length > 0 ? (
          <div className="min-w-0 w-full sm:w-52 space-y-1">
            <label
              htmlFor="cohort-attendance-sub-batch"
              className="block text-xs font-medium text-ink-muted"
            >
              Sub-batch
            </label>
            <select
              id="cohort-attendance-sub-batch"
              value={subBatchId}
              onChange={(event) => setSubBatchId(event.target.value)}
              className="h-9 pointer-coarse:min-h-11 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
            >
              <option value="">All sub-batches</option>
              {subBatches.map((sb) => (
                <option key={sb.id} value={sb.id}>
                  {sb.name}
                </option>
              ))}
            </select>
          </div>
        ) : null}
      </div>

      {unassignedCount > 0 ? (
        <AlertBanner
          variant="warning"
          message={`${unassignedCount} ${unassignedCount === 1 ? "student is" : "students are"} not assigned to a sub-batch and will only appear in whole-cohort sessions.`}
        />
      ) : null}

      {attendanceQuery.error ? (
        <AlertBanner
          variant="error"
          message={
            attendanceQuery.error instanceof Error
              ? attendanceQuery.error.message
              : "Unable to load cohort attendance."
          }
        />
      ) : attendanceQuery.isPending ? (
        <div
          className="h-40 rounded-md border border-border-hairline bg-surface animate-pulse motion-reduce:animate-none"
          aria-busy="true"
        />
      ) : rows.length === 0 ? (
        <EmptyState
          icon={<Users className="h-5 w-5" aria-hidden="true" />}
          title="No students match this filter"
          description="Try clearing the subject or sub-batch filter to see all cohort students."
        />
      ) : (
        <div className="overflow-hidden rounded-md border border-border-hairline bg-surface">
          <ul className="divide-y divide-border-hairline">
            {rows.map((stu) => (
              <li
                key={stu.student_id}
                className="flex flex-col gap-3 px-4 py-3.5 lg:flex-row lg:items-center lg:justify-between"
              >
                <div className="min-w-0 lg:w-72 shrink-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate text-sm font-medium text-ink-strong">
                      {stu.name}
                    </span>
                    {stu.sub_batch_name ? (
                      <span className="inline-flex items-center rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 text-xs font-medium text-ink-muted">
                        {stu.sub_batch_name}
                      </span>
                    ) : null}
                  </div>
                  <p className="mono-id truncate text-xs text-ink-muted">
                    {stu.enrollment_number || stu.email}
                  </p>
                </div>

                <div className="min-w-0 flex-1">
                  <AttendanceBreakdownBar
                    sessionsConducted={stu.sessions_conducted}
                    statusCounts={stu.status_counts}
                    compact
                  />
                </div>
              </li>
            ))}
          </ul>

          <div
            role="status"
            aria-live="polite"
            className="flex flex-wrap items-center justify-between gap-3 border-t border-border-hairline px-4 py-2.5"
          >
            <p className="text-xs text-ink-muted tabular-nums">
              Showing {rows.length} of {totalCount}{" "}
              {pluralize(totalCount, "student")}
            </p>
            {attendanceQuery.isFetchingNextPage ? (
              <span className="text-xs text-ink-muted">Loading more…</span>
            ) : showLoadMoreButton && remainingCount > 0 ? (
              <button
                type="button"
                onClick={() => void attendanceQuery.fetchNextPage()}
                className="btn-tactile pointer-coarse:min-h-11 inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                Load more ({remainingCount} remaining)
              </button>
            ) : null}
          </div>
          <div ref={sentinelRef} className="h-px w-full" aria-hidden="true" />
        </div>
      )}
    </section>
  );
}
