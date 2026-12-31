import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { Plus, Search } from "lucide-react";
import { useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import type { WorkspaceSummaryResponse } from "@/api/client";
import {
  ApiRequestError,
  apiClient,
  type GroupLifecycleFilter,
  type SpecialGroup,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { canManageAcademic } from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import { LifecycleBadge } from "@/components/LifecycleBadge";
import { CreateSpecialGroupDialog } from "@/features/special-groups/CreateSpecialGroupDialog";
import { SpecialGroupDetailView } from "@/features/special-groups/SpecialGroupDetailView";
import { queryKeys } from "@/lib/queryKeys";

/** Special groups directory and detail workspace supporting membership and instructor allocations. */
export function SpecialGroupsPage() {
  const { slug } = useParams<{ slug?: string }>();
  const { person } = useAuth();
  const queryClient = useQueryClient();

  const [searchParams, setSearchParams] = useSearchParams();
  const searchQuery = searchParams.get("q") ?? "";
  const rawLifecycle = searchParams.get("lifecycle");
  const lifecycle: GroupLifecycleFilter =
    rawLifecycle === "OPEN" ||
    rawLifecycle === "NOT_STARTED" ||
    rawLifecycle === "CLOSED"
      ? rawLifecycle
      : "ALL";
  const setSearchQuery = (val: string) => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (val) next.set("q", val);
        else next.delete("q");
        return next;
      },
      { replace: true },
    );
  };
  const setLifecycle = (val: GroupLifecycleFilter) => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (val !== "ALL") next.set("lifecycle", val);
        else next.delete("lifecycle");
        return next;
      },
      { replace: true },
    );
  };
  const [createOpen, setCreateOpen] = useState(false);

  const canManage = person ? canManageAcademic(person.active_role) : false;
  const trimmedSearch = searchQuery.trim();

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

  const listQuery = useQuery({
    queryKey: queryKeys.specialGroupsList(lifecycle, trimmedSearch),
    enabled: !slug,
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }): Promise<SpecialGroup[]> => {
      const res = await apiClient.GET("/api/v1/special-groups", {
        params: {
          query: {
            ...(lifecycle !== "ALL" ? { lifecycle } : {}),
            ...(trimmedSearch ? { q: trimmedSearch } : {}),
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load special groups.",
        );
      }
      return res.data.items;
    },
  });

  if (slug) {
    return (
      <SpecialGroupDetailView
        slug={slug}
        canManage={canManage}
        businessToday={businessToday}
      />
    );
  }

  const groups = listQuery.data ?? [];

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <h1 className="page-title text-2xl sm:text-3xl">Special groups</h1>

        {canManage ? (
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => setCreateOpen(true)}
              className="inline-flex h-9 items-center gap-2 rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover"
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              <span>Create special group</span>
            </button>
          </div>
        ) : null}
      </header>

      <section
        aria-label="Filter special groups"
        className="flex flex-col gap-4 rounded-md border border-border-hairline bg-surface p-4 sm:flex-row sm:items-end"
      >
        <div className="flex-1 space-y-1.5">
          <label
            htmlFor="special-groups-search"
            className="block text-sm font-medium text-ink-strong"
          >
            Search special groups
          </label>
          <div className="relative">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
              aria-hidden="true"
            />
            <input
              id="special-groups-search"
              type="search"
              value={searchQuery}
              onChange={(event) => setSearchQuery(event.target.value)}
              placeholder="Search name or description"
              className="h-9 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted"
            />
          </div>
        </div>

        <div className="w-full space-y-1.5 sm:w-48">
          <label
            htmlFor="special-groups-lifecycle"
            className="block text-sm font-medium text-ink-strong"
          >
            Lifecycle
          </label>
          <select
            id="special-groups-lifecycle"
            value={lifecycle}
            onChange={(event) => {
              const value = event.target.value;
              if (
                value === "ALL" ||
                value === "OPEN" ||
                value === "NOT_STARTED" ||
                value === "CLOSED"
              ) {
                setLifecycle(value);
              }
            }}
            className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
          >
            <option value="ALL">All</option>
            <option value="OPEN">Open</option>
            <option value="NOT_STARTED">Not started</option>
            <option value="CLOSED">Closed</option>
          </select>
        </div>
      </section>

      {listQuery.error ? (
        <AlertBanner
          variant="error"
          message={
            listQuery.error instanceof ApiRequestError
              ? listQuery.error.message
              : "Unable to load special groups."
          }
        />
      ) : null}

      <section
        aria-label="Special groups list"
        className="rounded-md border border-border-hairline bg-surface"
      >
        {listQuery.isPending ? (
          <div className="space-y-3 p-4" aria-busy="true">
            <div className="h-6 w-1/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          </div>
        ) : groups.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">
            No special groups available for the selected filters.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-separate border-spacing-0 text-left text-sm">
              <thead className="bg-surface-muted text-xs font-medium text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-4 py-3">
                    Special group
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Effective window
                  </th>
                  <th scope="col" className="px-4 py-3">
                    Lifecycle
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {groups.map((sg) => (
                  <tr key={sg.id} className="hover:bg-canvas">
                    <td className="px-4 py-3">
                      <Link
                        to={`/special-groups/${sg.slug}`}
                        className="font-medium text-primary hover:underline"
                      >
                        {sg.name}
                      </Link>
                      {sg.description ? (
                        <p className="text-xs text-ink-muted">
                          {sg.description}
                        </p>
                      ) : null}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 tabular-nums text-ink-body">
                      {sg.effective_from} – {sg.effective_to ?? "Ongoing"}
                    </td>
                    <td className="px-4 py-3">
                      <LifecycleBadge state={sg.lifecycle_state} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {createOpen ? (
        <CreateSpecialGroupDialog
          businessToday={businessToday}
          onClose={() => setCreateOpen(false)}
          onSuccess={async () => {
            await Promise.all([
              queryClient.invalidateQueries({ queryKey: ["special-groups"] }),
              queryClient.invalidateQueries({
                queryKey: ["workspace-summary"],
              }),
            ]);
          }}
        />
      ) : null}
    </div>
  );
}
