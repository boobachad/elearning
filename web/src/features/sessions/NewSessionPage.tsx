import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { ArrowLeft, X } from "lucide-react";
import { type FormEvent, useCallback, useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicHierarchyResponse,
  type AcademicSubBatch,
  ApiRequestError,
  apiClient,
  type SessionAcademicAudienceInput,
  type SessionGroupType,
  type SpecialGroup,
  type Subject,
  type TeachingSessionSummary,
  type TierLevelOptions,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { AlertBanner } from "@/components/AlertBanner";
import { AudienceTreePicker } from "@/components/AudienceTreePicker";
import {
  PrefixFilterBar,
  type TierSelectionMap,
} from "@/components/PrefixFilterBar";
import { Button } from "@/components/ui/button";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import { queryKeys } from "@/lib/queryKeys";

interface SpecialGroupMeta {
  id: string;
  slug: string;
  label: string;
  hint: string;
}

const PICKER_PAGE_LIMIT = 50;

/** Full-page route to start a new teaching session for route /sessions/new. */
export function NewSessionPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();
  const { person } = useAuth();
  const viewerRole = person?.active_role ?? "FACULTY";

  const rawGroupType = searchParams.get("group_type");
  const initialGroupType: SessionGroupType =
    rawGroupType === "SPECIAL" ? "SPECIAL" : "ACADEMIC";
  const initialGroupId = searchParams.get("group_id") ?? "";
  const initialSubjectId = searchParams.get("subject_id") ?? "";

  const [groupType, setGroupType] =
    useState<SessionGroupType>(initialGroupType);
  const [title, setTitle] = useState("");
  const [selectedAudiences, setSelectedAudiences] = useState<
    SessionAcademicAudienceInput[]
  >(() =>
    initialGroupType === "ACADEMIC" && initialGroupId
      ? [{ academic_group_id: initialGroupId, sub_batch_id: null }]
      : [],
  );
  const [knownAcademicGroups, setKnownAcademicGroups] = useState<
    Record<string, AcademicGroup>
  >({});
  const [subBatchesByGroup, setSubBatchesByGroup] = useState<
    Record<string, readonly AcademicSubBatch[]>
  >({});
  const [loadingSubBatchesByGroup, setLoadingSubBatchesByGroup] = useState<
    Record<string, boolean>
  >({});
  const [subBatchErrorsByGroup, setSubBatchErrorsByGroup] = useState<
    Record<string, string>
  >({});

  const [selectedSpecialIds, setSelectedSpecialIds] = useState<string[]>(() =>
    initialGroupType === "SPECIAL" && initialGroupId ? [initialGroupId] : [],
  );
  const [knownSpecialGroups, setKnownSpecialGroups] = useState<
    Record<string, SpecialGroupMeta>
  >({});
  const [groupPickerValue, setGroupPickerValue] = useState("");
  const [groupSearch, setGroupSearch] = useState("");
  const [selectedTiers, setSelectedTiers] = useState<TierSelectionMap>({});
  const [subjectId, setSubjectId] = useState(initialSubjectId);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const tierParams = useMemo(
    () =>
      Object.entries(selectedTiers)
        .filter(([, value]) => value !== "")
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([key, value]) => `${key}:${value}`),
    [selectedTiers],
  );

  const hierarchyQuery = useQuery({
    queryKey: queryKeys.academicHierarchy(),
    enabled: groupType === "ACADEMIC",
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
    queryKey: ["academic-groups", "tier-options", "start-session", tierParams],
    enabled: groupType === "ACADEMIC" && Boolean(hierarchyQuery.data),
    queryFn: async ({ signal }): Promise<TierLevelOptions[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups/tier-options", {
        params: {
          query: {
            ...(tierParams.length > 0 ? { tier: tierParams } : {}),
            lifecycle: "OPEN",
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
      return res.data.levels;
    },
  });

  const trimmedGroupSearch = groupSearch.trim();

  const openAcademicGroupsQuery = useQuery({
    queryKey: [
      "academic-groups",
      "open-for-start-session",
      tierParams,
      trimmedGroupSearch,
    ],
    enabled: groupType === "ACADEMIC",
    placeholderData: keepPreviousData,
    queryFn: async ({
      signal,
    }): Promise<{ items: AcademicGroup[]; totalCount: number }> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: {
          query: {
            ...(tierParams.length > 0 ? { tier: tierParams } : {}),
            lifecycle: "OPEN",
            ...(trimmedGroupSearch ? { q: trimmedGroupSearch } : {}),
            limit: PICKER_PAGE_LIMIT,
            offset: 0,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load open academic groups.",
        );
      }
      const items = res.data.items.filter((g) => g.lifecycle_state === "OPEN");
      return {
        items,
        totalCount: res.data.total_count ?? items.length,
      };
    },
  });

  const liveSessionsQuery = useQuery({
    queryKey: ["sessions", "live-for-conflict-check"],
    enabled: groupType === "ACADEMIC",
    queryFn: async ({ signal }): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: {
          query: {
            lifecycle_state: "LIVE",
            group_type: "ACADEMIC",
            limit: 100,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load live sessions for conflict checking.",
        );
      }
      return res.data.items;
    },
  });

  const openSpecialGroupsQuery = useQuery({
    queryKey: ["special-groups", "open-for-start-session", trimmedGroupSearch],
    enabled: groupType === "SPECIAL",
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }): Promise<SpecialGroup[]> => {
      const res = await apiClient.GET("/api/v1/special-groups", {
        params: {
          query: {
            lifecycle: "OPEN",
            ...(trimmedGroupSearch ? { q: trimmedGroupSearch } : {}),
            limit: PICKER_PAGE_LIMIT,
            offset: 0,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load open special groups.",
        );
      }
      return res.data.items.filter((g) => g.lifecycle_state === "OPEN");
    },
  });

  const selectedAcademicGroupIds = useMemo(() => {
    const ids = new Set<string>();
    for (const aud of selectedAudiences) {
      ids.add(aud.academic_group_id);
    }
    return Array.from(ids);
  }, [selectedAudiences]);

  const mappedSubjectsQuery = useQuery({
    queryKey: ["subjects", "mapped-to-groups", selectedAcademicGroupIds],
    enabled: groupType === "ACADEMIC" && selectedAcademicGroupIds.length > 0,
    queryFn: async ({ signal }): Promise<Subject[]> => {
      const lists = await Promise.all(
        selectedAcademicGroupIds.map(async (gid) => {
          const res = await apiClient.GET("/api/v1/subjects", {
            params: { query: { academic_group_id: gid } },
            signal,
          });
          if (res.error || !res.data) {
            throw toApiRequestError(
              res.response.status,
              res.error,
              "Unable to load mapped subjects.",
            );
          }
          return res.data.items;
        }),
      );
      const [firstList, ...restLists] = lists;
      if (!firstList) {
        return [];
      }
      let common = firstList;
      for (const nextList of restLists) {
        const nextIds = new Set(nextList.map((s) => s.id));
        common = common.filter((s) => nextIds.has(s.id));
      }
      return common;
    },
  });

  const specialSubjectsQuery = useQuery({
    queryKey: ["subjects", "for-special-session", viewerRole],
    enabled: groupType === "SPECIAL",
    queryFn: async ({ signal }): Promise<Subject[]> => {
      const res = await apiClient.GET(
        "/api/v1/subjects",
        viewerRole === "GUEST_INSTRUCTOR"
          ? { params: { query: { for_session_start: true } }, signal }
          : { signal },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load subjects.",
        );
      }
      return res.data.items;
    },
  });

  const handleExpandAcademicGroup = useCallback(
    (group: AcademicGroup) => {
      setKnownAcademicGroups((prev) =>
        prev[group.id] ? prev : { ...prev, [group.id]: group },
      );
      if (subBatchesByGroup[group.id] || loadingSubBatchesByGroup[group.id]) {
        return;
      }
      setLoadingSubBatchesByGroup((prev) => ({ ...prev, [group.id]: true }));
      setSubBatchErrorsByGroup((prev) => {
        if (!(group.id in prev)) return prev;
        const next = { ...prev };
        delete next[group.id];
        return next;
      });
      void queryClient
        .fetchQuery({
          queryKey: ["academic-group", group.slug, "sub-batches"],
          queryFn: async ({ signal }): Promise<AcademicSubBatch[]> => {
            const res = await apiClient.GET(
              "/api/v1/academic-groups/{slug}/sub-batches",
              { params: { path: { slug: group.slug } }, signal },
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
        })
        .then((items) => {
          setSubBatchesByGroup((prev) => ({ ...prev, [group.id]: items }));
        })
        .catch(() => {
          // Leave subBatchesByGroup[group.id] unset so re-expanding retries.
          setSubBatchErrorsByGroup((prev) => ({
            ...prev,
            [group.id]:
              "Unable to load sub-batches. Collapse and re-expand to retry.",
          }));
        })
        .finally(() => {
          setLoadingSubBatchesByGroup((prev) => ({
            ...prev,
            [group.id]: false,
          }));
        });
    },
    [loadingSubBatchesByGroup, queryClient, subBatchesByGroup],
  );

  const handleAudiencesChange = useCallback(
    (next: SessionAcademicAudienceInput[]) => {
      const currentItems = openAcademicGroupsQuery.data?.items ?? [];
      setKnownAcademicGroups((prev) => {
        let changed = false;
        const copy = { ...prev };
        for (const item of currentItems) {
          if (
            next.some((a) => a.academic_group_id === item.id) &&
            !copy[item.id]
          ) {
            copy[item.id] = item;
            changed = true;
          }
        }
        return changed ? copy : prev;
      });
      setSelectedAudiences(next);
      setSubjectId("");
    },
    [openAcademicGroupsQuery.data?.items],
  );

  const availableSpecialGroups = useMemo<SpecialGroupMeta[]>(
    () =>
      (openSpecialGroupsQuery.data ?? []).map((g) => ({
        id: g.id,
        slug: g.slug,
        label: g.name,
        hint: g.anchor_id,
      })),
    [openSpecialGroupsQuery.data],
  );

  const selectedSpecialSet = useMemo(
    () => new Set(selectedSpecialIds),
    [selectedSpecialIds],
  );

  const specialGroupOptions = useMemo<ComboboxOption[]>(
    () =>
      availableSpecialGroups
        .filter((g) => !selectedSpecialSet.has(g.id))
        .map((g) => ({ value: g.id, label: g.label, hint: g.hint })),
    [availableSpecialGroups, selectedSpecialSet],
  );

  const selectedSpecialDetails = useMemo(
    () =>
      selectedSpecialIds.map((id) => {
        const match =
          availableSpecialGroups.find((g) => g.id === id) ??
          knownSpecialGroups[id];
        return { id, label: match?.label ?? id };
      }),
    [availableSpecialGroups, knownSpecialGroups, selectedSpecialIds],
  );

  const subjectOptions = useMemo<ComboboxOption[]>(() => {
    const source =
      groupType === "ACADEMIC"
        ? (mappedSubjectsQuery.data ?? [])
        : (specialSubjectsQuery.data ?? []);
    return source.map((s) => ({
      value: s.id,
      label: `${s.subject_code} — ${s.name}`,
    }));
  }, [groupType, mappedSubjectsQuery.data, specialSubjectsQuery.data]);

  const handleGroupTypeChange = (nextType: SessionGroupType) => {
    setGroupType(nextType);
    setSelectedAudiences([]);
    setSelectedSpecialIds([]);
    setKnownSpecialGroups({});
    setGroupPickerValue("");
    setGroupSearch("");
    setSelectedTiers({});
    setSubjectId("");
    setErrorMessage(null);
  };

  const startSessionMutation = useMutation({
    mutationFn: async (trimmedTitle: string) => {
      const res = await apiClient.POST("/api/v1/sessions", {
        body:
          groupType === "ACADEMIC"
            ? {
                title: trimmedTitle,
                group_type: "ACADEMIC",
                subject_id: subjectId,
                audiences: selectedAudiences,
              }
            : {
                title: trimmedTitle,
                group_type: "SPECIAL",
                subject_id: subjectId ? subjectId : null,
                special_group_ids: selectedSpecialIds,
              },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to start teaching session.",
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      toast.success("Teaching session started.");
      void navigate(`/sessions/${created.slug}`);
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to start teaching session.",
      );
    },
  });

  const submitting = startSessionMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    const trimmedTitle = title.trim();
    if (!trimmedTitle) {
      setErrorMessage("Session title is required.");
      return;
    }
    if (groupType === "ACADEMIC" && selectedAudiences.length === 0) {
      setErrorMessage("Select at least one OPEN cohort or sub-batch.");
      return;
    }
    if (groupType === "SPECIAL" && selectedSpecialIds.length === 0) {
      setErrorMessage("Select at least one OPEN special group.");
      return;
    }
    if (groupType === "ACADEMIC" && !subjectId) {
      setErrorMessage("Select a mapped subject for this academic session.");
      return;
    }
    startSessionMutation.mutate(trimmedTitle);
  };

  return (
    <div className="mx-auto max-w-2xl space-y-6 p-4 sm:p-6">
      <div className="space-y-2 border-b border-border-hairline pb-4">
        <Link
          to="/sessions"
          className="inline-flex items-center gap-1.5 text-sm font-medium text-ink-muted hover:text-ink-strong"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to sessions</span>
        </Link>
        <h1 className="page-title text-2xl sm:text-3xl">
          Start teaching session
        </h1>
        <p className="text-sm text-ink-muted">
          Choose participating OPEN cohorts, sub-batches, or special groups and
          a subject to create a new session workspace.
        </p>
      </div>

      <div className="space-y-4 rounded-md border border-border-hairline bg-surface p-5 sm:p-6">
        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-1.5">
            <label
              htmlFor="new-session-group-type"
              className="block text-sm font-medium text-ink-strong"
            >
              Group type
            </label>
            <select
              id="new-session-group-type"
              value={groupType}
              onChange={(event) => {
                const value = event.target.value;
                if (value === "ACADEMIC" || value === "SPECIAL") {
                  handleGroupTypeChange(value);
                }
              }}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ACADEMIC">
                Academic cohorts &amp; sub-batches
              </option>
              <option value="SPECIAL">Special groups</option>
            </select>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="new-session-title"
              className="block text-sm font-medium text-ink-strong"
            >
              Session title
            </label>
            <input
              id="new-session-title"
              type="text"
              required
              value={title}
              onChange={(event) => setTitle(event.target.value)}
              placeholder="e.g. Week 3: Graph Traversal"
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted"
            />
          </div>

          {groupType === "ACADEMIC" ? (
            <>
              {hierarchyQuery.data && hierarchyQuery.data.levels.length > 0 ? (
                <PrefixFilterBar
                  levels={hierarchyQuery.data.levels}
                  tierOptions={tierOptionsQuery.data ?? []}
                  selectedTiers={selectedTiers}
                  onTierChange={(next) => setSelectedTiers(next)}
                  lifecycle="OPEN"
                  onLifecycleChange={() => {}}
                  searchQuery=""
                  onSearchQueryChange={() => {}}
                  totalResults={
                    openAcademicGroupsQuery.isPending
                      ? undefined
                      : openAcademicGroupsQuery.data?.totalCount
                  }
                  isLoading={openAcademicGroupsQuery.isPending}
                  compact={true}
                />
              ) : null}

              <AudienceTreePicker
                groups={openAcademicGroupsQuery.data?.items ?? []}
                knownGroupsById={knownAcademicGroups}
                subBatchesByGroup={subBatchesByGroup}
                loadingSubBatchesByGroup={loadingSubBatchesByGroup}
                subBatchErrorsByGroup={subBatchErrorsByGroup}
                value={selectedAudiences}
                onChange={handleAudiencesChange}
                onExpandGroup={handleExpandAcademicGroup}
                searchQuery={groupSearch}
                onSearchQueryChange={setGroupSearch}
                liveSessions={liveSessionsQuery.data ?? []}
                isLoading={openAcademicGroupsQuery.isFetching}
                disabled={submitting}
              />
            </>
          ) : (
            <div className="space-y-2">
              <Combobox
                id="new-session-group-picker"
                label="Participating open special groups"
                value={groupPickerValue}
                options={specialGroupOptions}
                onQueryChange={setGroupSearch}
                isLoading={openSpecialGroupsQuery.isFetching}
                onChange={(nextId) => {
                  if (nextId && !selectedSpecialSet.has(nextId)) {
                    const found = availableSpecialGroups.find(
                      (g) => g.id === nextId,
                    );
                    if (found) {
                      setKnownSpecialGroups((prev) => ({
                        ...prev,
                        [nextId]: found,
                      }));
                    }
                    setSelectedSpecialIds((prev) => [...prev, nextId]);
                    setGroupPickerValue("");
                  }
                }}
                placeholder="Search open special groups to add..."
                emptyText="No open special groups available"
              />

              {selectedSpecialDetails.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {selectedSpecialDetails.map((grp) => (
                    <span
                      key={grp.id}
                      className="inline-flex items-center gap-1.5 rounded-sm border border-primary/40 bg-surface-tint px-3 py-1 text-sm font-medium text-primary-hover"
                    >
                      <span>{grp.label}</span>
                      <button
                        type="button"
                        aria-label={`Remove ${grp.label}`}
                        onClick={() => {
                          setSelectedSpecialIds((prev) =>
                            prev.filter((id) => id !== grp.id),
                          );
                        }}
                        className="inline-flex h-5 w-5 items-center justify-center rounded-xs text-ink-muted hover:text-status-red-text"
                      >
                        <X className="h-3.5 w-3.5" aria-hidden="true" />
                      </button>
                    </span>
                  ))}
                </div>
              ) : null}
            </div>
          )}

          {groupType === "ACADEMIC" ? (
            <Combobox
              id="new-session-subject"
              label="Subject"
              value={subjectId}
              options={subjectOptions}
              onChange={setSubjectId}
              disabled={selectedAcademicGroupIds.length === 0}
              placeholder={
                selectedAcademicGroupIds.length === 0
                  ? "Select an OPEN cohort first"
                  : "Search mapped subjects..."
              }
              helperText={
                selectedAcademicGroupIds.length === 0
                  ? "Select at least one OPEN academic cohort or sub-batch to load mapped subjects."
                  : subjectOptions.length === 0 &&
                      !mappedSubjectsQuery.isFetching
                    ? "No mapped subjects shared across selected cohorts."
                    : undefined
              }
              required={true}
            />
          ) : (
            <Combobox
              id="new-session-subject"
              label="Subject (optional)"
              value={subjectId}
              options={subjectOptions}
              onChange={setSubjectId}
              clearable={true}
              placeholder="Search subjects (optional)..."
              helperText={
                specialSubjectsQuery.isError
                  ? "Optional. Leave blank if this special session has no subject tag."
                  : "Optional. Tag a subject or leave blank."
              }
              required={false}
            />
          )}

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            <Button variant="outline" asChild disabled={submitting}>
              <Link to="/sessions">Cancel</Link>
            </Button>
            <Button type="submit" disabled={submitting}>
              {submitting ? "Starting..." : "Start session"}
            </Button>
          </div>
        </form>
      </div>
    </div>
  );
}
