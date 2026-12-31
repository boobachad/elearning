import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, Plus, UserPlus } from "lucide-react";
import { useEffect, useState } from "react";
import {
  Link,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";
import { toast } from "sonner";
import type { WorkspaceSummaryResponse } from "@/api/client";
import {
  type AcademicGroupDetail,
  type AcademicGroupRosterResponse,
  type AcademicSubBatch,
  ApiRequestError,
  apiClient,
  type TeachingSessionSummary,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { canManageAcademic, canStartSession } from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import {
  EditGroupLifecycleDialog,
  type GroupLifecycleAction,
} from "@/components/EditGroupLifecycleDialog";
import { LifecycleBadge } from "@/components/LifecycleBadge";
import { SessionTimeline } from "@/components/SessionTimeline";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { AssignGuestInstructorDialog } from "@/features/groups/AssignGuestInstructorDialog";
import { CohortAttendanceTab } from "@/features/groups/CohortAttendanceTab";
import {
  PlacementDialog,
  type PlacementModalState,
} from "@/features/groups/PlacementDialog";
import { writeStagedBasketGroups } from "@/features/groups/SelectionBasketBar";
import { SubBatchesPanel } from "@/features/groups/SubBatchesPanel";
import { formatIsoDate as formatDate } from "@/lib/date";
import { parseDownloadFilename, triggerBlobDownload } from "@/lib/download";
import { queryKeys } from "@/lib/queryKeys";
import { useBreadcrumbStore } from "@/stores/useBreadcrumbStore";

type GroupTab =
  | "sessions"
  | "subjects"
  | "roster"
  | "attendance"
  | "sub-batches"
  | "instructors";

function parseGroupTab(raw: string | null): GroupTab {
  switch (raw) {
    case "sessions":
    case "subjects":
    case "roster":
    case "attendance":
    case "sub-batches":
    case "instructors":
      return raw;
    default:
      return "sessions";
  }
}

/** Academic group detail page with canonical link, Sessions, Subjects, Roster, Sub-batches, and Instructors tabs. */
export function GroupDetailPage() {
  const { slug = "" } = useParams<{ slug: string }>();
  const { person } = useAuth();
  const queryClient = useQueryClient();

  const [searchParams, setSearchParams] = useSearchParams();
  const rawTab = parseGroupTab(searchParams.get("tab"));
  const isStudentRole = person?.active_role === "STUDENT";
  const activeTab: GroupTab =
    isStudentRole && (rawTab === "roster" || rawTab === "attendance")
      ? "sessions"
      : rawTab;
  const setActiveTab = (nextTab: GroupTab) => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (nextTab === "sessions") {
          next.delete("tab");
        } else {
          next.set("tab", nextTab);
        }
        return next;
      },
      { replace: true },
    );
  };
  const [placementModal, setPlacementModal] =
    useState<PlacementModalState | null>(null);
  const [assignModalOpen, setAssignModalOpen] = useState(false);
  const navigate = useNavigate();
  const [lifecycleAction, setLifecycleAction] =
    useState<GroupLifecycleAction | null>(null);
  const [exportingRosterCsv, setExportingRosterCsv] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const canManage = person ? canManageAcademic(person.active_role) : false;

  const workspaceSummaryQuery = useQuery({
    queryKey: ["workspace-summary", person?.id, person?.active_role],
    queryFn: async ({ signal }): Promise<WorkspaceSummaryResponse> => {
      const res = await apiClient.GET("/api/v1/workspace-summary", { signal });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load workspace summary.",
        );
      }
      return res.data;
    },
  });

  const businessToday = workspaceSummaryQuery.data?.business_today;

  const detailQuery = useQuery({
    queryKey: queryKeys.academicGroupDetail(slug),
    enabled: Boolean(slug),
    queryFn: async ({ signal }): Promise<AcademicGroupDetail> => {
      const res = await apiClient.GET("/api/v1/academic-groups/{slug}", {
        params: { path: { slug } },
        signal,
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
  });

  const groupId = detailQuery.data?.id;
  const setBreadcrumbLabel = useBreadcrumbStore((state) => state.setLabel);

  useEffect(() => {
    if (slug && detailQuery.data?.label) {
      setBreadcrumbLabel(slug, detailQuery.data.label);
    }
  }, [detailQuery.data?.label, setBreadcrumbLabel, slug]);

  const groupSessionsQuery = useQuery({
    queryKey: ["sessions", "academic-group", groupId],
    enabled: Boolean(groupId),
    queryFn: async ({
      signal,
    }): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
    }> => {
      if (!groupId) {
        return { items: [], totalCount: 0 };
      }
      const res = await apiClient.GET("/api/v1/sessions", {
        params: { query: { academic_group_id: groupId, limit: 200 } },
        signal,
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
  });

  const isStudent = person?.active_role === "STUDENT";

  const rosterQuery = useQuery({
    queryKey: ["academic-group", slug, "roster"],
    enabled:
      !isStudent &&
      Boolean(slug) &&
      (activeTab === "roster" || activeTab === "sub-batches"),
    queryFn: async ({ signal }): Promise<AcademicGroupRosterResponse> => {
      const res = await apiClient.GET("/api/v1/academic-groups/{slug}/roster", {
        params: { path: { slug } },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic group roster.",
        );
      }
      return res.data;
    },
  });

  const subBatchesQuery = useQuery({
    queryKey: ["academic-group", slug, "sub-batches"],
    enabled:
      Boolean(slug) &&
      (activeTab === "roster" ||
        activeTab === "sub-batches" ||
        activeTab === "attendance"),
    queryFn: async ({ signal }): Promise<AcademicSubBatch[]> => {
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/sub-batches",
        {
          params: { path: { slug } },
          signal,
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
  });

  const refreshGroup = async () => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: queryKeys.academicGroupDetail(slug),
      }),
      queryClient.invalidateQueries({
        queryKey: ["academic-group", slug, "sub-batches"],
      }),
      queryClient.invalidateQueries({
        queryKey: ["academic-group", slug, "roster"],
      }),
      queryClient.invalidateQueries({ queryKey: ["academic-groups"] }),
      queryClient.invalidateQueries({ queryKey: ["workspace-summary"] }),
    ]);
  };

  const handleCopyCanonicalLink = async (groupSlug: string) => {
    const canonicalUrl = `${window.location.origin}/groups/${groupSlug}`;
    try {
      if (
        navigator.clipboard &&
        typeof navigator.clipboard.writeText === "function"
      ) {
        await navigator.clipboard.writeText(canonicalUrl);
      }
      toast.success("Canonical link copied.");
    } catch {
      toast.error("Unable to copy link.");
    }
  };

  const handleExportActiveRosterCsv = async (groupSlug: string) => {
    setActionError(null);
    setExportingRosterCsv(true);
    try {
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/roster.csv",
        {
          params: { path: { slug: groupSlug } },
          parseAs: "blob",
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to export active roster CSV.",
        );
      }
      const blob =
        res.data instanceof Blob
          ? res.data
          : new Blob([String(res.data)], { type: "text/csv;charset=utf-8" });
      const filename = parseDownloadFilename(
        res.response.headers.get("Content-Disposition"),
        `${groupSlug}-roster.csv`,
      );
      triggerBlobDownload(filename, blob);
      toast.success("Active roster CSV downloaded.");
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to export active roster CSV.",
      );
    } finally {
      setExportingRosterCsv(false);
    }
  };

  const revokeInstructorMutation = useMutation({
    mutationFn: async ({
      instructorId,
      name,
    }: {
      instructorId: string;
      name: string;
    }) => {
      const res = await apiClient.DELETE(
        "/api/v1/academic-groups/{slug}/instructors/{instructorId}",
        {
          params: { path: { slug, instructorId } },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to revoke instructor.",
        );
      }
      return name;
    },
    onSuccess: async (name) => {
      toast.success(`Revoked ${name}.`);
      await refreshGroup();
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to revoke instructor.",
      );
    },
  });

  const revokingId = revokeInstructorMutation.isPending
    ? (revokeInstructorMutation.variables?.instructorId ?? null)
    : null;

  const handleRevokeInstructor = (instructorId: string, name: string) => {
    setActionError(null);
    revokeInstructorMutation.mutate({ instructorId, name });
  };

  if (detailQuery.isPending) {
    return (
      <div className="space-y-4" aria-busy="true">
        <div className="h-8 w-1/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
        <div className="h-40 w-full rounded-md bg-surface-muted animate-pulse motion-reduce:animate-none" />
      </div>
    );
  }

  if (detailQuery.error || !detailQuery.data) {
    return (
      <AlertBanner
        variant="error"
        title="Academic group unavailable"
        message={
          detailQuery.error instanceof ApiRequestError
            ? detailQuery.error.message
            : "Unable to load academic group."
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

  const group = detailQuery.data;
  const members = rosterQuery.data?.members ?? [];
  const subBatches = subBatchesQuery.data ?? [];
  const allocatedIds = new Set(group.instructors.map((inst) => inst.id));

  const tabs: Array<{ id: GroupTab; label: string; count?: number }> = [
    { id: "sessions", label: "Sessions" },
    { id: "subjects", label: "Subjects", count: group.subjects.length },
    ...(isStudent
      ? []
      : [
          {
            id: "roster" as const,
            label: "Roster",
            ...(rosterQuery.data ? { count: members.length } : {}),
          },
          {
            id: "attendance" as const,
            label: "Attendance",
          },
        ]),
    {
      id: "sub-batches",
      label: "Sub-batches",
      ...(subBatchesQuery.data ? { count: subBatches.length } : {}),
    },
    {
      id: "instructors",
      label: "Instructors",
      count: group.instructors.length,
    },
  ];

  return (
    <div className="space-y-6">
      <header className="space-y-3 border-b border-border-hairline pb-4">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-2">
            <h1 className="page-title text-2xl sm:text-3xl">{group.label}</h1>
            <div className="flex flex-wrap items-center gap-2.5 text-sm">
              <LifecycleBadge state={group.lifecycle_state} />
              <span className="tabular-nums text-ink-muted">
                {group.effective_from} – {group.effective_to ?? "Ongoing"}
              </span>
              <span className="font-mono text-xs text-ink-muted">
                {group.anchor_id}
              </span>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {canManage ? (
              <>
                <button
                  type="button"
                  onClick={() => setLifecycleAction("edit")}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Edit lifecycle
                </button>
                {group.lifecycle_state === "CLOSED" ? (
                  <button
                    type="button"
                    onClick={() => setLifecycleAction("reopen")}
                    className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                  >
                    Reopen cohort
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={() => setLifecycleAction("close")}
                    className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-status-red-border bg-surface px-3 text-sm font-medium text-status-red-text hover:bg-status-red-soft"
                  >
                    Close cohort
                  </button>
                )}
                <button
                  type="button"
                  disabled={exportingRosterCsv}
                  onClick={() => {
                    void handleExportActiveRosterCsv(group.slug);
                  }}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                >
                  {exportingRosterCsv
                    ? "Exporting CSV..."
                    : "Export active roster CSV"}
                </button>
                <button
                  type="button"
                  onClick={() => {
                    writeStagedBasketGroups([group]);
                    void navigate("/groups/bulk-actions?mode=promote-cohorts");
                  }}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
                >
                  Promote this cohort
                </button>
              </>
            ) : null}
            <button
              type="button"
              onClick={() => {
                void handleCopyCanonicalLink(group.slug);
              }}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              <Copy className="h-4 w-4" aria-hidden="true" />
              <span>Copy link</span>
            </button>
          </div>
        </div>

        <Tabs
          value={activeTab}
          onValueChange={(value) => setActiveTab(value as GroupTab)}
          className="sticky top-14 z-10 border-t border-border-hairline bg-canvas/95 py-3 backdrop-blur-xs"
        >
          <TabsList
            aria-label="Academic group sections"
            className="flex flex-wrap gap-1"
          >
            {tabs.map((tab) => {
              const selected = activeTab === tab.id;
              return (
                <TabsTrigger
                  key={tab.id}
                  value={tab.id}
                  id={`tab-${tab.id}`}
                  aria-controls={`panel-${tab.id}`}
                  className={`inline-flex h-9 items-center gap-2 rounded-sm px-3 text-sm font-medium transition-colors duration-150 ${
                    selected
                      ? "bg-primary text-surface"
                      : "text-ink-strong hover:bg-surface-muted"
                  }`}
                >
                  <span>{tab.label}</span>
                  {typeof tab.count === "number" ? (
                    <span
                      className={`rounded-xs px-1.5 py-0.5 text-xs tabular-nums ${
                        selected
                          ? "bg-surface text-primary"
                          : "bg-surface-muted text-ink-muted"
                      }`}
                    >
                      {tab.count}
                    </span>
                  ) : null}
                </TabsTrigger>
              );
            })}
          </TabsList>
        </Tabs>
      </header>

      {actionError ? (
        <AlertBanner variant="error" message={actionError} />
      ) : null}

      {activeTab === "sessions" ? (
        <section
          role="tabpanel"
          id="panel-sessions"
          aria-labelledby="tab-sessions"
          className="space-y-4"
        >
          <div className="rounded-md border border-border-hairline bg-surface">
            <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
              <h2 className="text-base font-semibold text-ink-strong">
                Teaching sessions
              </h2>

              {person &&
              canStartSession(person.active_role) &&
              group.lifecycle_state === "OPEN" ? (
                <Link
                  to={`/sessions/new?group_type=ACADEMIC&group_id=${encodeURIComponent(group.id)}`}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
                >
                  <Plus className="h-4 w-4" aria-hidden="true" />
                  <span>Start session</span>
                </Link>
              ) : null}
            </div>

            {groupSessionsQuery.error ? (
              <div className="border-t border-border-hairline p-4">
                <AlertBanner
                  variant="error"
                  message={
                    groupSessionsQuery.error instanceof ApiRequestError
                      ? groupSessionsQuery.error.message
                      : "Unable to load teaching sessions."
                  }
                />
              </div>
            ) : person ? (
              <div className="border-t border-border-hairline p-4 space-y-3">
                {groupSessionsQuery.data &&
                groupSessionsQuery.data.totalCount >
                  groupSessionsQuery.data.items.length ? (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-sm border border-border-hairline bg-surface-tint px-3.5 py-2 text-xs text-ink-strong">
                    <span className="tabular-nums">
                      Showing {groupSessionsQuery.data.items.length} of{" "}
                      {groupSessionsQuery.data.totalCount} teaching sessions.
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
                  sessions={groupSessionsQuery.data?.items ?? []}
                  viewerRole={person.active_role}
                  viewerId={person.id}
                  emptyMessage="No teaching sessions recorded for this cohort."
                  showOpenButton
                />
              </div>
            ) : null}
          </div>

          <div className="rounded-md border border-border-hairline bg-surface p-5 space-y-3">
            <h2 className="text-base font-semibold text-ink-strong">
              Cohort tiers
            </h2>
            <dl className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              {Object.entries(group.tiers).map(([key, value]) => (
                <div
                  key={key}
                  className="rounded-sm border border-border-hairline bg-canvas px-3 py-2"
                >
                  <dt className="text-xs font-medium uppercase tracking-wide text-ink-muted">
                    {key}
                  </dt>
                  <dd className="mt-0.5 text-sm font-medium text-ink-strong">
                    {value ?? "(None)"}
                  </dd>
                </div>
              ))}
            </dl>
          </div>
        </section>
      ) : null}

      {activeTab === "subjects" ? (
        <section
          role="tabpanel"
          id="panel-subjects"
          aria-labelledby="tab-subjects"
          className="rounded-md border border-border-hairline bg-surface"
        >
          {group.subjects.length === 0 ? (
            <p className="p-6 text-sm text-ink-muted">
              No subjects mapped to this cohort.
            </p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-separate border-spacing-0 text-left text-sm">
                <thead className="bg-surface-muted text-xs font-medium text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-4 py-3">
                      Code
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Subject
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Mapped on
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {group.subjects.map((subject) => (
                    <tr key={subject.id} className="hover:bg-canvas">
                      <td className="px-4 py-3 font-mono text-xs font-medium text-ink-strong">
                        <Link
                          to={`/groups/${group.slug}/subjects/${encodeURIComponent(subject.subject_code)}`}
                          className="text-primary hover:underline"
                        >
                          {subject.subject_code}
                        </Link>
                      </td>
                      <td className="px-4 py-3 font-medium text-ink-strong">
                        <Link
                          to={`/groups/${group.slug}/subjects/${encodeURIComponent(subject.subject_code)}`}
                          className="hover:text-primary hover:underline"
                        >
                          {subject.name}
                        </Link>
                      </td>
                      <td className="px-4 py-3 tabular-nums text-ink-muted">
                        {formatDate(subject.mapped_at)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      ) : null}

      {!isStudent && activeTab === "roster" ? (
        <section
          role="tabpanel"
          id="panel-roster"
          aria-labelledby="tab-roster"
          className="rounded-md border border-border-hairline bg-surface"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
            <h2 className="text-base font-semibold text-ink-strong">
              Student placements
            </h2>

            {canManage ? (
              <button
                type="button"
                disabled={group.lifecycle_state !== "OPEN"}
                onClick={() => setPlacementModal({ kind: "place" })}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
              >
                <Plus className="h-4 w-4" aria-hidden="true" />
                <span>Place student</span>
              </button>
            ) : null}
          </div>

          {rosterQuery.isPending ? (
            <p className="p-6 text-sm text-ink-muted">Loading roster...</p>
          ) : rosterQuery.error ? (
            <div className="p-4">
              <AlertBanner
                variant="error"
                message={
                  rosterQuery.error instanceof ApiRequestError
                    ? rosterQuery.error.message
                    : "Unable to load roster."
                }
              />
            </div>
          ) : members.length === 0 ? (
            <p className="p-6 text-sm text-ink-muted">
              No student placements recorded in this group.
            </p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-separate border-spacing-0 text-left text-sm">
                <thead className="bg-surface-muted text-xs font-medium text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-4 py-3">
                      Student
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Enrollment ID
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Started
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Ended
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Status
                    </th>
                    {canManage ? (
                      <th scope="col" className="px-4 py-3 text-right">
                        Actions
                      </th>
                    ) : null}
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {members.map((member) => (
                    <tr key={member.membership_id} className="hover:bg-canvas">
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap items-center gap-2">
                          <Link
                            to={`/persons/${member.student_id}`}
                            className="font-medium text-primary hover:underline"
                          >
                            {member.name}
                          </Link>
                          {member.origin_intake ? (
                            <span className="inline-flex items-center rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium text-ink-body">
                              From {member.origin_intake}
                            </span>
                          ) : null}
                          {member.sub_batch ? (
                            <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-tint px-2 py-0.5 text-xs font-medium text-primary-hover">
                              Sub-batch: {member.sub_batch.name}
                            </span>
                          ) : null}
                        </div>
                        <p className="text-xs text-ink-muted">{member.email}</p>
                      </td>
                      <td className="px-4 py-3 font-mono text-xs text-ink-strong">
                        {member.enrollment_number}
                      </td>
                      <td className="px-4 py-3 tabular-nums text-ink-body">
                        {formatDate(member.started_at)}
                      </td>
                      <td className="px-4 py-3 tabular-nums text-ink-muted">
                        {formatDate(member.ended_at)}
                      </td>
                      <td className="px-4 py-3">
                        <span
                          className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${
                            member.is_active
                              ? "border-status-green-border bg-status-green-soft text-status-green-text"
                              : "border-status-slate-border bg-status-slate-soft text-status-slate-text"
                          }`}
                        >
                          {member.is_active ? "Current" : "Historical"}
                        </span>
                      </td>
                      {canManage ? (
                        <td className="px-4 py-3 text-right">
                          {member.is_active ? (
                            <div className="inline-flex flex-wrap justify-end gap-1.5">
                              <button
                                type="button"
                                onClick={() =>
                                  setPlacementModal({
                                    kind: "progression",
                                    member,
                                  })
                                }
                                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                              >
                                Progression
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  setPlacementModal({
                                    kind: "correction",
                                    member,
                                  })
                                }
                                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                              >
                                Correction
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  setPlacementModal({
                                    kind: "conclude",
                                    member,
                                  })
                                }
                                className="inline-flex h-8 items-center rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft"
                              >
                                Conclude
                              </button>
                            </div>
                          ) : (
                            <span className="text-xs text-ink-muted">—</span>
                          )}
                        </td>
                      ) : null}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      ) : null}

      {!isStudent && activeTab === "attendance" ? (
        <section
          role="tabpanel"
          id="panel-attendance"
          aria-labelledby="tab-attendance"
        >
          <CohortAttendanceTab
            slug={slug}
            subjects={group.subjects}
            subBatches={subBatches}
          />
        </section>
      ) : null}

      {activeTab === "sub-batches" ? (
        <SubBatchesPanel
          slug={slug}
          canManage={canManage}
          subBatches={subBatches}
          isPending={subBatchesQuery.isPending}
          error={subBatchesQuery.error}
          members={members}
          onChanged={refreshGroup}
        />
      ) : null}

      {activeTab === "instructors" ? (
        <section
          role="tabpanel"
          id="panel-instructors"
          aria-labelledby="tab-instructors"
          className="rounded-md border border-border-hairline bg-surface"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
            <h2 className="text-base font-semibold text-ink-strong">
              Allocated guest instructors
            </h2>

            {canManage ? (
              <button
                type="button"
                onClick={() => setAssignModalOpen(true)}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
              >
                <UserPlus className="h-4 w-4" aria-hidden="true" />
                <span>Assign guest instructor</span>
              </button>
            ) : null}
          </div>

          {group.instructors.length === 0 ? (
            <p className="p-6 text-sm text-ink-muted">
              No guest instructors explicitly allocated to this cohort.
            </p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-separate border-spacing-0 text-left text-sm">
                <thead className="bg-surface-muted text-xs font-medium text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-4 py-3">
                      Instructor
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Employee ID
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Allocated on
                    </th>
                    {canManage ? (
                      <th scope="col" className="px-4 py-3 text-right">
                        Actions
                      </th>
                    ) : null}
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {group.instructors.map((inst) => (
                    <tr key={inst.id} className="hover:bg-canvas">
                      <td className="px-4 py-3">
                        <Link
                          to={`/persons/${inst.id}`}
                          className="font-medium text-primary hover:underline"
                        >
                          {inst.name}
                        </Link>
                        <p className="text-xs text-ink-muted">{inst.email}</p>
                      </td>
                      <td className="px-4 py-3 font-mono text-xs text-ink-strong">
                        {inst.employee_id ?? "—"}
                      </td>
                      <td className="px-4 py-3 tabular-nums text-ink-muted">
                        {formatDate(inst.allocated_at)}
                      </td>
                      {canManage ? (
                        <td className="px-4 py-3 text-right">
                          <button
                            type="button"
                            disabled={revokingId === inst.id}
                            aria-label={`Revoke ${inst.name}`}
                            onClick={() => {
                              handleRevokeInstructor(inst.id, inst.name);
                            }}
                            className="inline-flex h-8 items-center rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
                          >
                            Revoke
                          </button>
                        </td>
                      ) : null}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      ) : null}

      {lifecycleAction ? (
        <EditGroupLifecycleDialog
          group={group}
          businessToday={businessToday}
          initialAction={lifecycleAction}
          idPrefix="detail-edit-group"
          onClose={() => setLifecycleAction(null)}
          onSuccess={() => refreshGroup()}
        />
      ) : null}

      {placementModal ? (
        <PlacementDialog
          state={placementModal}
          group={group}
          onClose={() => setPlacementModal(null)}
          onSuccess={refreshGroup}
        />
      ) : null}

      {assignModalOpen ? (
        <AssignGuestInstructorDialog
          group={group}
          existingIds={allocatedIds}
          onClose={() => setAssignModalOpen(false)}
          onSuccess={refreshGroup}
        />
      ) : null}
    </div>
  );
}
