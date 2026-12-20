import { useQuery } from "@tanstack/react-query";
import { ArrowRight } from "lucide-react";
import { useEffect } from "react";
import { Link, useParams } from "react-router-dom";
import { formatIsoDate, formatTimestamp } from "@/lib/date";
import { formatEnumLabel, formatRole } from "@/lib/format";
import { useBreadcrumbStore } from "@/stores/useBreadcrumbStore";
import {
  apiClient,
  type PersonDashboard,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { AlertBanner } from "../components/AlertBanner";

function getInitials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  const first = parts[0];
  const last = parts[parts.length - 1];
  if (!first) {
    return "?";
  }
  if (parts.length === 1 || !last) {
    return first.slice(0, 2).toUpperCase();
  }
  return `${first[0] ?? ""}${last[0] ?? ""}`.toUpperCase();
}

function StatusBadge({ status }: { status: string }) {
  const isActive = status === "ACTIVE" || status === "OPEN";
  const classes = isActive
    ? "border-status-green-border bg-status-green-soft text-status-green-text"
    : "border-status-red-border bg-status-red-soft text-status-red-text";
  return (
    <span
      className={`inline-flex shrink-0 items-center whitespace-nowrap rounded-xs border px-2 py-0.5 text-xs font-medium ${classes}`}
    >
      {formatEnumLabel(status)}
    </span>
  );
}

function MembershipBadge({ isActive }: { isActive: boolean | null }) {
  if (isActive === null) {
    return (
      <span className="inline-flex shrink-0 items-center whitespace-nowrap rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong">
        Allocated instructor
      </span>
    );
  }
  return (
    <span
      className={`inline-flex shrink-0 items-center whitespace-nowrap rounded-xs border px-2 py-0.5 text-xs font-medium ${
        isActive
          ? "border-status-green-border bg-status-green-soft text-status-green-text"
          : "border-status-slate-border bg-status-slate-soft text-status-slate-text"
      }`}
    >
      {isActive ? "Active" : "Ended"}
    </span>
  );
}

/** Clean, non-duplicated read-only Person dashboard uniform across all 5 roles. */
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

  useEffect(() => {
    if (!id || !data?.name) return;
    const path = `/persons/${id}`;
    useBreadcrumbStore.getState().setLabel(path, data.name);
    return () => useBreadcrumbStore.getState().clearLabel(path);
  }, [data?.name, id]);

  if (isPending) {
    return (
      <section
        className="mx-auto max-w-4xl space-y-6"
        aria-busy="true"
        aria-label="Loading profile"
      >
        <div className="h-24 rounded-md border border-border-hairline bg-surface animate-pulse motion-reduce:animate-none" />
        <div className="h-28 rounded-md border border-border-hairline bg-surface animate-pulse motion-reduce:animate-none" />
      </section>
    );
  }

  if (error || !data) {
    return (
      <div className="mx-auto max-w-4xl space-y-4">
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
              className="btn-tactile inline-flex h-9 items-center rounded-sm border border-border-hairline bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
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
  const initials = getInitials(data.name);

  return (
    <div className="mx-auto max-w-4xl space-y-6">
      <header className="space-y-4 border-b border-border-hairline pb-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex min-w-0 items-center gap-3.5">
            <div
              aria-hidden="true"
              className="inline-flex h-12 w-12 shrink-0 items-center justify-center rounded-pill border border-border-hairline bg-surface-tint text-sm font-semibold tracking-tight text-primary"
            >
              {initials}
            </div>
            <div className="min-w-0 space-y-0.5">
              <div className="flex flex-wrap items-center gap-2.5">
                <h1 className="page-title text-2xl sm:text-3xl">{data.name}</h1>
                <StatusBadge status={data.account_status} />
              </div>
              <p className="text-sm text-ink-muted [overflow-wrap:anywhere]">
                {data.email}
              </p>
            </div>
          </div>

          <ul className="flex flex-wrap gap-1.5" aria-label="Granted roles">
            {data.roles.map((role) => (
              <li
                key={role}
                className="inline-flex shrink-0 items-center whitespace-nowrap rounded-xs border border-border-hairline bg-surface px-2.5 py-0.5 text-xs font-medium text-ink-strong"
              >
                {formatRole(role)}
              </li>
            ))}
          </ul>
        </div>

        {data.enrollment_number || data.employee_id || data.phone ? (
          <dl className="flex flex-wrap gap-x-8 gap-y-2 pt-1 text-sm">
            {data.enrollment_number ? (
              <div>
                <dt className="text-xs text-ink-muted">Enrollment number</dt>
                <dd className="mono-id mt-0.5 text-ink-strong">
                  {data.enrollment_number}
                </dd>
              </div>
            ) : null}
            {data.employee_id ? (
              <div>
                <dt className="text-xs text-ink-muted">Employee ID</dt>
                <dd className="mono-id mt-0.5 text-ink-strong">
                  {data.employee_id}
                </dd>
              </div>
            ) : null}
            {data.phone ? (
              <div>
                <dt className="text-xs text-ink-muted">Phone</dt>
                <dd className="mono-id mt-0.5 tabular-nums text-ink-strong">
                  {data.phone}
                </dd>
              </div>
            ) : null}
          </dl>
        ) : null}
      </header>

      <section
        aria-labelledby="academic-groups-heading"
        className="space-y-2.5"
      >
        <div className="flex items-center justify-between gap-2">
          <h2
            id="academic-groups-heading"
            className="text-base font-semibold text-ink-strong"
          >
            Academic groups
          </h2>
          <span className="text-xs text-ink-muted tabular-nums">
            {data.academic_group_count}
          </span>
        </div>
        <div className="card-surface overflow-hidden">
          {data.academic_groups.length === 0 ? (
            <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-4">
              <p className="text-sm text-ink-muted">
                No academic group memberships.
              </p>
              <Link
                to="/groups"
                className="inline-flex items-center gap-1 text-xs font-medium text-ink-muted hover:text-ink-strong"
              >
                <span>Browse groups</span>
                <ArrowRight className="h-3 w-3 shrink-0" aria-hidden="true" />
              </Link>
            </div>
          ) : (
            <ul className="divide-y divide-border-hairline">
              {data.academic_groups.map((group) => (
                <li
                  key={group.id}
                  className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
                >
                  <div className="min-w-0 space-y-0.5">
                    <Link
                      to={`/groups/${encodeURIComponent(group.anchor_id)}`}
                      className="text-sm font-medium text-primary hover:underline"
                    >
                      {group.label}
                    </Link>
                    <p className="mono-id text-xs text-ink-muted">
                      {group.anchor_id}
                    </p>
                    {group.membership_is_active !== null &&
                    (group.membership_started_at ||
                      group.membership_ended_at) ? (
                      <p className="text-xs tabular-nums text-ink-muted">
                        {group.membership_is_active
                          ? group.membership_ended_at
                            ? `${formatIsoDate(group.membership_started_at)} – ${formatIsoDate(group.membership_ended_at)}`
                            : `Started ${formatIsoDate(group.membership_started_at)}`
                          : `${formatIsoDate(group.membership_started_at)} – ${formatIsoDate(group.membership_ended_at)}`}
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

      <section aria-labelledby="special-groups-heading" className="space-y-2.5">
        <div className="flex items-center justify-between gap-2">
          <h2
            id="special-groups-heading"
            className="text-base font-semibold text-ink-strong"
          >
            Special groups
          </h2>
          <span className="text-xs text-ink-muted tabular-nums">
            {data.special_group_count}
          </span>
        </div>
        <div className="card-surface overflow-hidden">
          {data.special_groups.length === 0 ? (
            <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-4">
              <p className="text-sm text-ink-muted">
                No special group memberships.
              </p>
              <Link
                to="/special-groups"
                className="inline-flex items-center gap-1 text-xs font-medium text-ink-muted hover:text-ink-strong"
              >
                <span>Browse special groups</span>
                <ArrowRight className="h-3 w-3 shrink-0" aria-hidden="true" />
              </Link>
            </div>
          ) : (
            <ul className="divide-y divide-border-hairline">
              {data.special_groups.map((group) => (
                <li
                  key={group.id}
                  className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
                >
                  <div className="min-w-0 space-y-0.5">
                    <Link
                      to={`/special-groups/${encodeURIComponent(group.anchor_id)}`}
                      className="text-sm font-medium text-primary hover:underline"
                    >
                      {group.name}
                    </Link>
                    <p className="mono-id text-xs text-ink-muted">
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
          className="space-y-2.5"
        >
          <h2
            id="session-activity-heading"
            className="text-base font-semibold text-ink-strong"
          >
            Sign-in activity
          </h2>
          <div className="card-surface overflow-hidden">
            {(data.session_activity ?? []).length === 0 ? (
              <p className="px-4 py-4 text-sm text-ink-muted">
                No recent sign-ins recorded.
              </p>
            ) : (
              <ul className="divide-y divide-border-hairline">
                {(data.session_activity ?? []).map((item) => (
                  <li
                    key={`${item.created_at}-${item.last_seen_at}`}
                    className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <p className="text-sm font-medium text-ink-strong">
                        Signed in {formatTimestamp(item.created_at)}
                      </p>
                      <p className="text-xs text-ink-muted tabular-nums">
                        Last active {formatTimestamp(item.last_seen_at)}
                      </p>
                    </div>
                    <span className="inline-flex shrink-0 items-center whitespace-nowrap rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong">
                      {item.is_current ? "Current session" : "Ended"}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </section>
      ) : null}
    </div>
  );
}
