import {
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import {
  createColumnHelper,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { Plus, Search } from "lucide-react";
import {
  startTransition,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from "react";
import { Link, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AccountStatus,
  ApiRequestError,
  apiClient,
  type PeopleListResponse,
  type PersonSummary,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import {
  assignableRolesForActor,
  canManagePeople,
  canMutatePerson,
  canUnlinkGoogle,
} from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useHybridInfiniteScroll } from "@/hooks/useHybridInfiniteScroll";
import { formatAccountStatus, formatRole } from "@/lib/format";
import { queryKeys } from "@/lib/queryKeys";
import { CreatePersonDialog } from "./CreatePersonDialog";
import { DeactivatePersonDialog } from "./DeactivatePersonDialog";
import { EditPersonDialog } from "./EditPersonDialog";
import { ManageRolesDialog } from "./ManageRolesDialog";

const PEOPLE_PAGE_SIZE = 50;

type StatusFilter = "ALL" | AccountStatus;

const tableConfigFeatures = tableFeatures({});
const columnHelper = createColumnHelper<
  typeof tableConfigFeatures,
  PersonSummary
>();

const EMPTY_PEOPLE: PersonSummary[] = [];

/** Unified institutional people directory with role-gated governance actions. */
export function PeoplePage() {
  const { person: actor, refreshPerson } = useAuth();
  const queryClient = useQueryClient();

  const [searchParams, setSearchParams] = useSearchParams();
  const searchQuery = searchParams.get("q") ?? "";
  const rawStatus = searchParams.get("status");
  const statusFilter: StatusFilter =
    rawStatus === "ACTIVE" || rawStatus === "DEACTIVATED" ? rawStatus : "ALL";

  const updateParams = (
    updater: (next: URLSearchParams) => void,
    resetOffset = true,
  ) => {
    startTransition(() => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          updater(next);
          if (resetOffset) {
            next.delete("offset");
          }
          return next;
        },
        { replace: true },
      );
    });
  };

  const setSearchQuery = (val: string) =>
    updateParams((next) => {
      if (val) next.set("q", val);
      else next.delete("q");
    });
  const setStatusFilter = (val: StatusFilter) =>
    updateParams((next) => {
      if (val !== "ALL") next.set("status", val);
      else next.delete("status");
    });

  const [createOpen, setCreateOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<PersonSummary | null>(null);
  const [rolesTargetSnapshot, setRolesTargetSnapshot] =
    useState<PersonSummary | null>(null);
  const [deactivateTarget, setDeactivateTarget] =
    useState<PersonSummary | null>(null);
  const [deactivateError, setDeactivateError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const [debouncedQuery, setDebouncedQuery] = useState(searchQuery.trim());
  useEffect(() => {
    const trimmed = searchQuery.trim();
    if (!trimmed) {
      setDebouncedQuery("");
      return;
    }
    const timer = window.setTimeout(() => setDebouncedQuery(trimmed), 200);
    return () => window.clearTimeout(timer);
  }, [searchQuery]);

  const trimmedQuery = debouncedQuery;
  const isAdmin = actor ? canManagePeople(actor.active_role) : false;
  const actorRole = actor?.active_role;
  const showUnlinkGoogle = actorRole ? canUnlinkGoogle(actorRole) : false;

  const peopleFilterResetKey = `${trimmedQuery}|${statusFilter}`;

  const peopleQuery = useInfiniteQuery({
    queryKey: queryKeys.peopleInfinite(trimmedQuery, "", statusFilter),
    initialPageParam: 0,
    queryFn: async ({
      pageParam,
      signal,
    }): Promise<PeopleListResponse & { nextOffset: number | null }> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            ...(trimmedQuery ? { q: trimmedQuery } : {}),
            ...(statusFilter !== "ALL" ? { status: statusFilter } : {}),
            limit: PEOPLE_PAGE_SIZE,
            ...(pageParam > 0 ? { offset: pageParam } : {}),
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load people directory.",
        );
      }
      const total = res.data.total_count ?? res.data.items.length;
      const loaded = pageParam + res.data.items.length;
      return {
        ...res.data,
        nextOffset: loaded < total && res.data.items.length > 0 ? loaded : null,
      };
    },
    getNextPageParam: (lastPage) => lastPage.nextOffset,
    placeholderData: keepPreviousData,
  });

  const { isPending, error } = peopleQuery;

  const { sentinelRef, showLoadMoreButton } = useHybridInfiniteScroll({
    hasNextPage: Boolean(peopleQuery.hasNextPage),
    isFetching: peopleQuery.isFetchingNextPage,
    fetchNextPage: peopleQuery.fetchNextPage,
    resetKey: peopleFilterResetKey,
  });

  const invalidatePeople = async () => {
    await queryClient.invalidateQueries({ queryKey: ["people"] });
  };

  const handleSelfAwareSuccess = async (targetId: string) => {
    await invalidatePeople();
    if (actor?.id === targetId) {
      await refreshPerson();
    }
  };

  const reactivateMutation = useMutation({
    mutationFn: async (target: PersonSummary) => {
      const res = await apiClient.POST("/api/v1/persons/{id}/reactivate", {
        params: { path: { id: target.id } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to reactivate person.",
        );
      }
      return target;
    },
    onSuccess: async (target) => {
      toast.success(`${target.name} reactivated.`);
      await invalidatePeople();
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to reactivate person.",
      );
    },
  });

  const deactivateMutation = useMutation({
    mutationFn: async (target: PersonSummary) => {
      const res = await apiClient.POST("/api/v1/persons/{id}/deactivate", {
        params: { path: { id: target.id } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to deactivate person.",
        );
      }
      return target;
    },
    onSuccess: async (target) => {
      toast.success(`${target.name} deactivated.`);
      setDeactivateError(null);
      setDeactivateTarget(null);
      await invalidatePeople();
    },
    onError: (err) => {
      setDeactivateError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to deactivate person.",
      );
    },
  });

  const unlinkGoogleMutation = useMutation({
    mutationFn: async (target: PersonSummary) => {
      const res = await apiClient.DELETE("/api/v1/persons/{id}/google", {
        params: { path: { id: target.id } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to unlink Google account.",
        );
      }
      return target;
    },
    onSuccess: async (target) => {
      toast.success(`Unlinked Google sign-in for ${target.name}.`);
      await invalidatePeople();
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to unlink Google account.",
      );
    },
  });

  const mutating =
    reactivateMutation.isPending ||
    deactivateMutation.isPending ||
    unlinkGoogleMutation.isPending;

  const handleReactivate = useCallback(
    (target: PersonSummary) => {
      setActionError(null);
      reactivateMutation.mutate(target);
    },
    [reactivateMutation],
  );

  const handleDeactivate = async (target: PersonSummary) => {
    setDeactivateError(null);
    await deactivateMutation.mutateAsync(target).catch(() => undefined);
  };

  const handleUnlinkGoogle = useCallback(
    (target: PersonSummary) => {
      setActionError(null);
      unlinkGoogleMutation.mutate(target);
    },
    [unlinkGoogleMutation],
  );

  const columns = useMemo(() => {
    const baseColumns = [
      columnHelper.accessor("name", {
        header: "Name",
        cell: (info) => (
          <Link
            to={`/persons/${info.row.original.id}`}
            className="font-medium text-primary hover:text-primary-hover hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            {info.getValue()}
          </Link>
        ),
      }),
      columnHelper.accessor("email", {
        header: "Email",
        cell: (info) => (
          <span
            title={info.getValue()}
            className="block max-w-44 truncate text-ink-body"
          >
            {info.getValue()}
          </span>
        ),
      }),
      columnHelper.accessor("roles", {
        header: "Roles",
        cell: (info) => (
          <div className="flex flex-wrap gap-1">
            {info.getValue().map((role) => (
              <span
                key={role}
                className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong"
              >
                {formatRole(role)}
              </span>
            ))}
          </div>
        ),
      }),
      columnHelper.display({
        id: "identifier",
        header: "Institutional ID",
        cell: (info) => {
          const { enrollment_number: enrollment, employee_id: employeeId } =
            info.row.original;
          const values = [enrollment, employeeId].filter((v): v is string =>
            Boolean(v),
          );
          if (values.length === 0) {
            return <span className="text-ink-muted">—</span>;
          }
          const joined = values.join(" · ");
          return (
            <span
              title={joined}
              className="block max-w-36 truncate font-mono text-xs text-ink-body"
            >
              {joined}
            </span>
          );
        },
      }),
      columnHelper.accessor("account_status", {
        header: "Status",
        cell: (info) => {
          const status = info.getValue();
          const badgeClasses =
            status === "ACTIVE"
              ? "border-status-green-border bg-status-green-soft text-status-green-text"
              : "border-status-red-border bg-status-red-soft text-status-red-text";
          return (
            <span
              className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${badgeClasses}`}
            >
              {formatAccountStatus(status)}
            </span>
          );
        },
      }),
    ];

    if (isAdmin && actor && actorRole) {
      baseColumns.push(
        columnHelper.display({
          id: "actions",
          header: "Actions",
          cell: (info) => {
            const person = info.row.original;
            const isSelf = person.id === actor.id;
            const mutable = canMutatePerson(actorRole, person.roles);
            const grantable = assignableRolesForActor(actorRole).filter(
              (role) => !person.roles.includes(role),
            );
            const canDeactivateTarget =
              person.account_status === "ACTIVE" && !isSelf;
            const canManageRoles =
              grantable.length > 0 || person.roles.length > 1;

            if (!mutable) {
              return <span className="text-xs text-ink-muted">Protected</span>;
            }

            return (
              <div className="flex flex-nowrap items-center gap-1.5 whitespace-nowrap">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={mutating}
                  onClick={() => setEditTarget(person)}
                >
                  Edit
                </Button>
                {canManageRoles ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={mutating}
                    onClick={() => setRolesTargetSnapshot(person)}
                  >
                    Roles
                  </Button>
                ) : null}
                {showUnlinkGoogle && person.google_linked ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={mutating}
                    onClick={() => {
                      void handleUnlinkGoogle(person);
                    }}
                  >
                    Unlink Google
                  </Button>
                ) : null}
                {canDeactivateTarget ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={mutating}
                    onClick={() => {
                      setDeactivateError(null);
                      setDeactivateTarget(person);
                    }}
                    className="border-status-red-border text-status-red-text hover:bg-status-red-soft"
                  >
                    Deactivate
                  </Button>
                ) : person.account_status === "DEACTIVATED" ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={mutating}
                    onClick={() => {
                      void handleReactivate(person);
                    }}
                    className="border-status-green-border text-status-green-text hover:bg-status-green-soft"
                  >
                    Reactivate
                  </Button>
                ) : null}
              </div>
            );
          },
        }),
      );
    }

    return columnHelper.columns(baseColumns);
  }, [
    actor,
    actorRole,
    handleReactivate,
    handleUnlinkGoogle,
    isAdmin,
    mutating,
    showUnlinkGoogle,
  ]);

  const rows = useMemo(
    () => peopleQuery.data?.pages.flatMap((page) => page.items) ?? EMPTY_PEOPLE,
    [peopleQuery.data],
  );
  const totalCount = peopleQuery.data?.pages[0]?.total_count ?? rows.length;
  const remainingCount = Math.max(0, totalCount - rows.length);

  const table = useTable({
    features: tableConfigFeatures,
    columns,
    data: rows,
    getRowId: (row) => row.id,
  });

  const tableRows = table.getRowModel().rows;
  const hasActiveFilters = Boolean(trimmedQuery) || statusFilter !== "ALL";
  const rolesTarget = rolesTargetSnapshot
    ? (rows.find((p) => p.id === rolesTargetSnapshot.id) ?? rolesTargetSnapshot)
    : null;

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <h1 className="page-title text-2xl sm:text-3xl">People</h1>

        {isAdmin ? (
          <Button
            type="button"
            className="h-9"
            onClick={() => setCreateOpen(true)}
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            <span>Create person</span>
          </Button>
        ) : null}
      </header>

      <section
        aria-label="Search people"
        className="rounded-md border border-border-hairline bg-surface p-4"
      >
        <form
          onSubmit={(event) => event.preventDefault()}
          className="flex flex-col gap-4 sm:flex-row sm:items-end"
        >
          <div className="flex-1 space-y-1.5">
            <label
              htmlFor="people-search"
              className="block text-sm font-medium text-ink-strong"
            >
              Search by name, email, or ID
            </label>
            <div className="relative">
              <Search
                className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
                aria-hidden="true"
              />
              <Input
                id="people-search"
                type="search"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                value={searchQuery}
                onChange={(event) => {
                  setSearchQuery(event.target.value);
                }}
                placeholder="Name, email, enrollment number, or employee ID"
                className="h-9 pl-9"
              />
            </div>
          </div>

          <div className="w-full space-y-1.5 sm:w-48">
            <label
              htmlFor="people-status"
              className="block text-sm font-medium text-ink-strong"
            >
              Status
            </label>
            <select
              id="people-status"
              value={statusFilter}
              onChange={(event) => {
                const value = event.target.value;
                if (
                  value === "ALL" ||
                  value === "ACTIVE" ||
                  value === "DEACTIVATED"
                ) {
                  setStatusFilter(value);
                }
              }}
              className="h-9 w-full rounded-sm border border-input bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
            >
              <option value="ALL">All</option>
              <option value="ACTIVE">Active</option>
              <option value="DEACTIVATED">Deactivated</option>
            </select>
          </div>

          {hasActiveFilters ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                updateParams((next) => {
                  next.delete("q");
                  next.delete("status");
                  next.delete("offset");
                }, false);
              }}
              className="h-9"
            >
              Clear filters
            </Button>
          ) : null}
        </form>
      </section>

      {actionError ? (
        <AlertBanner variant="error" message={actionError} />
      ) : null}
      {error ? (
        <AlertBanner
          variant="error"
          message={
            error instanceof Error
              ? error.message
              : "Unable to load people directory."
          }
        />
      ) : null}

      <section
        aria-label="People directory"
        className="overflow-hidden rounded-md border border-border-hairline bg-surface"
      >
        {isPending ? (
          <div className="space-y-2 p-4" aria-busy="true">
            <div className="h-9 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          </div>
        ) : rows.length === 0 ? (
          <div className="flex flex-col items-start gap-3 p-6">
            <p className="text-sm text-ink-muted">
              {hasActiveFilters
                ? "No people match the current search or status filter."
                : "No people found."}
            </p>
            {hasActiveFilters ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  updateParams((next) => {
                    next.delete("q");
                    next.delete("status");
                    next.delete("offset");
                  }, false);
                }}
              >
                Clear filters
              </Button>
            ) : null}
          </div>
        ) : (
          <div
            aria-busy={peopleQuery.isFetching}
            className={`max-h-150 overflow-auto overscroll-contain transition-opacity duration-150 ${
              peopleQuery.isPlaceholderData ? "opacity-60" : ""
            }`}
          >
            <table className="min-w-full border-separate border-spacing-0 text-left text-sm">
              <thead className="sticky top-0 z-10 border-b border-border-hairline bg-surface-muted">
                {table.getHeaderGroups().map((headerGroup) => (
                  <tr key={headerGroup.id}>
                    {headerGroup.headers.map((header) => (
                      <th
                        key={header.id}
                        scope="col"
                        className="whitespace-nowrap px-4 py-3 text-xs font-medium text-ink-muted"
                      >
                        {header.isPlaceholder ? null : (
                          <table.FlexRender header={header} />
                        )}
                      </th>
                    ))}
                  </tr>
                ))}
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {tableRows.map((row) => (
                  <tr key={row.id} className="group hover:bg-canvas">
                    {row.getAllCells().map((cell) => (
                      <td
                        key={cell.id}
                        className="whitespace-nowrap px-4 py-3 text-sm text-ink-body"
                      >
                        <table.FlexRender cell={cell} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {rows.length > 0 ? (
          <div
            role="status"
            aria-live="polite"
            className="flex flex-wrap items-center justify-between gap-3 border-t border-border-hairline px-4 py-3"
          >
            <p className="text-xs tabular-nums text-ink-muted">
              Showing {rows.length} of {totalCount} people
            </p>
            {peopleQuery.isFetchingNextPage ? (
              <span className="text-xs text-ink-muted">Loading more…</span>
            ) : showLoadMoreButton && remainingCount > 0 ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => void peopleQuery.fetchNextPage()}
              >
                Load more ({remainingCount} remaining)
              </Button>
            ) : null}
          </div>
        ) : null}
        <div ref={sentinelRef} className="h-px w-full" aria-hidden="true" />
      </section>

      {isAdmin && actorRole ? (
        <CreatePersonDialog
          open={createOpen}
          actorRole={actorRole}
          onClose={() => setCreateOpen(false)}
          onSuccess={invalidatePeople}
        />
      ) : null}

      {isAdmin && editTarget ? (
        <EditPersonDialog
          key={editTarget.id}
          target={editTarget}
          onClose={() => setEditTarget(null)}
          onSuccess={() => handleSelfAwareSuccess(editTarget.id)}
        />
      ) : null}

      {isAdmin && actorRole && rolesTarget ? (
        <ManageRolesDialog
          key={rolesTarget.id}
          target={rolesTarget}
          actorRole={actorRole}
          onClose={() => setRolesTargetSnapshot(null)}
          onSuccess={() => handleSelfAwareSuccess(rolesTarget.id)}
        />
      ) : null}

      {isAdmin && deactivateTarget ? (
        <DeactivatePersonDialog
          target={deactivateTarget}
          onClose={() => {
            setDeactivateError(null);
            setDeactivateTarget(null);
          }}
          onConfirm={handleDeactivate}
          submitting={mutating}
          errorMessage={deactivateError}
        />
      ) : null}
    </div>
  );
}
