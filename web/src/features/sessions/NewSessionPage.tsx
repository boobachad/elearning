import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { ArrowLeft, X } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicHierarchyResponse,
  type AcademicSubBatch,
  ApiRequestError,
  apiClient,
  type SessionGroupType,
  type SpecialGroup,
  type Subject,
  type TierLevelOptions,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { AlertBanner } from "@/components/AlertBanner";
import {
  PrefixFilterBar,
  type TierSelectionMap,
} from "@/components/PrefixFilterBar";
import { Button } from "@/components/ui/button";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";

interface GroupMeta {
  id: string;
  slug: string;
  label: string;
  hint: string;
}

const PICKER_PAGE_LIMIT = 50;

/** Full-page route to start a new teaching session for route /sessions/new. */
export function NewSessionPage() {
  const navigate = useNavigate();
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
  const [selectedGroupIds, setSelectedGroupIds] = useState<string[]>(() =>
    initialGroupId ? [initialGroupId] : [],
  );
  const [knownGroups, setKnownGroups] = useState<Record<string, GroupMeta>>({});
  const [groupPickerValue, setGroupPickerValue] = useState("");
  const [groupSearch, setGroupSearch] = useState("");
  const [selectedTiers, setSelectedTiers] = useState<TierSelectionMap>({});
  const [subBatchId, setSubBatchId] = useState("");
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
    queryKey: ["academic-hierarchy"],
    enabled: groupType === "ACADEMIC",
    queryFn: async (): Promise<AcademicHierarchyResponse> => {
      const res = await apiClient.GET("/api/v1/academic-hierarchy");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic hierarchy.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const tierOptionsQuery = useQuery({
    queryKey: ["academic-groups", "tier-options", "start-session", tierParams],
    enabled: groupType === "ACADEMIC" && Boolean(hierarchyQuery.data),
    queryFn: async (): Promise<TierLevelOptions[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups/tier-options", {
        params: {
          query: {
            ...(tierParams.length > 0 ? { tier: tierParams } : {}),
            lifecycle: "OPEN",
          },
        },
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
    retry: false,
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
          "Unable to load OPEN academic groups.",
        );
      }
      const items = res.data.items.filter((g) => g.lifecycle_state === "OPEN");
      return {
        items,
        totalCount: res.data.total_count ?? items.length,
      };
    },
    retry: false,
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
          "Unable to load OPEN special groups.",
        );
      }
      return res.data.items.filter((g) => g.lifecycle_state === "OPEN");
    },
    retry: false,
  });

  const availableGroups = useMemo<GroupMeta[]>(() => {
    if (groupType === "ACADEMIC") {
      return (openAcademicGroupsQuery.data?.items ?? []).map((g) => ({
        id: g.id,
        slug: g.slug,
        label: g.label,
        hint: g.anchor_id,
      }));
    }
    return (openSpecialGroupsQuery.data ?? []).map((g) => ({
      id: g.id,
      slug: g.slug,
      label: g.name,
      hint: g.anchor_id,
    }));
  }, [
    groupType,
    openAcademicGroupsQuery.data?.items,
    openSpecialGroupsQuery.data,
  ]);

  const mappedSubjectsQuery = useQuery({
    queryKey: ["subjects", "mapped-to-groups", selectedGroupIds],
    enabled: groupType === "ACADEMIC" && selectedGroupIds.length > 0,
    queryFn: async (): Promise<Subject[]> => {
      const lists = await Promise.all(
        selectedGroupIds.map(async (gid) => {
          const res = await apiClient.GET("/api/v1/subjects", {
            params: { query: { academic_group_id: gid } },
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
    retry: false,
  });

  const specialSubjectsQuery = useQuery({
    queryKey: ["subjects", "for-special-session", viewerRole],
    enabled: groupType === "SPECIAL",
    queryFn: async (): Promise<Subject[]> => {
      const res = await apiClient.GET(
        "/api/v1/subjects",
        viewerRole === "GUEST_INSTRUCTOR"
          ? { params: { query: { for_session_start: true } } }
          : undefined,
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
    retry: false,
  });

  const selectedSet = useMemo(
    () => new Set(selectedGroupIds),
    [selectedGroupIds],
  );

  const singleAcademicGroupId =
    groupType === "ACADEMIC" && selectedGroupIds.length === 1
      ? selectedGroupIds[0]
      : null;

  const singleAcademicGroupSlug = useMemo(() => {
    if (!singleAcademicGroupId) {
      return null;
    }
    const match =
      availableGroups.find((g) => g.id === singleAcademicGroupId) ??
      knownGroups[singleAcademicGroupId];
    return match?.slug ?? null;
  }, [availableGroups, knownGroups, singleAcademicGroupId]);

  const subBatchesQuery = useQuery({
    queryKey: ["academic-group", singleAcademicGroupSlug, "sub-batches"],
    enabled: Boolean(singleAcademicGroupSlug),
    queryFn: async (): Promise<AcademicSubBatch[]> => {
      if (!singleAcademicGroupSlug) {
        return [];
      }
      const res = await apiClient.GET(
        "/api/v1/academic-groups/{slug}/sub-batches",
        { params: { path: { slug: singleAcademicGroupSlug } } },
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
    retry: false,
  });

  const subBatchOptions = useMemo<ComboboxOption[]>(
    () =>
      (subBatchesQuery.data ?? []).map((sb) => ({
        value: sb.id,
        label: sb.name,
        hint: `${sb.active_student_count} active`,
      })),
    [subBatchesQuery.data],
  );

  const groupOptions = useMemo<ComboboxOption[]>(
    () =>
      availableGroups
        .filter((g) => !selectedSet.has(g.id))
        .map((g) => ({ value: g.id, label: g.label, hint: g.hint })),
    [availableGroups, selectedSet],
  );

  const selectedGroupDetails = useMemo(
    () =>
      selectedGroupIds.map((id) => {
        const match =
          availableGroups.find((g) => g.id === id) ?? knownGroups[id];
        return { id, label: match?.label ?? id };
      }),
    [availableGroups, knownGroups, selectedGroupIds],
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
    setSelectedGroupIds([]);
    setKnownGroups({});
    setGroupPickerValue("");
    setGroupSearch("");
    setSelectedTiers({});
    setSubBatchId("");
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
                academic_group_ids: selectedGroupIds,
                sub_batch_id:
                  selectedGroupIds.length === 1 && subBatchId
                    ? subBatchId
                    : null,
              }
            : {
                title: trimmedTitle,
                group_type: "SPECIAL",
                subject_id: subjectId ? subjectId : null,
                special_group_ids: selectedGroupIds,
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
    if (selectedGroupIds.length === 0) {
      setErrorMessage("Select at least one OPEN participating group.");
      return;
    }
    if (groupType === "ACADEMIC" && !subjectId) {
      setErrorMessage("Select a mapped subject for this academic session.");
      return;
    }
    startSessionMutation.mutate(trimmedTitle);
  };

  return (
    <div className="mx-auto max-w-2xl space-y-6 p-6">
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
          Choose participating OPEN groups and a subject to create a new session
          workspace.
        </p>
      </div>

      <div className="space-y-4 rounded-md border border-border-hairline bg-surface p-6">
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
              <option value="ACADEMIC">Academic groups</option>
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

          {groupType === "ACADEMIC" &&
          hierarchyQuery.data &&
          hierarchyQuery.data.levels.length > 0 ? (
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

          <div className="space-y-2">
            <Combobox
              id="new-session-group-picker"
              label={
                groupType === "ACADEMIC"
                  ? "Participating OPEN academic groups"
                  : "Participating OPEN special groups"
              }
              value={groupPickerValue}
              options={groupOptions}
              onQueryChange={setGroupSearch}
              isLoading={
                groupType === "ACADEMIC"
                  ? openAcademicGroupsQuery.isFetching
                  : openSpecialGroupsQuery.isFetching
              }
              onChange={(nextId) => {
                if (nextId && !selectedSet.has(nextId)) {
                  const found = availableGroups.find((g) => g.id === nextId);
                  if (found) {
                    setKnownGroups((prev) => ({ ...prev, [nextId]: found }));
                  }
                  setSelectedGroupIds((prev) => [...prev, nextId]);
                  setGroupPickerValue("");
                  if (groupType === "ACADEMIC") {
                    setSubBatchId("");
                    setSubjectId("");
                  }
                }
              }}
              placeholder="Search OPEN groups to add..."
              emptyText="No OPEN groups available"
            />

            {selectedGroupDetails.length > 0 ? (
              <div className="flex flex-wrap gap-2">
                {selectedGroupDetails.map((grp) => (
                  <span
                    key={grp.id}
                    className={
                      selectedGroupDetails.length === 1
                        ? "inline-flex items-center gap-1.5 rounded-sm border border-primary bg-surface-tint px-3.5 py-1.5 text-sm font-semibold text-primary-hover"
                        : "inline-flex items-center gap-1.5 rounded-sm border border-border-hairline bg-surface-muted px-3 py-1 text-sm font-medium text-ink-strong"
                    }
                  >
                    <span>{grp.label}</span>
                    <button
                      type="button"
                      aria-label={`Remove ${grp.label}`}
                      onClick={() => {
                        setSelectedGroupIds((prev) =>
                          prev.filter((id) => id !== grp.id),
                        );
                        if (groupType === "ACADEMIC") {
                          setSubBatchId("");
                          setSubjectId("");
                        }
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

          {groupType === "ACADEMIC" && selectedGroupIds.length === 1 ? (
            <Combobox
              id="new-session-sub-batch"
              label="Sub-batch (optional)"
              value={subBatchId}
              options={subBatchOptions}
              onChange={setSubBatchId}
              clearable={true}
              placeholder="Whole cohort (all students)"
              emptyText="No sub-batches defined for this cohort"
              helperText={
                subBatchOptions.length === 0 && !subBatchesQuery.isFetching
                  ? "No sub-batches defined for this cohort. Session will include all students."
                  : "Optional. Target one sub-batch or leave blank for the whole cohort."
              }
              required={false}
            />
          ) : null}

          {groupType === "ACADEMIC" ? (
            <Combobox
              id="new-session-subject"
              label="Subject"
              value={subjectId}
              options={subjectOptions}
              onChange={setSubjectId}
              disabled={selectedGroupIds.length === 0}
              placeholder={
                selectedGroupIds.length === 0
                  ? "Select an OPEN group first"
                  : "Search mapped subjects..."
              }
              helperText={
                selectedGroupIds.length === 0
                  ? "Select at least one OPEN academic group to load mapped subjects."
                  : subjectOptions.length === 0 &&
                      !mappedSubjectsQuery.isFetching
                    ? "No mapped subjects shared across selected groups."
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
