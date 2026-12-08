import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";
import {
  apiClient,
  type PersonDashboard,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { AlertBanner } from "../components/AlertBanner";

function formatDate(iso: string | null | undefined): string {
  if (!iso) {
    return "—";
  }
  return iso.slice(0, 10);
}

function formatTimestamp(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return date.toLocaleString("en-US", {
    dateStyle: "medium",
    timeStyle: "short",
  });
}

function StatusBadge({ status }: { status: string }) {
  const isActive = status === "ACTIVE" || status === "OPEN";
  const classes = isActive
    ? "border-status-green-border bg-status-green-soft text-status-green-text"
    : "border-status-red-border bg-status-red-soft text-status-red-text";
  return (
    <span
      className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${classes}`}
    >
      {status}
    </span>
  );
}

function MembershipBadge({ isActive }: { isActive: boolean | null }) {
  if (isActive === null) {
    return (
      <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong">
        Allocated instructor
      </span>
    );
  }
  return (
    <span
      className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${
        isActive
          ? "border-status-green-border bg-status-green-soft text-status-green-text"
          : "border-status-slate-border bg-status-slate-soft text-status-slate-text"
      }`}
    >
      {isActive ? "Active" : "Ended"}
    </span>
  );
}

/** Uniform non-clickable read-only Person dashboard identical across all 5 roles. */
export function PersonDashboardPage() {
  const { id } = useParams<{ id: string }>();
  const { person: viewer } = useAuth();

  const { data, isPending, error } = useQuery({
    queryKey: ["person", "dashboard", id],
    enabled: Boolean(id),
    queryFn: async (): Promise<PersonDashboard> => {
      if (!id) {
        throw new Error("Person ID is required");
      }
      const res = await apiClient.GET("/api/v1/persons/{id}", {
        params: { path: { id } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Person record could not be loaded.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  if (isPending) {
    return (
      <section
        className="space-y-6"
        aria-busy="true"
        aria-label="Loading profile"
      >
        <div className="h-28 rounded-md border border-border-hairline bg-surface p-6 animate-pulse" />
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="h-24 rounded-md border border-border-hairline bg-surface animate-pulse" />
          <div className="h-24 rounded-md border border-border-hairline bg-surface animate-pulse" />
        </div>
      </section>
    );
  }

  if (error || !data) {
    return (
      <div className="space-y-4">
        <AlertBanner
          variant="error"
          message={
            error instanceof Error
              ? error.message
              : "Person record could not be found."
          }
          action={
            <Link
              to="/people"
              className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              Back to people directory
            </Link>
          }
        />
      </div>
    );
  }

  const showSessionActivity =
    viewer?.id === data.id && Array.isArray(data.session_activity);

  return (
    <div className="space-y-6">
      <section className="rounded-md border border-border-hairline bg-surface p-6 space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <div className="flex flex-wrap items-center gap-3">
              <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
                {data.name}
              </h1>
              <StatusBadge status={data.account_status} />
            </div>
            <p className="text-sm text-ink-muted">{data.email}</p>
          </div>

          <ul className="flex flex-wrap gap-1.5" aria-label="Granted roles">
            {data.roles.map((role) => (
              <li
                key={role}
                className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2.5 py-0.5 text-xs font-medium text-ink-strong"
              >
                {role}
              </li>
            ))}
          </ul>
        </div>

        {data.enrollment_number || data.employee_id || data.phone ? (
          <dl className="grid grid-cols-1 gap-4 border-t border-border-hairline pt-4 sm:grid-cols-3">
            {data.enrollment_number ? (
              <div>
                <dt className="text-xs font-medium text-ink-muted">
                  Enrollment number
                </dt>
                <dd className="mt-1 font-mono text-sm text-ink-strong">
                  {data.enrollment_number}
                </dd>
              </div>
            ) : null}
            {data.employee_id ? (
              <div>
                <dt className="text-xs font-medium text-ink-muted">
                  Employee ID
                </dt>
                <dd className="mt-1 font-mono text-sm text-ink-strong">
                  {data.employee_id}
                </dd>
              </div>
            ) : null}
            {data.phone ? (
              <div>
                <dt className="text-xs font-medium text-ink-muted">Phone</dt>
                <dd className="mt-1 font-mono text-sm tabular-nums text-ink-strong">
                  {data.phone}
                </dd>
              </div>
            ) : null}
          </dl>
        ) : null}
      </section>

      <section
        aria-label="Group summary"
        className="grid grid-cols-1 gap-4 sm:grid-cols-2"
      >
        <div className="rounded-md border border-border-hairline bg-canvas-well p-5">
          <p className="text-xs font-medium uppercase tracking-[0.06em] text-ink-muted">
            Academic groups
          </p>
          <p className="mt-1 text-2xl font-semibold tabular-nums text-ink-strong">
            {data.academic_group_count}
          </p>
        </div>
        <div className="rounded-md border border-border-hairline bg-canvas-well p-5">
          <p className="text-xs font-medium uppercase tracking-[0.06em] text-ink-muted">
            Special groups
          </p>
          <p className="mt-1 text-2xl font-semibold tabular-nums text-ink-strong">
            {data.special_group_count}
          </p>
        </div>
      </section>

      <section aria-labelledby="academic-groups-heading" className="space-y-3">
        <h2
          id="academic-groups-heading"
          className="text-lg font-semibold text-ink-strong"
        >
          Academic groups
        </h2>
        <div className="rounded-md border border-border-hairline bg-surface">
          {data.academic_groups.length === 0 ? (
            <p className="px-5 py-4 text-sm text-ink-muted">
              No academic group memberships.
            </p>
          ) : (
            <ul className="divide-y divide-border-hairline">
              {data.academic_groups.map((group) => (
                <li
                  key={group.id}
                  className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5"
                >
                  <div className="min-w-0 space-y-0.5">
                    <p className="text-sm font-medium text-ink-strong">
                      {group.label}
                    </p>
                    <p className="font-mono text-xs text-ink-muted">
                      {group.anchor_id}
                    </p>
                    {group.membership_is_active !== null &&
                    (group.membership_started_at ||
                      group.membership_ended_at) ? (
                      <p className="text-xs tabular-nums text-ink-muted">
                        {group.membership_is_active
                          ? group.membership_ended_at
                            ? `${formatDate(group.membership_started_at)} – ${formatDate(group.membership_ended_at)}`
                            : `Started ${formatDate(group.membership_started_at)}`
                          : `${formatDate(group.membership_started_at)} – ${formatDate(group.membership_ended_at)}`}
                      </p>
                    ) : null}
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <MembershipBadge isActive={group.membership_is_active} />
                    <StatusBadge status={group.lifecycle_state} />
                  </div>
                </li>
              ))}
            </ul>
          )}
        </div>
      </section>

      <section aria-labelledby="special-groups-heading" className="space-y-3">
        <h2
          id="special-groups-heading"
          className="text-lg font-semibold text-ink-strong"
        >
          Special groups
        </h2>
        <div className="rounded-md border border-border-hairline bg-surface">
          {data.special_groups.length === 0 ? (
            <p className="px-5 py-4 text-sm text-ink-muted">
              No special group memberships.
            </p>
          ) : (
            <ul className="divide-y divide-border-hairline">
              {data.special_groups.map((group) => (
                <li
                  key={group.id}
                  className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5"
                >
                  <div className="min-w-0 space-y-0.5">
                    <p className="text-sm font-medium text-ink-strong">
                      {group.name}
                    </p>
                    <p className="font-mono text-xs text-ink-muted">
                      {group.anchor_id}
                    </p>
                  </div>
                  <StatusBadge status={group.lifecycle_state} />
                </li>
              ))}
            </ul>
          )}
        </div>
      </section>

      {showSessionActivity ? (
        <section
          aria-labelledby="session-activity-heading"
          className="space-y-3"
        >
          <h2
            id="session-activity-heading"
            className="text-lg font-semibold text-ink-strong"
          >
            Session activity
          </h2>
          <div className="rounded-md border border-border-hairline bg-surface">
            {(data.session_activity ?? []).length === 0 ? (
              <p className="px-5 py-4 text-sm text-ink-muted">
                No recent sessions recorded.
              </p>
            ) : (
              <ul className="divide-y divide-border-hairline">
                {(data.session_activity ?? []).map((item) => {
                  const statusLabel = item.revoked_at
                    ? "Ended"
                    : item.is_current
                      ? "Current session"
                      : "Active";
                  return (
                    <li
                      key={item.id}
                      className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5"
                    >
                      <div className="space-y-0.5">
                        <p className="text-sm font-medium text-ink-strong">
                          {item.active_role}
                        </p>
                        <p className="text-xs tabular-nums text-ink-muted">
                          Started {formatTimestamp(item.created_at)} · Last
                          active {formatTimestamp(item.last_seen_at)}
                        </p>
                      </div>
                      <span
                        className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${
                          item.is_current && !item.revoked_at
                            ? "border-status-green-border bg-status-green-soft text-status-green-text"
                            : "border-status-slate-border bg-status-slate-soft text-status-slate-text"
                        }`}
                      >
                        {statusLabel}
                      </span>
                    </li>
                  );
                })}
              </ul>
            )}
          </div>
        </section>
      ) : null}
    </div>
  );
}
