import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { type FormEvent, useMemo, useReducer, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import { useShallow } from "zustand/shallow";
import type { WorkspaceSummaryResponse } from "@/api/client";
import {
  type AcademicGroup,
  type AcademicHierarchyResponse,
  ApiRequestError,
  apiClient,
  type PersonSummary,
  type Subject,
  toApiRequestError,
} from "@/api/client";
import type { components } from "@/api/schema";
import { useAuth } from "@/auth/AuthProvider";
import { AlertBanner } from "@/components/AlertBanner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { AssignInstructorsPanel } from "@/features/groups/bulk-actions/AssignInstructorsPanel";
import { CloseTermsPanel } from "@/features/groups/bulk-actions/CloseTermsPanel";
import { MapSubjectsPanel } from "@/features/groups/bulk-actions/MapSubjectsPanel";
import { PromoteConcludePanel } from "@/features/groups/bulk-actions/PromoteConcludePanel";
import {
  type BulkActionMode,
  type CohortRosterState,
  type ExcludedStudentChip,
  formatCountNoun,
  suggestNextTermValue,
} from "@/features/groups/bulk-actions/summaryGateHelpers";
import { formatBasketGroupLabel } from "@/lib/academicGroups";
import { nowDateTimeLocal, toIsoDateTime } from "@/lib/date";
import { useSelectionBasketStore } from "@/stores/useSelectionBasketStore";

type BulkPromotePreviewResponse =
  components["schemas"]["BulkPromotePreviewResponse"];
type BulkPromoteResponse = components["schemas"]["BulkPromoteResponse"];
type BulkConcludePreviewResponse =
  components["schemas"]["BulkConcludePreviewResponse"];
type BulkConcludeResponse = components["schemas"]["BulkConcludeResponse"];

const PEOPLE_PICKER_LIMIT = 50;

const VALID_MODES: ReadonlyArray<BulkActionMode> = [
  "close-terms",
  "map-subjects",
  "assign-instructors",
  "promote-cohorts",
  "conclude-cohorts",
];

function parseBulkMode(raw: string | null): BulkActionMode {
  const matched = VALID_MODES.find((mode) => mode === raw);
  return matched ?? "close-terms";
}

interface BulkWorkflowState {
  closeNow: boolean;
  effectiveTo: string;
  selectedSubjectIds: string[];
  subjectSearch: string;
  selectedInstructorIds: string[];
  instructorSearch: string;
  effectiveAt: string;
  targetEffectiveFrom: string;
  targetEffectiveTo: string;
  closeSourceGroups: boolean;
  sourceCloseDateOverride: string | null;
  confirmAutoCreate: boolean;
  tierValueEdits: Record<string, string>;
  overrideKey: string;
  overrideValue: string;
  tierOverrides: Record<string, string | null>;
  excludedStudents: Map<string, ExcludedStudentChip>;
  expandedCohortSlugs: Set<string>;
  cohortRosters: Record<string, CohortRosterState>;
  studentSearch: string;
  promoteResult: BulkPromoteResponse | null;
  concludeResult: BulkConcludeResponse | null;
  errorMessage: string | null;
}

type BulkWorkflowAction =
  | { type: "SET_CLOSE_NOW"; value: boolean }
  | { type: "SET_EFFECTIVE_TO"; value: string }
  | { type: "SET_SUBJECT_SEARCH"; value: string }
  | { type: "TOGGLE_SUBJECT"; id: string }
  | { type: "SET_INSTRUCTOR_SEARCH"; value: string }
  | { type: "TOGGLE_INSTRUCTOR"; id: string }
  | { type: "SET_EFFECTIVE_AT"; value: string }
  | { type: "SET_TARGET_EFFECTIVE_FROM"; value: string }
  | { type: "SET_TARGET_EFFECTIVE_TO"; value: string }
  | { type: "SET_CLOSE_SOURCE_GROUPS"; value: boolean }
  | { type: "SET_SOURCE_CLOSE_DATE"; value: string | null }
  | { type: "SET_CONFIRM_AUTO_CREATE"; value: boolean }
  | { type: "EDIT_TIER_VALUE"; sourceValue: string; nextValue: string }
  | { type: "SET_OVERRIDE_KEY"; value: string }
  | { type: "SET_OVERRIDE_VALUE"; value: string }
  | { type: "APPLY_OVERRIDE" }
  | { type: "REMOVE_OVERRIDE"; key: string }
  | { type: "TOGGLE_EXCLUDED_STUDENT"; student: ExcludedStudentChip }
  | { type: "TOGGLE_COHORT_EXPANDED"; slug: string }
  | { type: "SET_COHORT_ROSTER"; slug: string; roster: CohortRosterState }
  | { type: "SET_STUDENT_SEARCH"; value: string }
  | { type: "SET_PROMOTE_RESULT"; result: BulkPromoteResponse }
  | { type: "SET_CONCLUDE_RESULT"; result: BulkConcludeResponse }
  | { type: "SET_ERROR"; message: string | null }
  | { type: "RESET_FOR_MODE" };

function createInitialState(): BulkWorkflowState {
  return {
    closeNow: true,
    effectiveTo: "",
    selectedSubjectIds: [],
    subjectSearch: "",
    selectedInstructorIds: [],
    instructorSearch: "",
    effectiveAt: nowDateTimeLocal(),
    targetEffectiveFrom: "",
    targetEffectiveTo: "",
    closeSourceGroups: false,
    sourceCloseDateOverride: null,
    confirmAutoCreate: false,
    tierValueEdits: {},
    overrideKey: "",
    overrideValue: "",
    tierOverrides: {},
    excludedStudents: new Map(),
    expandedCohortSlugs: new Set(),
    cohortRosters: {},
    studentSearch: "",
    promoteResult: null,
    concludeResult: null,
    errorMessage: null,
  };
}

function bulkWorkflowReducer(
  state: BulkWorkflowState,
  action: BulkWorkflowAction,
): BulkWorkflowState {
  switch (action.type) {
    case "SET_CLOSE_NOW":
      return { ...state, closeNow: action.value, errorMessage: null };
    case "SET_EFFECTIVE_TO":
      return { ...state, effectiveTo: action.value };
    case "SET_SUBJECT_SEARCH":
      return { ...state, subjectSearch: action.value };
    case "TOGGLE_SUBJECT":
      return {
        ...state,
        selectedSubjectIds: state.selectedSubjectIds.includes(action.id)
          ? state.selectedSubjectIds.filter((item) => item !== action.id)
          : [...state.selectedSubjectIds, action.id],
      };
    case "SET_INSTRUCTOR_SEARCH":
      return { ...state, instructorSearch: action.value };
    case "TOGGLE_INSTRUCTOR":
      return {
        ...state,
        selectedInstructorIds: state.selectedInstructorIds.includes(action.id)
          ? state.selectedInstructorIds.filter((item) => item !== action.id)
          : [...state.selectedInstructorIds, action.id],
      };
    case "SET_EFFECTIVE_AT":
      return { ...state, effectiveAt: action.value };
    case "SET_TARGET_EFFECTIVE_FROM":
      return { ...state, targetEffectiveFrom: action.value };
    case "SET_TARGET_EFFECTIVE_TO":
      return { ...state, targetEffectiveTo: action.value };
    case "SET_CLOSE_SOURCE_GROUPS":
      return { ...state, closeSourceGroups: action.value };
    case "SET_SOURCE_CLOSE_DATE":
      return { ...state, sourceCloseDateOverride: action.value };
    case "SET_CONFIRM_AUTO_CREATE":
      return { ...state, confirmAutoCreate: action.value };
    case "EDIT_TIER_VALUE":
      return {
        ...state,
        tierValueEdits: {
          ...state.tierValueEdits,
          [action.sourceValue]: action.nextValue,
        },
      };
    case "SET_OVERRIDE_KEY":
      return { ...state, overrideKey: action.value };
    case "SET_OVERRIDE_VALUE":
      return { ...state, overrideValue: action.value };
    case "APPLY_OVERRIDE": {
      const k = state.overrideKey.trim();
      if (!k) return state;
      return {
        ...state,
        tierOverrides: {
          ...state.tierOverrides,
          [k]: state.overrideValue.trim() || null,
        },
        overrideKey: "",
        overrideValue: "",
      };
    }
    case "REMOVE_OVERRIDE": {
      const next = Object.fromEntries(
        Object.entries(state.tierOverrides).filter(([k]) => k !== action.key),
      );
      return { ...state, tierOverrides: next };
    }
    case "TOGGLE_EXCLUDED_STUDENT": {
      const next = new Map(state.excludedStudents);
      if (next.has(action.student.id)) next.delete(action.student.id);
      else next.set(action.student.id, action.student);
      return { ...state, excludedStudents: next };
    }
    case "TOGGLE_COHORT_EXPANDED": {
      const next = new Set(state.expandedCohortSlugs);
      if (next.has(action.slug)) next.delete(action.slug);
      else next.add(action.slug);
      return { ...state, expandedCohortSlugs: next };
    }
    case "SET_COHORT_ROSTER":
      return {
        ...state,
        cohortRosters: { ...state.cohortRosters, [action.slug]: action.roster },
      };
    case "SET_STUDENT_SEARCH":
      return { ...state, studentSearch: action.value };
    case "SET_PROMOTE_RESULT":
      return { ...state, promoteResult: action.result };
    case "SET_CONCLUDE_RESULT":
      return { ...state, concludeResult: action.result };
    case "SET_ERROR":
      return { ...state, errorMessage: action.message };
    case "RESET_FOR_MODE":
      return { ...createInitialState() };
  }
}

/** Full-page bulk-action workflow promoted from SummaryGateModal for route /groups/bulk-actions. */
export function BulkActionsPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { person } = useAuth();
  const [searchParams, setSearchParams] = useSearchParams();
  const [showAllTargets, setShowAllTargets] = useState(false);
  const [confirmDestructiveOpen, setConfirmDestructiveOpen] = useState(false);
  const mode = parseBulkMode(searchParams.get("mode"));

  const { groupsById, syncResolved, clearBasket } = useSelectionBasketStore(
    useShallow((s) => ({
      groupsById: s.groupsById,
      syncResolved: s.syncResolved,
      clearBasket: s.clear,
    })),
  );
  const items = useMemo(() => Object.values(groupsById), [groupsById]);

  const [state, dispatch] = useReducer(
    bulkWorkflowReducer,
    undefined,
    createInitialState,
  );

  const trimmedInstructorSearch = state.instructorSearch.trim();
  const isCohortLifecycleMode =
    mode === "promote-cohorts" || mode === "conclude-cohorts";

  const stagedIds = useMemo(
    () => items.map((g) => g.id).sort((a, b) => a.localeCompare(b)),
    [items],
  );
  const stagedIdsKey = stagedIds.join(",");

  useQuery({
    queryKey: [
      "academic-groups",
      "selection-resolve",
      person?.id,
      stagedIdsKey,
    ],
    enabled: stagedIds.length > 0,
    staleTime: 15_000,
    queryFn: async ({ signal }): Promise<AcademicGroup[] | null> => {
      try {
        const res = await apiClient.POST("/api/v1/academic-groups/resolve", {
          body: { academic_group_ids: stagedIds },
          signal,
        });
        if (res.error || !res.data) {
          return null;
        }
        const currentById = useSelectionBasketStore.getState().groupsById;
        const resolvedById = new Map(res.data.items.map((g) => [g.id, g]));
        const missingSet = new Set(res.data.missing_ids);
        const merged: AcademicGroup[] = [];
        let changed = missingSet.size > 0;
        for (const [id, current] of Object.entries(currentById)) {
          if (missingSet.has(id)) {
            changed = true;
            continue;
          }
          const fresh = resolvedById.get(id);
          if (
            fresh &&
            (fresh.lifecycle_state !== current.lifecycle_state ||
              fresh.effective_from !== current.effective_from ||
              fresh.effective_to !== current.effective_to ||
              fresh.closed_at !== current.closed_at ||
              fresh.active_student_count !== current.active_student_count ||
              fresh.label !== current.label)
          ) {
            changed = true;
            merged.push(fresh);
          } else {
            merged.push(current);
          }
        }
        if (changed) {
          syncResolved(merged);
        }
        return res.data.items;
      } catch {
        return null;
      }
    },
  });

  const workspaceSummaryQuery = useQuery({
    queryKey: ["workspace-summary", person?.id, person?.active_role],
    enabled:
      items.length > 0 && (mode === "close-terms" || isCohortLifecycleMode),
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

  const businessToday = workspaceSummaryQuery.data?.business_today ?? "";
  const sourceCloseDate = state.sourceCloseDateOverride ?? businessToday;

  const subjectsQuery = useQuery({
    queryKey: ["subjects", "basket-gate"],
    enabled: items.length > 0 && mode === "map-subjects",
    queryFn: async ({ signal }): Promise<Subject[]> => {
      const res = await apiClient.GET("/api/v1/subjects", { signal });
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

  const instructorsQuery = useQuery({
    queryKey: [
      "people",
      "guest-instructors",
      "basket-gate",
      trimmedInstructorSearch,
    ],
    enabled: items.length > 0 && mode === "assign-instructors",
    queryFn: async ({ signal }): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            status: "ACTIVE",
            role: "GUEST_INSTRUCTOR",
            ...(trimmedInstructorSearch ? { q: trimmedInstructorSearch } : {}),
            limit: PEOPLE_PICKER_LIMIT,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load guest instructors.",
        );
      }
      return res.data.items;
    },
  });

  const hierarchyQuery = useQuery({
    queryKey: ["academic-hierarchy", "basket-gate"],
    enabled: items.length > 0 && mode === "promote-cohorts",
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

  const intakeTierKey = useMemo(
    () =>
      (hierarchyQuery.data?.levels ?? []).find(
        (lvl) => lvl.tier_role === "INTAKE",
      )?.key,
    [hierarchyQuery.data],
  );

  const termTier = useMemo(
    () =>
      (hierarchyQuery.data?.levels ?? []).find(
        (lvl) => lvl.tier_role === "TERM",
      ) ?? null,
    [hierarchyQuery.data],
  );

  const sourceTermValues = useMemo(() => {
    if (!termTier) return [];
    const seen = new Set<string>();
    const values: string[] = [];
    for (const grp of items) {
      const raw = grp.tiers?.[termTier.key];
      if (typeof raw === "string" && raw.trim().length > 0) {
        const trimmed = raw.trim();
        if (!seen.has(trimmed)) {
          seen.add(trimmed);
          values.push(trimmed);
        }
      }
    }
    return values;
  }, [items, termTier]);

  const resolvedTierValueMap = useMemo(() => {
    const mapping: Record<string, string> = {};
    for (const val of sourceTermValues) {
      const edited = state.tierValueEdits[val];
      mapping[val] = edited !== undefined ? edited : suggestNextTermValue(val);
    }
    return mapping;
  }, [sourceTermValues, state.tierValueEdits]);

  const submittedTierValueMap = useMemo(() => {
    const mapping: Record<string, string> = {};
    for (const [srcVal, dstVal] of Object.entries(resolvedTierValueMap)) {
      const trimmed = dstVal.trim();
      if (trimmed.length > 0) mapping[srcVal] = trimmed;
    }
    return mapping;
  }, [resolvedTierValueMap]);

  const excludedStudentIds = useMemo(
    () => [...state.excludedStudents.keys()],
    [state.excludedStudents],
  );

  const studentSearchQuery = useQuery({
    queryKey: ["people", "students", "basket-gate", state.studentSearch.trim()],
    enabled:
      items.length > 0 &&
      isCohortLifecycleMode &&
      state.studentSearch.trim().length > 0,
    queryFn: async ({ signal }): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            status: "ACTIVE",
            role: "STUDENT",
            q: state.studentSearch.trim(),
            limit: PEOPLE_PICKER_LIMIT,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to search students.",
        );
      }
      return res.data.items;
    },
  });

  const promotePreviewQuery = useQuery({
    queryKey: [
      "academic-groups",
      "bulk-promote-preview",
      items.map((g) => g.id),
      termTier?.key ?? null,
      submittedTierValueMap,
      state.tierOverrides,
      state.effectiveAt,
      state.targetEffectiveFrom,
      state.targetEffectiveTo,
      excludedStudentIds,
      state.closeSourceGroups,
      sourceCloseDate,
    ],
    enabled:
      mode === "promote-cohorts" &&
      items.length > 0 &&
      !state.promoteResult &&
      !hierarchyQuery.isPending,
    queryFn: async ({ signal }): Promise<BulkPromotePreviewResponse> => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-promote/preview",
        {
          body: {
            source_group_ids: items.map((g) => g.id),
            ...(termTier
              ? {
                  tier_value_map: {
                    tier_key: termTier.key,
                    mapping: submittedTierValueMap,
                  },
                }
              : {}),
            ...(Object.keys(state.tierOverrides).length > 0
              ? { tier_overrides: state.tierOverrides }
              : {}),
            effective_at: toIsoDateTime(state.effectiveAt),
            ...(state.targetEffectiveFrom
              ? { target_effective_from: state.targetEffectiveFrom }
              : {}),
            ...(state.targetEffectiveTo
              ? { target_effective_to: state.targetEffectiveTo }
              : {}),
            ...(excludedStudentIds.length > 0
              ? { excluded_student_ids: excludedStudentIds }
              : {}),
            close_source_groups: state.closeSourceGroups,
            ...(state.closeSourceGroups && sourceCloseDate
              ? { source_close_date: sourceCloseDate }
              : {}),
          },
          signal,
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to preview cohort promotion.",
        );
      }
      return res.data;
    },
    placeholderData: (prev) => prev,
  });

  const concludePreviewQuery = useQuery({
    queryKey: [
      "academic-groups",
      "bulk-conclude-preview",
      items.map((g) => g.id),
      state.effectiveAt,
      excludedStudentIds,
      state.closeSourceGroups,
      sourceCloseDate,
    ],
    enabled:
      mode === "conclude-cohorts" && items.length > 0 && !state.concludeResult,
    queryFn: async ({ signal }): Promise<BulkConcludePreviewResponse> => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-conclude/preview",
        {
          body: {
            source_group_ids: items.map((g) => g.id),
            effective_at: toIsoDateTime(state.effectiveAt),
            ...(excludedStudentIds.length > 0
              ? { excluded_student_ids: excludedStudentIds }
              : {}),
            close_source_groups: state.closeSourceGroups,
            ...(state.closeSourceGroups && sourceCloseDate
              ? { source_close_date: sourceCloseDate }
              : {}),
          },
          signal,
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to preview cohort conclusion.",
        );
      }
      return res.data;
    },
    placeholderData: (prev) => prev,
  });

  const toggleCohortRoster = async (slug: string) => {
    dispatch({ type: "TOGGLE_COHORT_EXPANDED", slug });
    if (
      state.cohortRosters[slug]?.members.length ||
      state.cohortRosters[slug]?.loading
    ) {
      return;
    }
    dispatch({
      type: "SET_COHORT_ROSTER",
      slug,
      roster: { loading: true, error: null, members: [] },
    });
    try {
      const res = await apiClient.GET("/api/v1/academic-groups/{slug}/roster", {
        params: { path: { slug } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load cohort roster.",
        );
      }
      dispatch({
        type: "SET_COHORT_ROSTER",
        slug,
        roster: {
          loading: false,
          error: null,
          members: res.data.members.filter((m) => m.is_active),
        },
      });
    } catch (err) {
      dispatch({
        type: "SET_COHORT_ROSTER",
        slug,
        roster: {
          loading: false,
          error:
            err instanceof ApiRequestError
              ? err.message
              : "Unable to load cohort roster.",
          members: [],
        },
      });
    }
  };

  const openGroups = useMemo(
    () => items.filter((g) => g.lifecycle_state === "OPEN"),
    [items],
  );
  const openWithActiveStudents = useMemo(
    () => openGroups.filter((g) => g.active_student_count > 0),
    [openGroups],
  );
  const totalOpenActiveStudents = useMemo(
    () =>
      openWithActiveStudents.reduce(
        (sum, g) => sum + g.active_student_count,
        0,
      ),
    [openWithActiveStudents],
  );
  const closedCount = useMemo(
    () => items.filter((g) => g.lifecycle_state === "CLOSED").length,
    [items],
  );
  const notStartedCount = useMemo(
    () => items.filter((g) => g.lifecycle_state === "NOT_STARTED").length,
    [items],
  );

  const selectedSubjects = useMemo(() => {
    const selectedSet = new Set(state.selectedSubjectIds);
    return (subjectsQuery.data ?? []).filter((s) => selectedSet.has(s.id));
  }, [state.selectedSubjectIds, subjectsQuery.data]);

  const filteredSubjects = useMemo(() => {
    const list = subjectsQuery.data ?? [];
    const q = state.subjectSearch.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (s) =>
        s.subject_code.toLowerCase().includes(q) ||
        s.name.toLowerCase().includes(q),
    );
  }, [state.subjectSearch, subjectsQuery.data]);

  const filteredInstructors = useMemo(() => {
    const list = instructorsQuery.data ?? [];
    const q = trimmedInstructorSearch.toLowerCase();
    if (!q) return list;
    return list.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.email.toLowerCase().includes(q) ||
        (p.employee_id?.toLowerCase().includes(q) ?? false),
    );
  }, [instructorsQuery.data, trimmedInstructorSearch]);

  const refreshStagedSelection = async () => {
    const ids = Object.keys(useSelectionBasketStore.getState().groupsById);
    if (ids.length === 0) {
      return;
    }
    try {
      const res = await apiClient.POST("/api/v1/academic-groups/resolve", {
        body: { academic_group_ids: ids },
      });
      if (!res.error && res.data) {
        syncResolved(res.data.items);
      }
    } catch {
      // Keep current selection if resolve fails.
    }
  };

  const invalidateGroups = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["academic-groups"] }),
      queryClient.invalidateQueries({ queryKey: ["academic-group"] }),
      queryClient.invalidateQueries({ queryKey: ["workspace-summary"] }),
      queryClient.invalidateQueries({ queryKey: ["subjects"] }),
      queryClient.invalidateQueries({ queryKey: ["academic-hierarchy"] }),
      queryClient.invalidateQueries({ queryKey: ["people"] }),
    ]);
  };

  const handleStageTargetGroups = (targetGroups: AcademicGroup[]) => {
    syncResolved(targetGroups);
    void navigate("/groups");
  };

  const bulkCloseMutation = useMutation({
    mutationFn: async (groupIds: string[]) => {
      const res = await apiClient.POST("/api/v1/academic-groups/bulk-close", {
        body: {
          academic_group_ids: groupIds,
          close_now: state.closeNow,
          ...(state.effectiveTo ? { effective_to: state.effectiveTo } : {}),
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to close selected groups.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(
        `Closed ${formatCountNoun(data.updated_count, "group", "groups")}.`,
      );
      await invalidateGroups();
      clearBasket();
      void navigate("/groups");
    },
    onError: (err) => {
      dispatch({
        type: "SET_ERROR",
        message:
          err instanceof ApiRequestError
            ? err.message
            : "Unable to complete bulk action.",
      });
    },
  });

  const bulkMapSubjectsMutation = useMutation({
    mutationFn: async (groupIds: string[]) => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-map-subjects",
        {
          body: {
            subject_ids: state.selectedSubjectIds,
            academic_group_ids: groupIds,
          },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to map subjects to selected groups.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(
        `Mapped ${formatCountNoun(state.selectedSubjectIds.length, "subject", "subjects")} (${data.newly_mapped_count} new ${data.newly_mapped_count === 1 ? "mapping" : "mappings"}).`,
      );
      await invalidateGroups();
      clearBasket();
      void navigate("/groups");
    },
    onError: (err) => {
      dispatch({
        type: "SET_ERROR",
        message:
          err instanceof ApiRequestError
            ? err.message
            : "Unable to complete bulk action.",
      });
    },
  });

  const bulkPromoteMutation = useMutation({
    mutationFn: async (groupIds: string[]) => {
      const res = await apiClient.POST("/api/v1/academic-groups/bulk-promote", {
        body: {
          source_group_ids: groupIds,
          ...(termTier
            ? {
                tier_value_map: {
                  tier_key: termTier.key,
                  mapping: submittedTierValueMap,
                },
              }
            : {}),
          ...(Object.keys(state.tierOverrides).length > 0
            ? { tier_overrides: state.tierOverrides }
            : {}),
          effective_at: toIsoDateTime(state.effectiveAt),
          ...(state.targetEffectiveFrom
            ? { target_effective_from: state.targetEffectiveFrom }
            : {}),
          ...(state.targetEffectiveTo
            ? { target_effective_to: state.targetEffectiveTo }
            : {}),
          ...(excludedStudentIds.length > 0
            ? { excluded_student_ids: excludedStudentIds }
            : {}),
          close_source_groups: state.closeSourceGroups,
          ...(state.closeSourceGroups && sourceCloseDate
            ? { source_close_date: sourceCloseDate }
            : {}),
          confirm_auto_create_groups: state.confirmAutoCreate,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to promote cohorts.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      dispatch({ type: "SET_PROMOTE_RESULT", result: data });
      toast.success(
        `Promoted ${formatCountNoun(data.promoted_count, "student", "students")}.`,
      );
      await Promise.all([invalidateGroups(), refreshStagedSelection()]);
    },
    onError: (err) => {
      dispatch({
        type: "SET_ERROR",
        message:
          err instanceof ApiRequestError
            ? err.message
            : "Unable to complete bulk action.",
      });
    },
  });

  const bulkConcludeMutation = useMutation({
    mutationFn: async (groupIds: string[]) => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-conclude",
        {
          body: {
            source_group_ids: groupIds,
            effective_at: toIsoDateTime(state.effectiveAt),
            ...(excludedStudentIds.length > 0
              ? { excluded_student_ids: excludedStudentIds }
              : {}),
            close_source_groups: state.closeSourceGroups,
            ...(state.closeSourceGroups && sourceCloseDate
              ? { source_close_date: sourceCloseDate }
              : {}),
          },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to conclude cohorts.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      dispatch({ type: "SET_CONCLUDE_RESULT", result: data });
      toast.success(
        `Concluded ${formatCountNoun(data.concluded_count, "student", "students")}.`,
      );
      await Promise.all([invalidateGroups(), refreshStagedSelection()]);
    },
    onError: (err) => {
      dispatch({
        type: "SET_ERROR",
        message:
          err instanceof ApiRequestError
            ? err.message
            : "Unable to complete bulk action.",
      });
    },
  });

  const bulkAssignInstructorsMutation = useMutation({
    mutationFn: async (groupIds: string[]) => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-assign-instructors",
        {
          body: {
            academic_group_ids: groupIds,
            instructor_ids: state.selectedInstructorIds,
          },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to assign guest instructors.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(
        `Applied ${formatCountNoun(data.assigned_count, "allocation", "allocations")}.`,
      );
      await invalidateGroups();
      clearBasket();
      void navigate("/groups");
    },
    onError: (err) => {
      dispatch({
        type: "SET_ERROR",
        message:
          err instanceof ApiRequestError
            ? err.message
            : "Unable to complete bulk action.",
      });
    },
  });

  const submitting =
    bulkCloseMutation.isPending ||
    bulkMapSubjectsMutation.isPending ||
    bulkPromoteMutation.isPending ||
    bulkConcludeMutation.isPending ||
    bulkAssignInstructorsMutation.isPending;

  const promoteHasBlockingErrors = Boolean(
    promotePreviewQuery.data?.cohorts.some(
      (c) => c.target_status === "INVALID" || Boolean(c.error_code),
    ),
  );
  const promoteNeedsAutoCreateConfirm = Boolean(
    promotePreviewQuery.data &&
      promotePreviewQuery.data.auto_create_groups.length > 0 &&
      !state.confirmAutoCreate,
  );
  const concludeHasBlockingErrors = Boolean(
    concludePreviewQuery.data?.cohorts.some((c) => Boolean(c.error_code)),
  );
  const isFinished =
    (mode === "promote-cohorts" && Boolean(state.promoteResult)) ||
    (mode === "conclude-cohorts" && Boolean(state.concludeResult));

  const title =
    mode === "close-terms"
      ? "Close selected terms"
      : mode === "map-subjects"
        ? "Map subjects to selected groups"
        : mode === "promote-cohorts"
          ? "Promote cohorts"
          : mode === "conclude-cohorts"
            ? "Conclude cohorts"
            : "Assign guest instructors";

  const summaryMessage = useMemo(() => {
    if (mode === "close-terms") {
      const noun = openGroups.length === 1 ? "group" : "groups";
      const parts = [
        state.closeNow
          ? state.effectiveTo
            ? `${openGroups.length} OPEN ${noun} will close immediately (end date ${state.effectiveTo}).`
            : `${openGroups.length} OPEN ${noun} will close immediately.`
          : `${openGroups.length} OPEN ${noun} will close on ${state.effectiveTo || "selected date"}.`,
      ];
      if (closedCount > 0) {
        parts.push(
          `${closedCount} already CLOSED ${closedCount === 1 ? "group" : "groups"} will be skipped.`,
        );
      }
      if (notStartedCount > 0) {
        parts.push(
          `${notStartedCount} NOT_STARTED ${notStartedCount === 1 ? "group" : "groups"} will be skipped.`,
        );
      }
      return parts.join(" ");
    }
    if (mode === "map-subjects") {
      const singleSubject =
        selectedSubjects.length === 1 ? selectedSubjects[0] : undefined;
      if (singleSubject) {
        return `Map ${singleSubject.subject_code} (${singleSubject.name}) to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}. Existing mappings are kept idempotently.`;
      }
      if (selectedSubjects.length > 1) {
        const codes = selectedSubjects.map((s) => s.subject_code).join(", ");
        return `Map ${formatCountNoun(selectedSubjects.length, "subject", "subjects")} (${codes}) to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}. Existing mappings are kept idempotently.`;
      }
      return `Select one or more subjects to map onto ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
    }
    if (mode === "promote-cohorts") {
      if (state.promoteResult) {
        return `Promoted ${formatCountNoun(state.promoteResult.promoted_count, "student", "students")} (${state.promoteResult.excluded_count} excluded, ${state.promoteResult.failed_count} failed).`;
      }
      if (promotePreviewQuery.data) {
        const { totals, auto_create_groups } = promotePreviewQuery.data;
        const autoPart =
          auto_create_groups.length > 0
            ? ` ${formatCountNoun(auto_create_groups.length, "target group", "target groups")} will be auto-created.`
            : "";
        return `Promote ${totals.eligible} eligible (${totals.excluded} excluded, ${totals.ineligible} ineligible) across ${formatCountNoun(totals.cohorts, "cohort", "cohorts")}.${autoPart}`;
      }
      return `Previewing promotion across ${formatCountNoun(items.length, "selected cohort", "selected cohorts")}.`;
    }
    if (mode === "conclude-cohorts") {
      if (state.concludeResult) {
        return `Concluded ${formatCountNoun(state.concludeResult.concluded_count, "student", "students")} (${state.concludeResult.excluded_count} excluded, ${state.concludeResult.failed_count} failed).`;
      }
      if (concludePreviewQuery.data) {
        const { totals } = concludePreviewQuery.data;
        return `Conclude ${totals.eligible} eligible (${totals.excluded} excluded, ${totals.ineligible} ineligible) across ${formatCountNoun(totals.cohorts, "cohort", "cohorts")}.`;
      }
      return `Previewing conclusion across ${formatCountNoun(items.length, "selected cohort", "selected cohorts")}.`;
    }
    if (state.selectedInstructorIds.length > 0) {
      return `Assign ${formatCountNoun(state.selectedInstructorIds.length, "guest instructor", "guest instructors")} to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
    }
    return `Select one or more active guest instructors to assign to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
  }, [
    closedCount,
    concludePreviewQuery.data,
    items.length,
    mode,
    notStartedCount,
    openGroups.length,
    promotePreviewQuery.data,
    selectedSubjects,
    state.closeNow,
    state.concludeResult,
    state.effectiveTo,
    state.promoteResult,
    state.selectedInstructorIds.length,
  ]);

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    dispatch({ type: "SET_ERROR", message: null });

    if (items.length === 0) {
      dispatch({
        type: "SET_ERROR",
        message: "Select at least one academic group first.",
      });
      return;
    }

    const groupIds = items.map((g) => g.id);

    if (mode === "close-terms") {
      if (openGroups.length === 0) {
        dispatch({
          type: "SET_ERROR",
          message: "At least one OPEN group is required to close terms.",
        });
        return;
      }
      if (state.closeNow) {
        if (
          state.effectiveTo &&
          businessToday &&
          state.effectiveTo > businessToday
        ) {
          dispatch({
            type: "SET_ERROR",
            message: `Close date cannot be in the future when closing immediately (today is ${businessToday}).`,
          });
          return;
        }
      } else {
        if (!state.effectiveTo) {
          dispatch({
            type: "SET_ERROR",
            message: "Close date is required when scheduling a future close.",
          });
          return;
        }
        if (businessToday && state.effectiveTo <= businessToday) {
          dispatch({
            type: "SET_ERROR",
            message: `Scheduled close date must be after today (${businessToday}).`,
          });
          return;
        }
      }
      setConfirmDestructiveOpen(true);
      return;
    }

    if (mode === "map-subjects") {
      if (state.selectedSubjectIds.length === 0) {
        dispatch({
          type: "SET_ERROR",
          message: "Select at least one subject to map.",
        });
        return;
      }
      bulkMapSubjectsMutation.mutate(groupIds);
      return;
    }

    if (mode === "promote-cohorts") {
      if (promoteHasBlockingErrors || promoteNeedsAutoCreateConfirm) {
        dispatch({
          type: "SET_ERROR",
          message: "Resolve preview blockers before promoting.",
        });
        return;
      }
      bulkPromoteMutation.mutate(groupIds);
      return;
    }

    if (mode === "conclude-cohorts") {
      if (concludeHasBlockingErrors) {
        dispatch({
          type: "SET_ERROR",
          message: "Resolve preview blockers before concluding.",
        });
        return;
      }
      setConfirmDestructiveOpen(true);
      return;
    }

    if (state.selectedInstructorIds.length === 0) {
      dispatch({
        type: "SET_ERROR",
        message: "Select at least one guest instructor.",
      });
      return;
    }
    bulkAssignInstructorsMutation.mutate(groupIds);
  };

  if (items.length === 0) {
    return (
      <div className="mx-auto max-w-2xl space-y-6 p-6">
        <Link
          to="/groups"
          className="inline-flex items-center gap-1.5 text-sm font-medium text-ink-muted hover:text-ink-strong"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to groups</span>
        </Link>
        <div className="space-y-3 rounded-md border border-border-hairline bg-surface p-8 text-center">
          <h1 className="text-lg font-semibold text-ink-strong">
            No academic groups staged
          </h1>
          <p className="text-sm text-ink-muted">
            Select one or more academic groups from the directory to run a bulk
            action.
          </p>
          <div className="pt-2">
            <Button asChild>
              <Link to="/groups">Return to academic groups</Link>
            </Button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      className={`mx-auto space-y-6 ${isCohortLifecycleMode ? "max-w-4xl" : "max-w-2xl"}`}
    >
      <div className="space-y-2 border-b border-border-hairline pb-4">
        <Link
          to="/groups"
          className="inline-flex items-center gap-1.5 text-sm font-medium text-ink-muted hover:text-ink-strong"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to groups</span>
        </Link>
        <h1 className="page-title text-2xl sm:text-3xl">{title}</h1>
        <div className="flex flex-wrap gap-1.5 pt-1">
          {VALID_MODES.map((m) => (
            <Button
              key={m}
              type="button"
              size="sm"
              variant={mode === m ? "default" : "outline"}
              onClick={() => {
                setSearchParams({ mode: m });
                dispatch({ type: "RESET_FOR_MODE" });
              }}
            >
              {m === "close-terms"
                ? "Close terms"
                : m === "map-subjects"
                  ? "Map subjects"
                  : m === "assign-instructors"
                    ? "Assign instructors"
                    : m === "promote-cohorts"
                      ? "Promote cohorts"
                      : "Conclude cohorts"}
            </Button>
          ))}
        </div>
      </div>

      <div className="space-y-4 rounded-md border border-border-hairline bg-surface p-6">
        <AlertBanner
          variant={mode === "close-terms" ? "warning" : "info"}
          title="Review impact before confirming"
          message={summaryMessage}
        />

        {mode === "close-terms" && openWithActiveStudents.length > 0 ? (
          <AlertBanner
            variant="warning"
            title="Active students remain in selected cohorts"
            message={`${formatCountNoun(openWithActiveStudents.length, "OPEN cohort has", "OPEN cohorts have")} ${formatCountNoun(totalOpenActiveStudents, "active student", "active students")} total. Closing marks the cohort CLOSED without ending student placements—promote or conclude detained students separately.`}
          />
        ) : null}

        <div className="rounded-sm border border-border-hairline bg-canvas-well px-3 py-2.5 text-xs text-ink-body">
          <p className="eyebrow-label">Target cohorts ({items.length})</p>
          <ul className="mt-1.5 flex flex-wrap gap-1.5">
            {(showAllTargets ? items : items.slice(0, 6)).map((grp) => {
              const { leafLabel, upperPrefix, intakeValue } =
                formatBasketGroupLabel(grp, intakeTierKey);
              return (
                <li
                  key={grp.id}
                  className="inline-flex max-w-full flex-wrap items-center gap-1.5 rounded-xs border border-border-hairline bg-surface px-2 py-1 text-xs text-ink-strong break-words"
                >
                  {upperPrefix ? (
                    <span className="text-ink-muted">{upperPrefix}</span>
                  ) : null}
                  <span className="font-medium">{leafLabel}</span>
                  {intakeValue ? (
                    <span className="inline-flex shrink-0 items-center rounded-xs border border-border-hairline bg-surface-muted px-1.5 py-0.5 text-xs font-medium text-ink-body">
                      {intakeValue}
                    </span>
                  ) : null}
                </li>
              );
            })}
            {items.length > 6 ? (
              <li className="inline-flex items-center">
                <button
                  type="button"
                  onClick={() => setShowAllTargets((prev) => !prev)}
                  className="inline-flex items-center rounded-xs border border-border-control bg-surface px-2 py-1 text-xs font-medium text-primary hover:bg-surface-muted"
                >
                  {showAllTargets ? "Show fewer" : `+${items.length - 6} more`}
                </button>
              </li>
            ) : null}
          </ul>
        </div>

        {state.errorMessage ? (
          <AlertBanner variant="error" message={state.errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          {mode === "close-terms" ? (
            <CloseTermsPanel
              closeNow={state.closeNow}
              effectiveTo={state.effectiveTo}
              businessToday={businessToday}
              onCloseNowChange={(value) =>
                dispatch({ type: "SET_CLOSE_NOW", value })
              }
              onEffectiveToChange={(value) =>
                dispatch({ type: "SET_EFFECTIVE_TO", value })
              }
            />
          ) : null}

          {mode === "map-subjects" ? (
            <MapSubjectsPanel
              selectedSubjects={selectedSubjects}
              filteredSubjects={filteredSubjects}
              selectedSubjectIds={state.selectedSubjectIds}
              subjectSearch={state.subjectSearch}
              isPending={subjectsQuery.isPending}
              error={subjectsQuery.error}
              onSubjectSearchChange={(value) =>
                dispatch({ type: "SET_SUBJECT_SEARCH", value })
              }
              onToggleSubject={(id) => dispatch({ type: "TOGGLE_SUBJECT", id })}
            />
          ) : null}

          {mode === "assign-instructors" ? (
            <AssignInstructorsPanel
              filteredInstructors={filteredInstructors}
              selectedInstructorIds={state.selectedInstructorIds}
              instructorSearch={state.instructorSearch}
              isPending={instructorsQuery.isPending}
              error={instructorsQuery.error}
              onInstructorSearchChange={(value) =>
                dispatch({ type: "SET_INSTRUCTOR_SEARCH", value })
              }
              onToggleInstructor={(id) =>
                dispatch({ type: "TOGGLE_INSTRUCTOR", id })
              }
            />
          ) : null}

          {mode === "promote-cohorts" || mode === "conclude-cohorts" ? (
            <PromoteConcludePanel
              mode={mode}
              hierarchyPending={hierarchyQuery.isPending}
              termTier={termTier}
              sourceTermValues={sourceTermValues}
              resolvedTierValueMap={resolvedTierValueMap}
              onTierValueEdit={(sourceValue, nextValue) =>
                dispatch({ type: "EDIT_TIER_VALUE", sourceValue, nextValue })
              }
              overrideKey={state.overrideKey}
              overrideValue={state.overrideValue}
              tierOverrides={state.tierOverrides}
              onOverrideKeyChange={(value) =>
                dispatch({ type: "SET_OVERRIDE_KEY", value })
              }
              onOverrideValueChange={(value) =>
                dispatch({ type: "SET_OVERRIDE_VALUE", value })
              }
              onApplyOverride={() => dispatch({ type: "APPLY_OVERRIDE" })}
              onRemoveOverride={(key) =>
                dispatch({ type: "REMOVE_OVERRIDE", key })
              }
              effectiveAt={state.effectiveAt}
              targetEffectiveFrom={state.targetEffectiveFrom}
              targetEffectiveTo={state.targetEffectiveTo}
              closeSourceGroups={state.closeSourceGroups}
              sourceCloseDate={sourceCloseDate}
              onEffectiveAtChange={(value) =>
                dispatch({ type: "SET_EFFECTIVE_AT", value })
              }
              onTargetEffectiveFromChange={(value) =>
                dispatch({ type: "SET_TARGET_EFFECTIVE_FROM", value })
              }
              onTargetEffectiveToChange={(value) =>
                dispatch({ type: "SET_TARGET_EFFECTIVE_TO", value })
              }
              onCloseSourceGroupsChange={(value) =>
                dispatch({ type: "SET_CLOSE_SOURCE_GROUPS", value })
              }
              onSourceCloseDateChange={(value) =>
                dispatch({ type: "SET_SOURCE_CLOSE_DATE", value })
              }
              excludedStudents={state.excludedStudents}
              onToggleExcludedStudent={(student) =>
                dispatch({ type: "TOGGLE_EXCLUDED_STUDENT", student })
              }
              studentSearch={state.studentSearch}
              onStudentSearchChange={(value) =>
                dispatch({ type: "SET_STUDENT_SEARCH", value })
              }
              studentSearchPending={studentSearchQuery.isPending}
              studentSearchResults={studentSearchQuery.data}
              expandedCohortSlugs={state.expandedCohortSlugs}
              cohortRosters={state.cohortRosters}
              onToggleCohortRoster={toggleCohortRoster}
              confirmAutoCreate={state.confirmAutoCreate}
              onConfirmAutoCreateChange={(value) =>
                dispatch({ type: "SET_CONFIRM_AUTO_CREATE", value })
              }
              promotePreview={promotePreviewQuery.data}
              promotePreviewPending={
                promotePreviewQuery.isPending ||
                promotePreviewQuery.isFetching ||
                promotePreviewQuery.isPlaceholderData
              }
              promotePreviewError={promotePreviewQuery.error}
              concludePreview={concludePreviewQuery.data}
              concludePreviewPending={
                concludePreviewQuery.isPending ||
                concludePreviewQuery.isFetching ||
                concludePreviewQuery.isPlaceholderData
              }
              concludePreviewError={concludePreviewQuery.error}
              promoteResult={state.promoteResult}
              concludeResult={state.concludeResult}
              onStageTargetGroups={handleStageTargetGroups}
              onClose={() => navigate("/groups")}
            />
          ) : null}

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            {isFinished ? (
              <Button
                type="button"
                variant="outline"
                disabled={submitting}
                onClick={() => {
                  clearBasket();
                  void navigate("/groups");
                }}
              >
                Done
              </Button>
            ) : (
              <Button variant="outline" asChild disabled={submitting}>
                <Link to="/groups">Cancel</Link>
              </Button>
            )}
            {!isFinished ? (
              <Button
                type="submit"
                variant={
                  mode === "close-terms" || mode === "conclude-cohorts"
                    ? "destructive"
                    : "default"
                }
                disabled={
                  submitting ||
                  items.length === 0 ||
                  (mode === "close-terms" && openGroups.length === 0) ||
                  (mode === "promote-cohorts" &&
                    (promotePreviewQuery.isPending ||
                      promotePreviewQuery.isFetching ||
                      promotePreviewQuery.isPlaceholderData ||
                      Boolean(promotePreviewQuery.error) ||
                      !promotePreviewQuery.data ||
                      promoteHasBlockingErrors ||
                      promoteNeedsAutoCreateConfirm)) ||
                  (mode === "conclude-cohorts" &&
                    (concludePreviewQuery.isPending ||
                      concludePreviewQuery.isFetching ||
                      concludePreviewQuery.isPlaceholderData ||
                      Boolean(concludePreviewQuery.error) ||
                      !concludePreviewQuery.data ||
                      concludeHasBlockingErrors))
                }
              >
                {mode === "close-terms"
                  ? `Close ${formatCountNoun(openGroups.length, "open group", "open groups")}`
                  : mode === "map-subjects"
                    ? state.selectedSubjectIds.length > 0
                      ? `Map ${formatCountNoun(state.selectedSubjectIds.length, "subject", "subjects")} to ${formatCountNoun(items.length, "group", "groups")}`
                      : `Map subjects to ${formatCountNoun(items.length, "group", "groups")}`
                    : mode === "promote-cohorts"
                      ? `Promote ${formatCountNoun(items.length, "cohort", "cohorts")}`
                      : mode === "conclude-cohorts"
                        ? `Conclude ${formatCountNoun(items.length, "cohort", "cohorts")}`
                        : `Assign to ${formatCountNoun(items.length, "group", "groups")}`}
              </Button>
            ) : null}
          </div>
        </form>
      </div>

      <AlertDialog
        open={confirmDestructiveOpen}
        onOpenChange={setConfirmDestructiveOpen}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {mode === "close-terms"
                ? "Close selected terms?"
                : "Conclude selected cohorts?"}
            </AlertDialogTitle>
            <AlertDialogDescription>{summaryMessage}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={submitting}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={submitting}
              onClick={() => {
                const groupIds = items.map((g) => g.id);
                setConfirmDestructiveOpen(false);
                if (mode === "close-terms") {
                  bulkCloseMutation.mutate(groupIds);
                } else if (mode === "conclude-cohorts") {
                  bulkConcludeMutation.mutate(groupIds);
                }
              }}
            >
              {mode === "close-terms"
                ? `Close ${formatCountNoun(openGroups.length, "open group", "open groups")}`
                : `Conclude ${formatCountNoun(items.length, "cohort", "cohorts")}`}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
