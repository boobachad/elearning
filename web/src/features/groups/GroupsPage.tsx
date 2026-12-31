import {
  keepPreviousData,
  useInfiniteQuery,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  createColumnHelper,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { AlertTriangle, Plus, SlidersHorizontal } from "lucide-react";
import {
  useCallback,
  useDeferredValue,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { Link, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import type { WorkspaceSummaryResponse } from "@/api/client";
import {
  type AcademicGroup,
  type AcademicHierarchyResponse,
  ApiRequestError,
  apiClient,
  type GroupLifecycleFilter,
  type TierLevelOptions,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { canManageAcademic } from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import { EditGroupLifecycleDialog } from "@/components/EditGroupLifecycleDialog";
import { LifecycleBadge } from "@/components/LifecycleBadge";
import {
  PrefixFilterBar,
  reconcileCompatibleTiers,
  type TierSelectionMap,
} from "@/components/PrefixFilterBar";
import { CreateGroupDialog } from "@/features/groups/CreateGroupDialog";
import {
  SelectionBasket,
  type SelectionBasketStore,
  useIsGroupSelected,
  useSelectionBasketStore,
} from "@/features/groups/SelectionBasketBar";
import { useHybridInfiniteScroll } from "@/hooks/useHybridInfiniteScroll";
import {
  ACADEMIC_GROUPS_PAGE_SIZE,
  fetchAllAcademicGroups,
} from "@/lib/academicGroups";
import { pluralize } from "@/lib/format";
import { queryKeys } from "@/lib/queryKeys";

const tableConfigFeatures = tableFeatures({});
const columnHelper = createColumnHelper<
  typeof tableConfigFeatures,
  AcademicGroup
>();

const EMPTY_GROUPS: AcademicGroup[] = [];

function toTierParams(tiers: TierSelectionMap): string[] {
  return Object.entries(tiers)
    .filter(([, value]) => value !== "")
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([key, value]) => `${key}:${value}`);
}

function GroupSelectCell({
  group,
  store,
  getOrderedRows,
}: {
  group: AcademicGroup;
  store: SelectionBasketStore;
  getOrderedRows: () => readonly AcademicGroup[];
}) {
  const selected = useIsGroupSelected(store, group.id);

  return (
    <div className="flex items-center justify-center">
      <input
        type="checkbox"
        aria-label={`Select ${group.label}`}
        checked={selected}
        onChange={() => {}}
        onClick={(event) => {
          store.toggleRow(group, getOrderedRows(), event.shiftKey);
        }}
        className="h-4 w-4 shrink-0 cursor-pointer rounded-xs border-border-control accent-primary"
      />
    </div>
  );
}

function parseLifecycleParam(raw: string | null): GroupLifecycleFilter {
  if (
    raw === "ALL" ||
    raw === "OPEN" ||
    raw === "NOT_STARTED" ||
    raw === "CLOSED"
  ) {
    return raw;
  }
  return "OPEN";
}

function parseTiersFromSearchParams(params: URLSearchParams): TierSelectionMap {
  const result: TierSelectionMap = {};
  for (const entry of params.getAll("tier")) {
    const colonIdx = entry.indexOf(":");
    if (colonIdx <= 0) {
      continue;
    }
    const key = entry.slice(0, colonIdx).trim();
    const val = entry.slice(colonIdx + 1).trim();
    if (key && val) {
      result[key] = val;
    }
  }
  return result;
}

function parseHasActiveStudentsParam(raw: string | null): boolean | undefined {
  if (raw === "true") {
    return true;
  }
  if (raw === "false") {
    return false;
  }
  return undefined;
}

/** Academic groups directory with faceted prefix comboboxes and persistent Selection Basket. */
export function GroupsPage() {
  const { person } = useAuth();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const selectedTiers = useMemo(
    () => parseTiersFromSearchParams(searchParams),
    [searchParams],
  );
  const lifecycle = useMemo(
    () => parseLifecycleParam(searchParams.get("lifecycle")),
    [searchParams],
  );
  const hasActiveStudents = useMemo(
    () => parseHasActiveStudentsParam(searchParams.get("has_active_students")),
    [searchParams],
  );
  const searchQuery = searchParams.get("q") ?? "";
  const deferredSearch = useDeferredValue(searchQuery);
  const [compatNotice, setCompatNotice] = useState<string | null>(null);
  const [basketSyncing, setBasketSyncing] = useState(false);
  const reconcileSeqRef = useRef(0);
  const { store: basketStore, items: basketItems } = useSelectionBasketStore();
  const [createGroupOpen, setCreateGroupOpen] = useState(false);
  const [editingGroup, setEditingGroup] = useState<AcademicGroup | null>(null);

  useEffect(() => {
    if (
      searchParams.get("create") === "1" &&
      person &&
      canManageAcademic(person.active_role)
    ) {
      setCreateGroupOpen(true);
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          next.delete("create");
          return next;
        },
        { replace: true },
      );
    }
  }, [person, searchParams, setSearchParams]);

  const updateUrlFilters = useCallback(
    (patch: {
      tiers?: TierSelectionMap;
      lifecycle?: GroupLifecycleFilter;
      hasActiveStudents?: boolean | null;
      q?: string;
      offset?: number;
    }) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          const filterChanged =
            patch.tiers !== undefined ||
            patch.lifecycle !== undefined ||
            patch.hasActiveStudents !== undefined ||
            patch.q !== undefined;
          if (patch.tiers !== undefined) {
            next.delete("tier");
            for (const pair of toTierParams(patch.tiers)) {
              next.append("tier", pair);
            }
          }
          if (patch.lifecycle !== undefined) {
            next.set("lifecycle", patch.lifecycle);
          }
          if (patch.hasActiveStudents !== undefined) {
            if (patch.hasActiveStudents === null) {
              next.delete("has_active_students");
            } else {
              next.set("has_active_students", String(patch.hasActiveStudents));
            }
          }
          if (patch.q !== undefined) {
            if (patch.q === "") {
              next.delete("q");
            } else {
              next.set("q", patch.q);
            }
          }
          if (patch.offset !== undefined) {
            if (patch.offset <= 0) {
              next.delete("offset");
            } else {
              next.set("offset", String(patch.offset));
            }
          } else if (filterChanged) {
            next.delete("offset");
          }
          return next;
        },
        { replace: true },
      );
    },
    [setSearchParams],
  );

  const setLifecycle = useCallback(
    (nextLifecycle: GroupLifecycleFilter) => {
      updateUrlFilters({ lifecycle: nextLifecycle });
    },
    [updateUrlFilters],
  );

  const setSearchQuery = useCallback(
    (nextQuery: string) => {
      updateUrlFilters({ q: nextQuery });
    },
    [updateUrlFilters],
  );

  const canManage = person ? canManageAcademic(person.active_role) : false;
  const pageTitle =
    person?.active_role === "STUDENT" ? "Academic cohort" : "Academic groups";

  const tierParams = useMemo(
    () => toTierParams(selectedTiers),
    [selectedTiers],
  );
  const tierParamsKey = useMemo(() => tierParams.join("&"), [tierParams]);
  const trimmedSearch = deferredSearch.trim();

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

  const hierarchyQuery = useQuery({
    queryKey: queryKeys.academicHierarchy(),
    queryFn: async ({ signal }): Promise<AcademicHierarchyResponse> => {
      const res = await apiClient.GET("/api/v1/academic-hierarchy", { signal });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic hierarchy.",
        );
      }
      return res.data;
    },
  });

  const tierOptionsQuery = useQuery({
    queryKey: ["academic-groups", "tier-options", tierParamsKey, lifecycle],
    queryFn: async ({
      signal,
    }): Promise<{
      levels: TierLevelOptions[];
      tierParamsKey: string;
    }> => {
      const res = await apiClient.GET("/api/v1/academic-groups/tier-options", {
        params: {
          query: {
            ...(tierParams.length > 0 ? { tier: tierParams } : {}),
            ...(lifecycle !== "ALL" ? { lifecycle } : {}),
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load tier options.",
        );
      }
      return { levels: res.data.levels, tierParamsKey };
    },
    placeholderData: keepPreviousData,
  });

  const isUnfiltered =
    tierParams.length === 0 &&
    trimmedSearch === "" &&
    hasActiveStudents === undefined;

  const groupsFilterResetKey = `${tierParamsKey}|${lifecycle}|${String(hasActiveStudents)}|${trimmedSearch}`;

  const groupsQuery = useInfiniteQuery({
    queryKey: queryKeys.academicGroupsInfinite(
      tierParams,
      lifecycle,
      trimmedSearch,
      hasActiveStudents,
    ),
    initialPageParam: 0,
    queryFn: async ({
      pageParam,
      signal,
    }): Promise<{
      items: AcademicGroup[];
      totalCount: number;
      nextOffset: number | null;
    }> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: {
          query: {
            ...(tierParams.length > 0 ? { tier: tierParams } : {}),
            ...(lifecycle !== "ALL" ? { lifecycle } : {}),
            ...(hasActiveStudents !== undefined
              ? { has_active_students: hasActiveStudents }
              : {}),
            ...(trimmedSearch ? { q: trimmedSearch } : {}),
            limit: ACADEMIC_GROUPS_PAGE_SIZE,
            ...(pageParam > 0 ? { offset: pageParam } : {}),
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic groups.",
        );
      }
      if (res.data.items.length > 0) {
        basketStore.syncFresh(res.data.items);
      }
      const totalCount = res.data.total_count ?? res.data.items.length;
      const loaded = pageParam + res.data.items.length;
      return {
        items: res.data.items,
        totalCount,
        nextOffset:
          loaded < totalCount && res.data.items.length > 0 ? loaded : null,
      };
    },
    getNextPageParam: (lastPage) => lastPage.nextOffset,
    placeholderData: keepPreviousData,
  });

  const { sentinelRef, showLoadMoreButton } = useHybridInfiniteScroll({
    hasNextPage: Boolean(groupsQuery.hasNextPage),
    isFetching: groupsQuery.isFetchingNextPage,
    fetchNextPage: groupsQuery.fetchNextPage,
    resetKey: groupsFilterResetKey,
  });

  const groups = useMemo(
    () => groupsQuery.data?.pages.flatMap((page) => page.items) ?? EMPTY_GROUPS,
    [groupsQuery.data],
  );
  const totalCount = groupsQuery.data?.pages[0]?.totalCount ?? groups.length;
  const remainingLoadCount = Math.max(0, totalCount - groups.length);
  const isPaginated = totalCount > groups.length;

  const unfilteredCountQuery = useQuery({
    queryKey: ["academic-groups", "unfiltered-count", lifecycle],
    enabled: !isUnfiltered && !canManage,
    queryFn: async ({ signal }): Promise<number> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: {
          query: {
            ...(lifecycle !== "ALL" ? { lifecycle } : {}),
            limit: 1,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic group count.",
        );
      }
      return res.data.total_count ?? res.data.items.length;
    },
  });

  const unfilteredTotalCount = isUnfiltered
    ? groupsQuery.data?.pages[0]?.totalCount
    : unfilteredCountQuery.data;

  const handleTierChange = useCallback(
    async (nextTiers: TierSelectionMap, changedKey?: string) => {
      updateUrlFilters({ tiers: nextTiers });
      setCompatNotice(null);

      const levels = hierarchyQuery.data?.levels ?? [];
      if (!changedKey || levels.length === 0) {
        return;
      }
      const changedLevel = levels.find((l) => l.key === changedKey);
      if (!changedLevel) {
        return;
      }
      const hasLowerSelection = levels.some(
        (l) => l.position > changedLevel.position && Boolean(nextTiers[l.key]),
      );
      if (!hasLowerSelection) {
        return;
      }

      const seq = ++reconcileSeqRef.current;
      const nextTierParams = toTierParams(nextTiers);
      const nextTierParamsKey = nextTierParams.join("&");
      try {
        const tierOpts = await queryClient.fetchQuery({
          queryKey: [
            "academic-groups",
            "tier-options",
            nextTierParamsKey,
            lifecycle,
          ],
          queryFn: async ({ signal }) => {
            const res = await apiClient.GET(
              "/api/v1/academic-groups/tier-options",
              {
                params: {
                  query: {
                    ...(nextTierParams.length > 0
                      ? { tier: nextTierParams }
                      : {}),
                    ...(lifecycle !== "ALL" ? { lifecycle } : {}),
                  },
                },
                signal,
              },
            );
            if (res.error || !res.data) {
              throw toApiRequestError(
                res.response.status,
                res.error,
                "Unable to load tier options.",
              );
            }
            return {
              levels: res.data.levels,
              tierParamsKey: nextTierParamsKey,
            };
          },
        });
        if (reconcileSeqRef.current !== seq) {
          return;
        }
        const { nextTiers: reconciled, clearedLabels } =
          reconcileCompatibleTiers(
            levels,
            tierOpts.levels,
            nextTiers,
            changedLevel.position,
          );
        if (clearedLabels.length > 0) {
          updateUrlFilters({ tiers: reconciled });
          setCompatNotice(
            `Cleared incompatible filter: ${clearedLabels.join(", ")}.`,
          );
        }
      } catch {
        // Ignore tier-options error during compatibility reconciliation.
      }
    },
    [hierarchyQuery.data?.levels, lifecycle, queryClient, updateUrlFilters],
  );

  const removeFromBasket = useCallback(
    (groupId: string) => {
      basketStore.remove(groupId);
    },
    [basketStore],
  );

  const basketIdSet = useMemo(
    () => new Set(basketItems.map((item) => item.id)),
    [basketItems],
  );
  const alreadyInBasketCount = useMemo(
    () => groups.filter((g) => basketIdSet.has(g.id)).length,
    [basketIdSet, groups],
  );
  const remainingGroups = useMemo(
    () => groups.filter((g) => !basketIdSet.has(g.id)),
    [basketIdSet, groups],
  );
  const remainingCount = remainingGroups.length;

  const resolveAllMatchingGroups = async (): Promise<AcademicGroup[]> => {
    if (!isPaginated && groups.length >= totalCount) {
      return groups;
    }
    return fetchAllAcademicGroups(
      {
        tier: tierParams,
        lifecycle,
        ...(hasActiveStudents !== undefined
          ? { has_active_students: hasActiveStudents }
          : {}),
        ...(trimmedSearch ? { q: trimmedSearch } : {}),
      },
      "Unable to load all matching academic groups.",
    );
  };

  const addAllMatching = async () => {
    if (!isPaginated && groups.length >= totalCount) {
      basketStore.addAll(groups);
      return;
    }
    setBasketSyncing(true);
    try {
      const all = await resolveAllMatchingGroups();
      basketStore.addAll(all);
    } catch (err) {
      toast.error(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to add all matching academic groups to basket.",
      );
    } finally {
      setBasketSyncing(false);
    }
  };

  const replaceBasketWithMatching = async () => {
    if (!isPaginated && groups.length >= totalCount) {
      basketStore.clear();
      basketStore.addAll(groups);
      return;
    }
    setBasketSyncing(true);
    try {
      const all = await resolveAllMatchingGroups();
      basketStore.clear();
      basketStore.addAll(all);
    } catch (err) {
      toast.error(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to replace basket with matching academic groups.",
      );
    } finally {
      setBasketSyncing(false);
    }
  };

  const handleResetFilters = () => {
    updateUrlFilters({
      tiers: {},
      lifecycle: "ALL",
      hasActiveStudents: null,
      q: "",
    });
    setCompatNotice(null);
  };

  const importPrefixHref = useMemo(() => {
    const params = new URLSearchParams();
    for (const pair of tierParams) {
      params.append("tier", pair);
    }
    const qs = params.toString();
    return qs ? `/imports?${qs}` : "/imports";
  }, [tierParams]);

  const hasActiveFilters =
    Object.keys(selectedTiers).length > 0 ||
    lifecycle !== "ALL" ||
    hasActiveStudents !== undefined ||
    searchQuery.trim() !== "";

  const invalidateAcademicQueries = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["workspace-summary"] }),
      queryClient.invalidateQueries({
        queryKey: queryKeys.academicHierarchy(),
      }),
      queryClient.invalidateQueries({ queryKey: ["academic-groups"] }),
      queryClient.invalidateQueries({ queryKey: ["academic-group"] }),
      queryClient.invalidateQueries({ queryKey: ["subjects"] }),
    ]);
  };

  const orderedGroupsRef = useRef<AcademicGroup[]>(groups);
  orderedGroupsRef.current = groups;
  const getOrderedRows = useCallback(() => orderedGroupsRef.current, []);

  const columns = useMemo(() => {
    const baseCols = [
      ...(canManage
        ? [
            columnHelper.display({
              id: "select",
              header: () => {
                const pageRows = getOrderedRows();
                const selectedOnPage = pageRows.filter((g) =>
                  basketStore.isSelected(g.id),
                ).length;
                const allPageSelected =
                  pageRows.length > 0 && selectedOnPage === pageRows.length;
                const somePageSelected =
                  selectedOnPage > 0 && selectedOnPage < pageRows.length;
                return (
                  <div className="flex select-none items-center justify-center">
                    <input
                      type="checkbox"
                      ref={(el) => {
                        if (el) {
                          el.indeterminate = somePageSelected;
                        }
                      }}
                      aria-label="Select all groups on this page"
                      aria-checked={
                        allPageSelected
                          ? true
                          : somePageSelected
                            ? "mixed"
                            : false
                      }
                      checked={allPageSelected}
                      onChange={() => {
                        if (allPageSelected) {
                          for (const g of pageRows) {
                            basketStore.remove(g.id);
                          }
                        } else {
                          basketStore.addAll(pageRows);
                        }
                      }}
                      className="h-4 w-4 shrink-0 cursor-pointer rounded-xs border-border-control accent-primary"
                    />
                  </div>
                );
              },
              cell: (info) => (
                <GroupSelectCell
                  group={info.row.original}
                  store={basketStore}
                  getOrderedRows={getOrderedRows}
                />
              ),
            }),
          ]
        : []),
      columnHelper.accessor("label", {
        header: "Academic group",
        cell: (info) => (
          <div className="space-y-0.5">
            <Link
              to={`/groups/${info.row.original.slug}`}
              className="font-medium text-primary hover:text-primary-hover hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              {info.getValue()}
            </Link>
            <p className="font-mono text-xs text-ink-muted">
              {info.row.original.anchor_id}
            </p>
          </div>
        ),
      }),
      columnHelper.display({
        id: "window",
        header: "Effective window",
        cell: (info) => (
          <span className="whitespace-nowrap tabular-nums text-ink-body">
            {info.row.original.effective_from} –{" "}
            {info.row.original.effective_to ?? "Ongoing"}
          </span>
        ),
      }),
      columnHelper.accessor("active_student_count", {
        header: "Active students",
        cell: (info) => {
          const count = info.getValue();
          const isClosedWithRemainder =
            info.row.original.lifecycle_state === "CLOSED" && count > 0;
          return (
            <span
              className={`tabular-nums ${
                isClosedWithRemainder
                  ? "font-semibold text-status-amber-text"
                  : "text-ink-body"
              }`}
            >
              {count}
            </span>
          );
        },
      }),
      columnHelper.accessor("lifecycle_state", {
        header: "Lifecycle",
        cell: (info) => {
          const state = info.getValue();
          const hasClosedRemainder =
            state === "CLOSED" && info.row.original.active_student_count > 0;
          return (
            <div className="flex flex-wrap items-center gap-1.5">
              <LifecycleBadge state={state} />
              {hasClosedRemainder ? (
                <span className="inline-flex items-center gap-1 rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-medium text-status-amber-text">
                  <AlertTriangle
                    className="h-3 w-3 shrink-0"
                    aria-hidden="true"
                  />
                  <span>Active students remain</span>
                </span>
              ) : null}
            </div>
          );
        },
      }),
    ];

    if (canManage) {
      baseCols.push(
        columnHelper.display({
          id: "actions",
          header: "Actions",
          cell: (info) => (
            <button
              type="button"
              aria-label={`Edit ${info.row.original.label}`}
              onClick={() => setEditingGroup(info.row.original)}
              className="btn-tactile inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control transition-opacity duration-150 any-pointer-fine:opacity-75 any-pointer-fine:group-hover:opacity-100 any-pointer-fine:focus-visible:opacity-100 hover:bg-surface-muted"
            >
              Edit
            </button>
          ),
        }),
      );
    }

    return columnHelper.columns(baseCols);
  }, [basketStore, canManage, getOrderedRows]);

  const table = useTable({
    features: tableConfigFeatures,
    columns,
    data: groups,
    getRowId: (row) => row.id,
  });

  const tableRows = table.getRowModel().rows;
  const scrollParentRef = useRef<HTMLDivElement | null>(null);

  const hierarchyError =
    hierarchyQuery.error instanceof ApiRequestError
      ? hierarchyQuery.error.message
      : hierarchyQuery.error
        ? "Unable to load academic hierarchy."
        : null;
  const groupsError =
    groupsQuery.error instanceof ApiRequestError
      ? groupsQuery.error.message
      : groupsQuery.error
        ? "Unable to load academic groups."
        : null;

  return (
    <div className="space-y-2 pb-32 md:space-y-6 md:pb-20 lg:pb-0">
      <header className="flex flex-wrap items-center justify-between gap-1.5 border-b border-border-hairline pb-2 md:gap-4 md:pb-4">
        <h1 className="page-title text-2xl sm:text-3xl">{pageTitle}</h1>

        {canManage ? (
          <div className="flex flex-wrap items-center gap-2">
            <Link
              to="/groups/hierarchy"
              className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted md:gap-2 md:px-3.5 md:text-sm"
            >
              <SlidersHorizontal
                className="h-3.5 w-3.5 md:h-4 md:w-4"
                aria-hidden="true"
              />
              <span>Configure hierarchy</span>
            </Link>

            <button
              type="button"
              disabled={!hierarchyQuery.data}
              onClick={() => setCreateGroupOpen(true)}
              className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-xs font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50 md:gap-2 md:border md:border-border-control md:bg-surface md:px-3.5 md:text-sm md:text-ink-strong md:shadow-control md:hover:bg-surface-muted"
            >
              <Plus className="h-3.5 w-3.5 md:h-4 md:w-4" aria-hidden="true" />
              <span>Create group</span>
            </button>
          </div>
        ) : null}
      </header>

      {hierarchyError ? (
        <AlertBanner variant="error" message={hierarchyError} />
      ) : null}
      {groupsError ? (
        <AlertBanner variant="error" message={groupsError} />
      ) : null}

      {(hierarchyQuery.isPending && !hierarchyQuery.data) ||
      (groupsQuery.isPending && !groupsQuery.data) ? null : (
        <div className="flex flex-col gap-6 lg:flex-row lg:items-start">
          <div className="min-w-0 flex-1 space-y-2 md:space-y-4">
            {hierarchyQuery.data ? (
              <PrefixFilterBar
                levels={hierarchyQuery.data.levels}
                tierOptions={tierOptionsQuery.data?.levels ?? []}
                selectedTiers={selectedTiers}
                onTierChange={handleTierChange}
                lifecycle={lifecycle}
                onLifecycleChange={setLifecycle}
                hasActiveStudents={hasActiveStudents === true}
                onHasActiveStudentsChange={(next) =>
                  updateUrlFilters({ hasActiveStudents: next ? true : null })
                }
                searchQuery={searchQuery}
                onSearchQueryChange={setSearchQuery}
                totalResults={groupsQuery.isPending ? undefined : totalCount}
                isLoading={groupsQuery.isPending}
                noticeMessage={compatNotice}
                onDismissNotice={() => setCompatNotice(null)}
                canManage={canManage}
                roleAdaptive={true}
                unfilteredTotalCount={unfilteredTotalCount}
                actions={
                  canManage ? (
                    <Link
                      to={importPrefixHref}
                      className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      Import into this prefix
                    </Link>
                  ) : undefined
                }
              />
            ) : null}

            <section
              aria-label="Academic groups results"
              className="rounded-md border border-border-hairline bg-surface"
            >
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline px-3 py-1.5 md:gap-3 md:px-4 md:py-3">
                <p className="text-sm font-medium tabular-nums text-ink-strong">
                  {groupsQuery.isPending ? (
                    "Loading academic groups..."
                  ) : (
                    <>
                      <span>
                        {totalCount} {totalCount === 1 ? "group" : "groups"}
                      </span>
                      {canManage ? (
                        <span className="ml-2 hidden text-xs font-normal text-ink-muted md:inline">
                          {isPaginated
                            ? `Showing ${groups.length} of ${totalCount}${alreadyInBasketCount > 0 ? ` · ${alreadyInBasketCount} selected` : ""}`
                            : `${groups.length} matching${alreadyInBasketCount > 0 ? ` · ${alreadyInBasketCount} selected` : ""}`}
                        </span>
                      ) : isPaginated ? (
                        <span className="ml-2 hidden text-xs font-normal text-ink-muted md:inline">
                          Showing {groups.length} of {totalCount}
                        </span>
                      ) : null}
                    </>
                  )}
                </p>

                <div className="flex flex-wrap items-center gap-2">
                  {canManage && groups.length > 0 ? (
                    <>
                      {alreadyInBasketCount === 0 ? (
                        <button
                          type="button"
                          disabled={basketSyncing}
                          onClick={() => void addAllMatching()}
                          className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50 md:h-8 md:px-3"
                        >
                          {basketSyncing ? "Selecting…" : "Select all matching"}
                        </button>
                      ) : isPaginated ? (
                        <button
                          type="button"
                          disabled={basketSyncing}
                          onClick={() => void addAllMatching()}
                          className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50 md:h-8 md:px-3"
                        >
                          {basketSyncing
                            ? "Selecting…"
                            : `Select all ${totalCount} matching`}
                        </button>
                      ) : (
                        <button
                          type="button"
                          disabled={remainingCount === 0}
                          onClick={() => basketStore.addAll(remainingGroups)}
                          className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50 md:h-8 md:px-3"
                        >
                          Select remaining {remainingCount}
                        </button>
                      )}
                      {alreadyInBasketCount > 0 || basketItems.length > 0 ? (
                        <button
                          type="button"
                          disabled={basketSyncing}
                          onClick={() => void replaceBasketWithMatching()}
                          className="hidden h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50 md:inline-flex"
                        >
                          Replace selection ({totalCount})
                        </button>
                      ) : null}
                    </>
                  ) : null}
                </div>
              </div>

              {groupsQuery.isPending ? (
                <div className="space-y-3 p-4" aria-busy="true">
                  <div className="h-5 w-1/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                  <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                  <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                </div>
              ) : groups.length === 0 ? (
                <div className="flex flex-wrap items-center justify-between gap-3 p-6 text-sm text-ink-muted">
                  <span>
                    {tierParams.length > 0 ||
                    trimmedSearch !== "" ||
                    hasActiveStudents !== undefined ||
                    (lifecycle !== "ALL" && lifecycle !== "OPEN")
                      ? "No academic groups match the current filters."
                      : "No academic groups yet. Create a group or import a roster to get started."}
                  </span>
                  {hasActiveFilters &&
                  (tierParams.length > 0 ||
                    trimmedSearch !== "" ||
                    hasActiveStudents !== undefined ||
                    (lifecycle !== "ALL" && lifecycle !== "OPEN")) ? (
                    <button
                      type="button"
                      onClick={handleResetFilters}
                      className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                    >
                      Reset filters
                    </button>
                  ) : null}
                </div>
              ) : (
                <div className="relative">
                  <ul className="divide-y divide-border-hairline md:hidden">
                    {groups.map((grp) => {
                      const inBasket = basketStore.isSelected(grp.id);
                      return (
                        <li
                          key={grp.id}
                          className="space-y-2 px-3 py-3 hover:bg-canvas"
                        >
                          <div className="flex items-start justify-between gap-2.5">
                            <div className="flex min-w-0 flex-1 items-start gap-2.5">
                              {canManage ? (
                                <input
                                  type="checkbox"
                                  aria-label={`Select ${grp.label}`}
                                  checked={inBasket}
                                  onChange={() =>
                                    inBasket
                                      ? basketStore.remove(grp.id)
                                      : basketStore.addAll([grp])
                                  }
                                  className="mt-0.5 h-4 w-4 shrink-0 accent-primary"
                                />
                              ) : null}
                              <div className="min-w-0 flex-1 space-y-1">
                                <Link
                                  to={`/groups/${encodeURIComponent(grp.slug)}`}
                                  className="block text-sm font-medium leading-snug text-primary hover:underline [overflow-wrap:anywhere]"
                                >
                                  {grp.label}
                                </Link>
                                <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted tabular-nums">
                                  <LifecycleBadge state={grp.lifecycle_state} />
                                  <span>
                                    {grp.active_student_count}{" "}
                                    {pluralize(
                                      grp.active_student_count,
                                      "student",
                                    )}
                                  </span>
                                </div>
                              </div>
                            </div>
                            {canManage ? (
                              <button
                                type="button"
                                aria-label={`Edit ${grp.label}`}
                                onClick={() => setEditingGroup(grp)}
                                className="inline-flex h-8 shrink-0 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                              >
                                Edit
                              </button>
                            ) : null}
                          </div>
                        </li>
                      );
                    })}
                  </ul>

                  {canManage &&
                  groups.length > 0 &&
                  alreadyInBasketCount === groups.length &&
                  (isPaginated || basketItems.length > groups.length) ? (
                    <div
                      role="status"
                      aria-live="polite"
                      className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline bg-canvas-well px-4 py-2 text-xs text-ink-body"
                    >
                      <span className="tabular-nums">
                        All {groups.length} {pluralize(groups.length, "group")}{" "}
                        on this page are selected.
                      </span>
                      <div className="flex flex-wrap items-center gap-2">
                        {isPaginated ? (
                          <button
                            type="button"
                            disabled={basketSyncing}
                            onClick={() => void addAllMatching()}
                            className="btn-tactile inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50"
                          >
                            {basketSyncing
                              ? "Selecting…"
                              : `Select all ${totalCount} matching`}
                          </button>
                        ) : null}
                        <button
                          type="button"
                          disabled={basketSyncing}
                          onClick={() => void replaceBasketWithMatching()}
                          className="btn-tactile inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50"
                        >
                          Replace selection ({totalCount})
                        </button>
                      </div>
                    </div>
                  ) : null}

                  <div
                    ref={scrollParentRef}
                    aria-busy={groupsQuery.isFetching}
                    className={`scrollbar-stable hidden max-h-150 overflow-auto overscroll-contain transition-opacity duration-150 md:block ${
                      groupsQuery.isPlaceholderData ? "opacity-60" : ""
                    }`}
                  >
                    <table className="w-full border-separate border-spacing-0 text-left text-sm">
                      <thead className="sticky top-0 z-10 bg-surface-muted text-xs font-medium text-ink-muted">
                        {table.getHeaderGroups().map((headerGroup) => (
                          <tr
                            key={headerGroup.id}
                            className="border-b border-border-hairline"
                          >
                            {headerGroup.headers.map((header) => (
                              <th
                                key={header.id}
                                scope="col"
                                className={`border-b border-border-hairline px-4 py-2.5 font-semibold ${
                                  header.column.id === "active_student_count"
                                    ? "text-right"
                                    : ""
                                }`}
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
                        {tableRows.map((row, rowIndex) => (
                          <tr
                            key={row.id}
                            data-index={rowIndex}
                            className="group hover:bg-canvas"
                          >
                            {row.getAllCells().map((cell) => (
                              <td
                                key={cell.id}
                                className={`border-b border-border-hairline px-4 py-3 align-middle ${
                                  cell.column.id === "active_student_count"
                                    ? "text-right tabular-nums"
                                    : ""
                                }`}
                              >
                                <table.FlexRender cell={cell} />
                              </td>
                            ))}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}

              {!groupsQuery.isPending && groups.length > 0 ? (
                <div
                  role="status"
                  aria-live="polite"
                  className="flex flex-wrap items-center justify-between gap-3 border-t border-border-hairline px-3 py-2.5 md:px-4 md:py-3"
                >
                  <p className="text-xs text-ink-muted tabular-nums">
                    Showing{" "}
                    <span className="tabular-nums">{groups.length}</span> of{" "}
                    <span className="tabular-nums">{totalCount}</span>{" "}
                    {pluralize(totalCount, "group")}
                  </p>
                  {groupsQuery.isFetchingNextPage ? (
                    <span className="text-xs text-ink-muted">
                      Loading more…
                    </span>
                  ) : showLoadMoreButton && remainingLoadCount > 0 ? (
                    <button
                      type="button"
                      onClick={() => void groupsQuery.fetchNextPage()}
                      className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                    >
                      Load more ({remainingLoadCount} remaining)
                    </button>
                  ) : null}
                </div>
              ) : null}
              <div
                ref={sentinelRef}
                className="h-px w-full"
                aria-hidden="true"
              />
            </section>
          </div>

          {canManage ? (
            <SelectionBasket
              items={basketItems}
              intakeTierKey={
                hierarchyQuery.data?.levels.find(
                  (l) => l.tier_role === "INTAKE",
                )?.key
              }
              onRemoveItem={removeFromBasket}
              onClearBasket={() => basketStore.clear()}
            />
          ) : null}
        </div>
      )}

      {createGroupOpen && hierarchyQuery.data ? (
        <CreateGroupDialog
          levels={hierarchyQuery.data.levels}
          tierOptions={tierOptionsQuery.data?.levels ?? []}
          selectedTiers={selectedTiers}
          businessToday={businessToday}
          onClose={() => setCreateGroupOpen(false)}
          onSuccess={invalidateAcademicQueries}
        />
      ) : null}

      {editingGroup && canManage ? (
        <EditGroupLifecycleDialog
          group={editingGroup}
          businessToday={businessToday}
          onClose={() => setEditingGroup(null)}
          onSuccess={async (updated) => {
            basketStore.syncFresh([updated]);
            await invalidateAcademicQueries();
          }}
        />
      ) : null}
    </div>
  );
}
