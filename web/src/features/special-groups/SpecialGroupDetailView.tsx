import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, ArrowRightLeft, Plus, UserPlus } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type SpecialGroupDetail,
  type TeachingSessionSummary,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { canStartSession } from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import { LifecycleBadge } from "@/components/LifecycleBadge";
import { SessionTimeline } from "@/components/SessionTimeline";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { CloseSpecialGroupDialog } from "@/features/special-groups/CloseSpecialGroupDialog";
import { EditSpecialGroupDialog } from "@/features/special-groups/EditSpecialGroupDialog";
import { SpecialGroupAssignDialog } from "@/features/special-groups/SpecialGroupAssignDialog";
import { formatIsoDate } from "@/lib/date";
import { useBreadcrumbStore } from "@/stores/useBreadcrumbStore";

/** Detail workspace for a single special group with sessions, members, and allocated instructors. */
export function SpecialGroupDetailView({
  slug,
  canManage,
  businessToday,
}: {
  slug: string;
  canManage: boolean;
  businessToday?: string | undefined;
}) {
  const { person } = useAuth();
  const queryClient = useQueryClient();
  const [closeOpen, setCloseOpen] = useState(false);
  const [editState, setEditState] = useState<{ reopen: boolean } | null>(null);
  const [assignMode, setAssignMode] = useState<
    "members" | "instructors" | null
  >(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [confirmAction, setConfirmAction] = useState<
    | { kind: "remove-member"; personId: string; name: string }
    | { kind: "revoke-instructor"; instructorId: string; name: string }
    | null
  >(null);

  const detailQuery = useQuery({
    queryKey: ["special-group", slug],
    queryFn: async ({ signal }): Promise<SpecialGroupDetail> => {
      const res = await apiClient.GET("/api/v1/special-groups/{slug}", {
        params: { path: { slug } },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load special group.",
        );
      }
      return res.data;
    },
  });

  const groupId = detailQuery.data?.id;
  const setBreadcrumbLabel = useBreadcrumbStore((state) => state.setLabel);

  useEffect(() => {
    if (slug && detailQuery.data?.name) {
      setBreadcrumbLabel(slug, detailQuery.data.name);
    }
  }, [detailQuery.data?.name, setBreadcrumbLabel, slug]);

  const sessionsQuery = useQuery({
    queryKey: ["sessions", "special-group", groupId],
    enabled: Boolean(groupId),
    queryFn: async ({
      signal,
    }): Promise<{
      items: TeachingSessionSummary[];
      totalCount: number;
    }> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: {
          query: {
            ...(groupId ? { special_group_id: groupId } : {}),
            limit: 200,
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
      return {
        items: res.data.items,
        totalCount: res.data.total_count ?? res.data.items.length,
      };
    },
  });

  const refreshDetail = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["special-group", slug] }),
      queryClient.invalidateQueries({ queryKey: ["special-groups"] }),
      queryClient.invalidateQueries({ queryKey: ["workspace-summary"] }),
    ]);
  };

  const removeMemberMutation = useMutation({
    mutationFn: async ({
      personId,
      name,
    }: {
      personId: string;
      name: string;
    }) => {
      const res = await apiClient.DELETE(
        "/api/v1/special-groups/{slug}/members/{personId}",
        {
          params: { path: { slug, personId } },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to remove member.",
        );
      }
      return name;
    },
    onSuccess: async (name) => {
      toast.success(`Removed ${name}.`);
      await refreshDetail();
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to remove member.",
      );
    },
  });

  const revokeInstructorMutation = useMutation({
    mutationFn: async ({
      instructorId,
      name,
    }: {
      instructorId: string;
      name: string;
    }) => {
      const res = await apiClient.DELETE(
        "/api/v1/special-groups/{slug}/instructors/{instructorId}",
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
      await refreshDetail();
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to revoke instructor.",
      );
    },
  });

  const busyId = removeMemberMutation.isPending
    ? (removeMemberMutation.variables?.personId ?? null)
    : revokeInstructorMutation.isPending
      ? (revokeInstructorMutation.variables?.instructorId ?? null)
      : null;

  const handleRemoveMember = (personId: string, name: string) => {
    setActionError(null);
    removeMemberMutation.mutate({ personId, name });
  };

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
        message={
          detailQuery.error instanceof ApiRequestError
            ? detailQuery.error.message
            : "Unable to load special group."
        }
        action={
          <Link
            to="/special-groups"
            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
          >
            Back to Special Groups
          </Link>
        }
      />
    );
  }

  const group = detailQuery.data;

  return (
    <div className="space-y-6">
      <div>
        <Link
          to="/special-groups"
          className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to Special Groups</span>
        </Link>
      </div>

      <header className="flex flex-wrap items-start justify-between gap-4 border-b border-border-hairline pb-4">
        <div className="space-y-1.5">
          <h1 className="page-title text-2xl sm:text-3xl">{group.name}</h1>
          {group.description ? (
            <p className="text-sm text-ink-body">{group.description}</p>
          ) : null}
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

        {canManage ? (
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => setEditState({ reopen: false })}
              className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              Edit group
            </button>
            {group.lifecycle_state === "CLOSED" ? (
              <button
                type="button"
                onClick={() => setEditState({ reopen: true })}
                className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                Reopen group
              </button>
            ) : (
              <button
                type="button"
                onClick={() => setCloseOpen(true)}
                className="inline-flex h-9 items-center rounded-sm border border-status-red-border bg-surface px-3 text-sm font-medium text-status-red-text hover:bg-status-red-soft"
              >
                Close group
              </button>
            )}
          </div>
        ) : null}
      </header>

      {actionError ? (
        <AlertBanner variant="error" message={actionError} />
      ) : null}

      <section
        aria-label="Special group teaching sessions"
        className="rounded-md border border-border-hairline bg-surface"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
          <h2 className="text-base font-semibold text-ink-strong">
            Teaching sessions (
            {sessionsQuery.data?.totalCount ??
              sessionsQuery.data?.items.length ??
              0}
            )
          </h2>

          {person &&
          canStartSession(person.active_role) &&
          group.lifecycle_state === "OPEN" ? (
            <Link
              to={`/sessions/new?group_type=SPECIAL&group_id=${encodeURIComponent(group.id)}`}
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
              emptyMessage="No teaching sessions recorded for this special group."
              showOpenButton
            />
          </div>
        ) : null}
      </section>

      {person?.active_role !== "STUDENT" ? (
        <section
          aria-label="Special group members"
          className="rounded-md border border-border-hairline bg-surface"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
            <h2 className="text-base font-semibold text-ink-strong">
              Members ({group.members.length})
            </h2>

            {canManage ? (
              <div className="flex flex-wrap items-center gap-2">
                <Link
                  to={`/special-groups/${slug}/overhaul`}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                >
                  <ArrowRightLeft className="h-4 w-4" aria-hidden="true" />
                  <span>Bulk roster overhaul</span>
                </Link>
                <button
                  type="button"
                  onClick={() => setAssignMode("members")}
                  className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
                >
                  <Plus className="h-4 w-4" aria-hidden="true" />
                  <span>Add members</span>
                </button>
              </div>
            ) : null}
          </div>

          {group.members.length === 0 ? (
            <p className="p-6 text-sm text-ink-muted">
              No members assigned to this special group.
            </p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-separate border-spacing-0 text-left text-sm">
                <thead className="bg-surface-muted text-xs font-medium text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-4 py-3">
                      Member
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Institutional ID
                    </th>
                    <th scope="col" className="px-4 py-3">
                      Joined
                    </th>
                    {canManage ? (
                      <th scope="col" className="px-4 py-3 text-right">
                        Actions
                      </th>
                    ) : null}
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {group.members.map((member) => (
                    <tr key={member.person_id} className="hover:bg-canvas">
                      <td className="px-4 py-3">
                        <Link
                          to={`/persons/${member.person_id}`}
                          className="font-medium text-primary hover:underline"
                        >
                          {member.name}
                        </Link>
                        <p className="text-xs text-ink-muted">{member.email}</p>
                      </td>
                      <td className="px-4 py-3 font-mono text-xs text-ink-strong">
                        {member.enrollment_number ?? member.employee_id ?? "—"}
                      </td>
                      <td className="px-4 py-3 tabular-nums text-ink-muted">
                        {formatIsoDate(member.joined_at)}
                      </td>
                      {canManage ? (
                        <td className="px-4 py-3 text-right">
                          <button
                            type="button"
                            disabled={busyId === member.person_id}
                            aria-label={`Remove ${member.name}`}
                            onClick={() =>
                              setConfirmAction({
                                kind: "remove-member",
                                personId: member.person_id,
                                name: member.name,
                              })
                            }
                            className="inline-flex h-8 items-center rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
                          >
                            Remove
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

      <section
        aria-label="Special group instructors"
        className="rounded-md border border-border-hairline bg-surface"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
          <h2 className="text-base font-semibold text-ink-strong">
            Allocated instructors ({group.instructors.length})
          </h2>

          {canManage ? (
            <button
              type="button"
              onClick={() => setAssignMode("instructors")}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              <UserPlus className="h-4 w-4" aria-hidden="true" />
              <span>Assign instructor</span>
            </button>
          ) : null}
        </div>

        {group.instructors.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">
            No instructors allocated to this special group.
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
                    Allocated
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
                      {formatIsoDate(inst.allocated_at)}
                    </td>
                    {canManage ? (
                      <td className="px-4 py-3 text-right">
                        <button
                          type="button"
                          disabled={busyId === inst.id}
                          aria-label={`Revoke ${inst.name}`}
                          onClick={() =>
                            setConfirmAction({
                              kind: "revoke-instructor",
                              instructorId: inst.id,
                              name: inst.name,
                            })
                          }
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

      {closeOpen ? (
        <CloseSpecialGroupDialog
          group={group}
          businessToday={businessToday}
          onClose={() => setCloseOpen(false)}
          onSuccess={refreshDetail}
        />
      ) : null}

      {editState ? (
        <EditSpecialGroupDialog
          group={group}
          businessToday={businessToday}
          initialReopen={editState.reopen}
          onClose={() => setEditState(null)}
          onSuccess={refreshDetail}
        />
      ) : null}

      {assignMode ? (
        <SpecialGroupAssignDialog
          mode={assignMode}
          group={group}
          onClose={() => setAssignMode(null)}
          onSuccess={refreshDetail}
        />
      ) : null}

      <Dialog
        open={confirmAction !== null}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            setConfirmAction(null);
          }
        }}
      >
        <DialogContent
          showCloseButton={false}
          aria-label={
            confirmAction?.kind === "revoke-instructor"
              ? "Revoke instructor allocation"
              : "Remove special group member"
          }
          className="w-full sm:max-w-md rounded-md border border-border-hairline bg-surface p-5 text-ink-body shadow-popover"
        >
          <DialogTitle className="sr-only">
            {confirmAction?.kind === "revoke-instructor"
              ? "Revoke instructor allocation"
              : "Remove special group member"}
          </DialogTitle>
          <DialogDescription className="sr-only">
            Confirm this special group membership action
          </DialogDescription>
          {confirmAction ? (
            <div className="space-y-4">
              <div className="space-y-1">
                <h3 className="text-base font-semibold text-ink-strong">
                  {confirmAction.kind === "revoke-instructor"
                    ? "Revoke instructor allocation"
                    : "Remove member"}
                </h3>
                <p className="text-sm text-ink-muted">
                  {confirmAction.kind === "revoke-instructor"
                    ? `Revoke ${confirmAction.name}'s instructor allocation from ${group.name}?`
                    : `Remove ${confirmAction.name} from ${group.name}?`}
                </p>
              </div>
              <div className="flex items-center justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setConfirmAction(null)}
                  className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Cancel
                </button>
                <button
                  type="button"
                  onClick={() => {
                    const action = confirmAction;
                    setConfirmAction(null);
                    if (action.kind === "revoke-instructor") {
                      void handleRevokeInstructor(
                        action.instructorId,
                        action.name,
                      );
                    } else {
                      void handleRemoveMember(action.personId, action.name);
                    }
                  }}
                  className="inline-flex h-9 items-center rounded-sm border border-status-red-border bg-status-red-soft px-3 text-sm font-medium text-status-red-text hover:opacity-90"
                >
                  {confirmAction.kind === "revoke-instructor"
                    ? "Revoke"
                    : "Remove"}
                </button>
              </div>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}
