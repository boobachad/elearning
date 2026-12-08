import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useEffect, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicHierarchyResponse,
  ApiRequestError,
  apiClient,
  type PersonSummary,
  type RosterMember,
  type Subject,
  toApiRequestError,
} from "../api/client";
import type { components } from "../api/schema";
import { formatBasketGroupLabel } from "../lib/academicGroups";
import { AlertBanner } from "./AlertBanner";

type WorkspaceSummaryResponse =
  components["schemas"]["WorkspaceSummaryResponse"];
type BulkPromotePreviewResponse =
  components["schemas"]["BulkPromotePreviewResponse"];
type BulkPromoteResponse = components["schemas"]["BulkPromoteResponse"];
type BulkConcludePreviewResponse =
  components["schemas"]["BulkConcludePreviewResponse"];
type BulkConcludeResponse = components["schemas"]["BulkConcludeResponse"];

export type BulkActionMode =
  | "close-terms"
  | "map-subjects"
  | "assign-instructors"
  | "promote-cohorts"
  | "conclude-cohorts";

export interface BulkCompletionDetails {
  mode: BulkActionMode;
  closedIds?: string[];
  closeNow?: boolean;
  effectiveTo?: string;
  targetGroups?: AcademicGroup[];
}

export interface SummaryGateModalProps {
  mode: BulkActionMode;
  items: AcademicGroup[];
  intakeTierKey?: string;
  onClose: () => void;
  onSuccess: (details?: BulkCompletionDetails) => Promise<void>;
  onStageTargetGroups?: (groups: AcademicGroup[]) => void;
}

function modalDialogRef(dialog: HTMLDialogElement | null) {
  if (!dialog) {
    return;
  }
  if (!dialog.open) {
    if (typeof dialog.showModal === "function") {
      dialog.showModal();
    } else {
      dialog.setAttribute("open", "");
    }
  }
  return () => {
    if (dialog.open) {
      if (typeof dialog.close === "function") {
        dialog.close();
      } else {
        dialog.removeAttribute("open");
      }
    }
  };
}

function nowDateTimeLocal(): string {
  const d = new Date();
  const offset = d.getTimezoneOffset();
  const local = new Date(d.getTime() - offset * 60_000);
  return local.toISOString().slice(0, 16);
}

function toIsoDateTime(value: string): string {
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) {
    return new Date().toISOString();
  }
  return parsed.toISOString();
}

function suggestNextTermValue(value: string): string {
  const trimmed = value.trim();
  const alphaNum = /^([A-Za-z_-]+?)(\d+)$/.exec(trimmed);
  if (alphaNum) {
    return `${alphaNum[1]}${Number(alphaNum[2]) + 1}`;
  }
  if (/^\d+$/.test(trimmed)) {
    return String(Number(trimmed) + 1);
  }
  return "";
}

function formatCountNoun(count: number, singular: string, plural: string) {
  return `${count} ${count === 1 ? singular : plural}`;
}

interface ExcludedStudentChip {
  id: string;
  name: string;
  enrollment_number?: string | null;
}

const TARGET_STATUS_BADGE_CLASSES: Record<
  "EXISTING" | "WILL_CREATE" | "INVALID",
  string
> = {
  EXISTING:
    "border-status-green-border bg-status-green-soft text-status-green-text",
  WILL_CREATE:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  INVALID: "border-status-red-border bg-status-red-soft text-status-red-text",
};

/** Pre-execution USWDS Summary Box gate dialog for bulk basket mutations. */
export function SummaryGateModal({
  mode,
  items,
  intakeTierKey,
  onClose,
  onSuccess,
  onStageTargetGroups,
}: SummaryGateModalProps) {
  const [closeNow, setCloseNow] = useState(true);
  const [effectiveTo, setEffectiveTo] = useState("");
  const [selectedSubjectIds, setSelectedSubjectIds] = useState<string[]>([]);
  const [subjectSearch, setSubjectSearch] = useState("");
  const [selectedInstructorIds, setSelectedInstructorIds] = useState<string[]>(
    [],
  );
  const [instructorSearch, setInstructorSearch] = useState("");
  const [effectiveAt, setEffectiveAt] = useState(nowDateTimeLocal);
  const [targetEffectiveFrom, setTargetEffectiveFrom] = useState("");
  const [targetEffectiveTo, setTargetEffectiveTo] = useState("");
  const [closeSourceGroups, setCloseSourceGroups] = useState(false);
  const [sourceCloseDate, setSourceCloseDate] = useState("");
  const [sourceCloseDateTouched, setSourceCloseDateTouched] = useState(false);
  const [confirmAutoCreate, setConfirmAutoCreate] = useState(false);
  const [tierValueEdits, setTierValueEdits] = useState<Record<string, string>>(
    {},
  );
  const [overrideKey, setOverrideKey] = useState("");
  const [overrideValue, setOverrideValue] = useState("");
  const [tierOverrides, setTierOverrides] = useState<
    Record<string, string | null>
  >({});
  const [excludedStudents, setExcludedStudents] = useState<
    Map<string, ExcludedStudentChip>
  >(() => new Map());
  const [expandedCohortSlugs, setExpandedCohortSlugs] = useState<Set<string>>(
    () => new Set(),
  );
  const [cohortRosters, setCohortRosters] = useState<
    Record<
      string,
      { loading: boolean; error: string | null; members: RosterMember[] }
    >
  >({});
  const [studentSearch, setStudentSearch] = useState("");
  const [promoteResult, setPromoteResult] =
    useState<BulkPromoteResponse | null>(null);
  const [concludeResult, setConcludeResult] =
    useState<BulkConcludeResponse | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const workspaceSummaryQuery = useQuery({
    queryKey: ["workspace-summary"],
    enabled:
      mode === "close-terms" ||
      mode === "promote-cohorts" ||
      mode === "conclude-cohorts",
    queryFn: async (): Promise<WorkspaceSummaryResponse> => {
      const res = await apiClient.GET("/api/v1/workspace-summary", {});
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load workspace summary.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const businessToday = workspaceSummaryQuery.data?.business_today ?? "";

  useEffect(() => {
    if (!sourceCloseDateTouched && !sourceCloseDate && businessToday) {
      setSourceCloseDate(businessToday);
    }
  }, [businessToday, sourceCloseDate, sourceCloseDateTouched]);

  const subjectsQuery = useQuery({
    queryKey: ["subjects", "basket-gate"],
    enabled: mode === "map-subjects",
    queryFn: async (): Promise<Subject[]> => {
      const res = await apiClient.GET("/api/v1/subjects", {});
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

  const instructorsQuery = useQuery({
    queryKey: ["people", "guest-instructors", "basket-gate"],
    enabled: mode === "assign-instructors",
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: { query: { status: "ACTIVE", role: "GUEST_INSTRUCTOR" } },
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
    retry: false,
  });

  const hierarchyQuery = useQuery({
    queryKey: ["academic-hierarchy", "basket-gate"],
    enabled: mode === "promote-cohorts",
    queryFn: async (): Promise<AcademicHierarchyResponse> => {
      const res = await apiClient.GET("/api/v1/academic-hierarchy", {});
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

  const termTier = useMemo(
    () =>
      (hierarchyQuery.data?.levels ?? []).find(
        (lvl) => lvl.tier_role === "TERM",
      ) ?? null,
    [hierarchyQuery.data],
  );

  const sourceTermValues = useMemo(() => {
    if (!termTier) {
      return [];
    }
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
      mapping[val] =
        val in tierValueEdits ? tierValueEdits[val] : suggestNextTermValue(val);
    }
    return mapping;
  }, [sourceTermValues, tierValueEdits]);

  const submittedTierValueMap = useMemo(() => {
    const mapping: Record<string, string> = {};
    for (const [srcVal, dstVal] of Object.entries(resolvedTierValueMap)) {
      const trimmed = dstVal.trim();
      if (trimmed.length > 0) {
        mapping[srcVal] = trimmed;
      }
    }
    return mapping;
  }, [resolvedTierValueMap]);

  const excludedStudentIds = useMemo(
    () => [...excludedStudents.keys()],
    [excludedStudents],
  );

  const studentSearchQuery = useQuery({
    queryKey: ["people", "students", "basket-gate", studentSearch.trim()],
    enabled:
      (mode === "promote-cohorts" || mode === "conclude-cohorts") &&
      studentSearch.trim().length > 0,
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            status: "ACTIVE",
            role: "STUDENT",
            q: studentSearch.trim(),
          },
        },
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
    retry: false,
  });

  const promotePreviewQuery = useQuery({
    queryKey: [
      "academic-groups",
      "bulk-promote-preview",
      items.map((g) => g.id),
      termTier?.key ?? null,
      submittedTierValueMap,
      tierOverrides,
      effectiveAt,
      targetEffectiveFrom,
      targetEffectiveTo,
      excludedStudentIds,
      closeSourceGroups,
      sourceCloseDate,
    ],
    enabled:
      mode === "promote-cohorts" &&
      items.length > 0 &&
      !promoteResult &&
      !hierarchyQuery.isPending,
    queryFn: async (): Promise<BulkPromotePreviewResponse> => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-promote/preview",
        {
          body: {
            source_group_ids: items.map((g) => g.id),
            tier_value_map: termTier
              ? { tier_key: termTier.key, mapping: submittedTierValueMap }
              : undefined,
            tier_overrides:
              Object.keys(tierOverrides).length > 0 ? tierOverrides : undefined,
            effective_at: toIsoDateTime(effectiveAt),
            target_effective_from: targetEffectiveFrom || undefined,
            target_effective_to: targetEffectiveTo || undefined,
            excluded_student_ids:
              excludedStudentIds.length > 0 ? excludedStudentIds : undefined,
            close_source_groups: closeSourceGroups,
            source_close_date:
              closeSourceGroups && sourceCloseDate
                ? sourceCloseDate
                : undefined,
          },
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
    retry: false,
  });

  const concludePreviewQuery = useQuery({
    queryKey: [
      "academic-groups",
      "bulk-conclude-preview",
      items.map((g) => g.id),
      effectiveAt,
      excludedStudentIds,
      closeSourceGroups,
      sourceCloseDate,
    ],
    enabled: mode === "conclude-cohorts" && items.length > 0 && !concludeResult,
    queryFn: async (): Promise<BulkConcludePreviewResponse> => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/bulk-conclude/preview",
        {
          body: {
            source_group_ids: items.map((g) => g.id),
            effective_at: toIsoDateTime(effectiveAt),
            excluded_student_ids:
              excludedStudentIds.length > 0 ? excludedStudentIds : undefined,
            close_source_groups: closeSourceGroups,
            source_close_date:
              closeSourceGroups && sourceCloseDate
                ? sourceCloseDate
                : undefined,
          },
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
    retry: false,
  });

  const toggleExcludedStudent = (student: ExcludedStudentChip) => {
    setExcludedStudents((prev) => {
      const next = new Map(prev);
      if (next.has(student.id)) {
        next.delete(student.id);
      } else {
        next.set(student.id, student);
      }
      return next;
    });
  };

  const toggleCohortRoster = async (slug: string) => {
    setExpandedCohortSlugs((prev) => {
      const next = new Set(prev);
      if (next.has(slug)) {
        next.delete(slug);
      } else {
        next.add(slug);
      }
      return next;
    });

    if (cohortRosters[slug]?.members || cohortRosters[slug]?.loading) {
      return;
    }

    setCohortRosters((prev) => ({
      ...prev,
      [slug]: { loading: true, error: null, members: [] },
    }));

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
      setCohortRosters((prev) => ({
        ...prev,
        [slug]: {
          loading: false,
          error: null,
          members: res.data.members.filter((m) => m.is_active),
        },
      }));
    } catch (err) {
      setCohortRosters((prev) => ({
        ...prev,
        [slug]: {
          loading: false,
          error:
            err instanceof ApiRequestError
              ? err.message
              : "Unable to load cohort roster.",
          members: [],
        },
      }));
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
    const selectedSet = new Set(selectedSubjectIds);
    return (subjectsQuery.data ?? []).filter((s) => selectedSet.has(s.id));
  }, [selectedSubjectIds, subjectsQuery.data]);

  const filteredSubjects = useMemo(() => {
    const list = subjectsQuery.data ?? [];
    const q = subjectSearch.trim().toLowerCase();
    if (!q) {
      return list;
    }
    return list.filter(
      (s) =>
        s.subject_code.toLowerCase().includes(q) ||
        s.name.toLowerCase().includes(q),
    );
  }, [subjectSearch, subjectsQuery.data]);

  const toggleSubject = (id: string) => {
    setSelectedSubjectIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const filteredInstructors = useMemo(() => {
    const list = instructorsQuery.data ?? [];
    const q = instructorSearch.trim().toLowerCase();
    if (!q) {
      return list;
    }
    return list.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.email.toLowerCase().includes(q) ||
        (p.employee_id?.toLowerCase().includes(q) ?? false),
    );
  }, [instructorSearch, instructorsQuery.data]);

  const toggleInstructor = (id: string) => {
    setSelectedInstructorIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const summaryMessage = useMemo(() => {
    if (mode === "close-terms") {
      const noun = openGroups.length === 1 ? "group" : "groups";
      const parts = [
        closeNow
          ? effectiveTo
            ? `${openGroups.length} OPEN ${noun} will close immediately (effective_to ${effectiveTo}).`
            : `${openGroups.length} OPEN ${noun} will close immediately.`
          : `${openGroups.length} OPEN ${noun} will close on ${effectiveTo || "selected date"}.`,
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
      if (selectedSubjects.length === 1) {
        const subject = selectedSubjects[0];
        return `Map ${subject.subject_code} (${subject.name}) to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}. Existing mappings are kept idempotently.`;
      }
      if (selectedSubjects.length > 1) {
        const codes = selectedSubjects.map((s) => s.subject_code).join(", ");
        return `Map ${formatCountNoun(selectedSubjects.length, "subject", "subjects")} (${codes}) to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}. Existing mappings are kept idempotently.`;
      }
      return `Select one or more subjects to map onto ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
    }
    if (mode === "promote-cohorts") {
      if (promoteResult) {
        return `Promoted ${formatCountNoun(promoteResult.promoted_count, "student", "students")} (${promoteResult.excluded_count} excluded, ${promoteResult.failed_count} failed).`;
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
      if (concludeResult) {
        return `Concluded ${formatCountNoun(concludeResult.concluded_count, "student", "students")} (${concludeResult.excluded_count} excluded, ${concludeResult.failed_count} failed).`;
      }
      if (concludePreviewQuery.data) {
        const { totals } = concludePreviewQuery.data;
        return `Conclude ${totals.eligible} eligible (${totals.excluded} excluded, ${totals.ineligible} ineligible) across ${formatCountNoun(totals.cohorts, "cohort", "cohorts")}.`;
      }
      return `Previewing conclusion across ${formatCountNoun(items.length, "selected cohort", "selected cohorts")}.`;
    }
    if (selectedInstructorIds.length > 0) {
      return `Assign ${formatCountNoun(selectedInstructorIds.length, "guest instructor", "guest instructors")} to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
    }
    return `Select one or more active guest instructors to assign to ${formatCountNoun(items.length, "selected academic group", "selected academic groups")}.`;
  }, [
    closeNow,
    closedCount,
    concludePreviewQuery.data,
    concludeResult,
    effectiveTo,
    items.length,
    mode,
    notStartedCount,
    openGroups.length,
    promotePreviewQuery.data,
    promoteResult,
    selectedInstructorIds.length,
    selectedSubjects,
  ]);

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

  const promoteHasBlockingErrors = Boolean(
    promotePreviewQuery.data?.cohorts.some(
      (c) => c.target_status === "INVALID" || Boolean(c.error_code),
    ),
  );
  const promoteNeedsAutoCreateConfirm = Boolean(
    promotePreviewQuery.data &&
      promotePreviewQuery.data.auto_create_groups.length > 0 &&
      !confirmAutoCreate,
  );
  const concludeHasBlockingErrors = Boolean(
    concludePreviewQuery.data?.cohorts.some((c) => Boolean(c.error_code)),
  );

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (items.length === 0) {
      setErrorMessage("Select at least one academic group first.");
      return;
    }

    const groupIds = items.map((g) => g.id);

    setSubmitting(true);
    try {
      let completionDetails: BulkCompletionDetails = { mode };
      if (mode === "close-terms") {
        if (openGroups.length === 0) {
          setErrorMessage(
            "At least one OPEN group is required to close terms.",
          );
          setSubmitting(false);
          return;
        }
        if (closeNow) {
          if (effectiveTo && businessToday && effectiveTo > businessToday) {
            setErrorMessage(
              `Close date cannot be in the future when closing immediately (today is ${businessToday}).`,
            );
            setSubmitting(false);
            return;
          }
        } else {
          if (!effectiveTo) {
            setErrorMessage(
              "Close date is required when scheduling a future close.",
            );
            setSubmitting(false);
            return;
          }
          if (businessToday && effectiveTo <= businessToday) {
            setErrorMessage(
              `Scheduled close date must be after today (${businessToday}).`,
            );
            setSubmitting(false);
            return;
          }
        }
        const res = await apiClient.POST("/api/v1/academic-groups/bulk-close", {
          body: {
            academic_group_ids: groupIds,
            close_now: closeNow,
            ...(effectiveTo ? { effective_to: effectiveTo } : {}),
          },
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to close selected groups.",
          );
        }
        const skippedSet = new Set(res.data.skipped_ids);
        completionDetails = {
          mode,
          closedIds: groupIds.filter((id) => !skippedSet.has(id)),
          closeNow,
          effectiveTo: effectiveTo || undefined,
        };
        toast.success(
          `Closed ${formatCountNoun(res.data.updated_count, "group", "groups")}.`,
        );
      } else if (mode === "map-subjects") {
        if (selectedSubjectIds.length === 0) {
          setErrorMessage("Select at least one subject to map.");
          setSubmitting(false);
          return;
        }
        const res = await apiClient.POST(
          "/api/v1/academic-groups/bulk-map-subjects",
          {
            body: {
              subject_ids: selectedSubjectIds,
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
        toast.success(
          `Mapped ${formatCountNoun(selectedSubjectIds.length, "subject", "subjects")} (${res.data.newly_mapped_count} new ${res.data.newly_mapped_count === 1 ? "mapping" : "mappings"}).`,
        );
      } else if (mode === "promote-cohorts") {
        if (promoteHasBlockingErrors || promoteNeedsAutoCreateConfirm) {
          setErrorMessage("Resolve preview blockers before promoting.");
          setSubmitting(false);
          return;
        }
        const res = await apiClient.POST(
          "/api/v1/academic-groups/bulk-promote",
          {
            body: {
              source_group_ids: groupIds,
              tier_value_map: termTier
                ? { tier_key: termTier.key, mapping: submittedTierValueMap }
                : undefined,
              tier_overrides:
                Object.keys(tierOverrides).length > 0
                  ? tierOverrides
                  : undefined,
              effective_at: toIsoDateTime(effectiveAt),
              target_effective_from: targetEffectiveFrom || undefined,
              target_effective_to: targetEffectiveTo || undefined,
              excluded_student_ids:
                excludedStudentIds.length > 0 ? excludedStudentIds : undefined,
              close_source_groups: closeSourceGroups,
              source_close_date:
                closeSourceGroups && sourceCloseDate
                  ? sourceCloseDate
                  : undefined,
              confirm_auto_create_groups: confirmAutoCreate,
            },
          },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to promote cohorts.",
          );
        }
        setPromoteResult(res.data);
        toast.success(
          `Promoted ${formatCountNoun(res.data.promoted_count, "student", "students")}.`,
        );
        await onSuccess({ mode, targetGroups: res.data.target_groups });
        setSubmitting(false);
        return;
      } else if (mode === "conclude-cohorts") {
        if (concludeHasBlockingErrors) {
          setErrorMessage("Resolve preview blockers before concluding.");
          setSubmitting(false);
          return;
        }
        const res = await apiClient.POST(
          "/api/v1/academic-groups/bulk-conclude",
          {
            body: {
              source_group_ids: groupIds,
              effective_at: toIsoDateTime(effectiveAt),
              excluded_student_ids:
                excludedStudentIds.length > 0 ? excludedStudentIds : undefined,
              close_source_groups: closeSourceGroups,
              source_close_date:
                closeSourceGroups && sourceCloseDate
                  ? sourceCloseDate
                  : undefined,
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
        setConcludeResult(res.data);
        toast.success(
          `Concluded ${formatCountNoun(res.data.concluded_count, "student", "students")}.`,
        );
        await onSuccess({ mode });
        setSubmitting(false);
        return;
      } else {
        if (selectedInstructorIds.length === 0) {
          setErrorMessage("Select at least one guest instructor.");
          setSubmitting(false);
          return;
        }
        const res = await apiClient.POST(
          "/api/v1/academic-groups/bulk-assign-instructors",
          {
            body: {
              academic_group_ids: groupIds,
              instructor_ids: selectedInstructorIds,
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
        toast.success(
          `Applied ${formatCountNoun(res.data.assigned_count, "allocation", "allocations")}.`,
        );
      }

      await onSuccess(completionDetails);
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to complete bulk action.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="summary-gate-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className={`m-auto w-full rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain ${
        mode === "promote-cohorts" || mode === "conclude-cohorts"
          ? "max-w-2xl"
          : "max-w-lg"
      }`}
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="summary-gate-title"
            className="text-lg font-semibold text-ink-strong"
          >
            {title}
          </h2>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close dialog"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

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

        {items.length > 0 ? (
          <div className="rounded-sm border border-border-hairline bg-canvas-well px-3 py-2.5 text-xs text-ink-body">
            <p className="font-semibold uppercase tracking-[0.06em] text-ink-muted">
              Target cohorts ({items.length})
            </p>
            <ul className="mt-1.5 flex flex-wrap gap-1.5">
              {items.slice(0, 4).map((grp) => {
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
              {items.length > 4 ? (
                <li className="inline-flex items-center rounded-xs px-1.5 py-0.5 font-medium text-ink-muted">
                  +{items.length - 4} more
                </li>
              ) : null}
            </ul>
          </div>
        ) : null}

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          {mode === "close-terms" ? (
            <div className="space-y-3">
              <fieldset className="space-y-1.5">
                <legend className="block text-sm font-medium text-ink-strong">
                  Close timing
                </legend>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  <label className="flex cursor-pointer items-center gap-2 rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong">
                    <input
                      type="radio"
                      name="bulk-close-timing"
                      checked={closeNow}
                      onChange={() => {
                        setCloseNow(true);
                        setErrorMessage(null);
                      }}
                      className="h-4 w-4 accent-primary"
                    />
                    <span>Close now (immediate)</span>
                  </label>
                  <label className="flex cursor-pointer items-center gap-2 rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong">
                    <input
                      type="radio"
                      name="bulk-close-timing"
                      checked={!closeNow}
                      onChange={() => {
                        setCloseNow(false);
                        setErrorMessage(null);
                      }}
                      className="h-4 w-4 accent-primary"
                    />
                    <span>Schedule future close</span>
                  </label>
                </div>
              </fieldset>

              <div className="space-y-1.5">
                <label
                  htmlFor="bulk-close-date"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Close date (effective_to)
                </label>
                <input
                  id="bulk-close-date"
                  type="date"
                  required={!closeNow}
                  value={effectiveTo}
                  onChange={(event) => setEffectiveTo(event.target.value)}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                />
                <p className="text-xs text-ink-muted">
                  {closeNow
                    ? businessToday
                      ? `Optional. Leave blank to close immediately, or choose a date on or before ${businessToday}.`
                      : "Optional. Leave blank to close immediately without setting an end date."
                    : businessToday
                      ? `Required. Must be a future date after ${businessToday}.`
                      : "Required future close date."}
                </p>
              </div>
            </div>
          ) : null}

          {mode === "map-subjects" ? (
            <div className="space-y-3">
              {selectedSubjects.length > 0 ? (
                <ul
                  className="flex flex-wrap gap-1.5"
                  aria-label="Selected subjects"
                >
                  {selectedSubjects.map((sub) => (
                    <li
                      key={sub.id}
                      className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium text-ink-strong"
                    >
                      <span>{sub.subject_code}</span>
                      <button
                        type="button"
                        onClick={() => toggleSubject(sub.id)}
                        aria-label={`Remove ${sub.subject_code}`}
                        className="inline-flex h-4 w-4 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                      >
                        <X className="h-3 w-3" aria-hidden="true" />
                      </button>
                    </li>
                  ))}
                </ul>
              ) : null}

              <div className="space-y-1.5">
                <label
                  htmlFor="gate-subject-search"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Filter subjects
                </label>
                <input
                  id="gate-subject-search"
                  type="search"
                  value={subjectSearch}
                  onChange={(event) => setSubjectSearch(event.target.value)}
                  placeholder="Search subject code or title"
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                />
              </div>

              {subjectsQuery.isPending ? (
                <p className="text-sm text-ink-muted">Loading subjects...</p>
              ) : subjectsQuery.error ? (
                <AlertBanner
                  variant="error"
                  message={
                    subjectsQuery.error instanceof ApiRequestError
                      ? subjectsQuery.error.message
                      : "Unable to load subjects."
                  }
                />
              ) : filteredSubjects.length === 0 ? (
                <p className="text-sm text-ink-muted">
                  No matching subjects found.
                </p>
              ) : (
                <fieldset className="max-h-48 space-y-1.5 overflow-y-auto rounded-sm border border-border-hairline p-2">
                  <legend className="px-1 text-xs font-medium text-ink-muted">
                    Subjects
                  </legend>
                  {filteredSubjects.map((sub) => (
                    <label
                      key={sub.id}
                      className="flex items-center gap-2 rounded-sm px-2 py-1.5 text-sm text-ink-strong hover:bg-surface-muted"
                    >
                      <input
                        type="checkbox"
                        checked={selectedSubjectIds.includes(sub.id)}
                        onChange={() => toggleSubject(sub.id)}
                        className="h-4 w-4 accent-primary"
                      />
                      <span className="truncate">
                        {sub.subject_code} — {sub.name}
                      </span>
                    </label>
                  ))}
                </fieldset>
              )}
            </div>
          ) : null}

          {mode === "assign-instructors" ? (
            <div className="space-y-3">
              <div className="space-y-1.5">
                <label
                  htmlFor="gate-instructor-search"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Filter guest instructors
                </label>
                <input
                  id="gate-instructor-search"
                  type="search"
                  value={instructorSearch}
                  onChange={(event) => setInstructorSearch(event.target.value)}
                  placeholder="Search by name, email, or ID"
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                />
              </div>

              {instructorsQuery.isPending ? (
                <p className="text-sm text-ink-muted">
                  Loading guest instructors...
                </p>
              ) : instructorsQuery.error ? (
                <AlertBanner
                  variant="error"
                  message={
                    instructorsQuery.error instanceof ApiRequestError
                      ? instructorsQuery.error.message
                      : "Unable to load guest instructors."
                  }
                />
              ) : filteredInstructors.length === 0 ? (
                <p className="text-sm text-ink-muted">
                  No matching active guest instructors found.
                </p>
              ) : (
                <fieldset className="max-h-48 space-y-1.5 overflow-y-auto rounded-sm border border-border-hairline p-2">
                  <legend className="px-1 text-xs font-medium text-ink-muted">
                    Guest instructors
                  </legend>
                  {filteredInstructors.map((inst) => (
                    <label
                      key={inst.id}
                      className="flex items-center gap-2 rounded-sm px-2 py-1.5 text-sm text-ink-strong hover:bg-surface-muted"
                    >
                      <input
                        type="checkbox"
                        checked={selectedInstructorIds.includes(inst.id)}
                        onChange={() => toggleInstructor(inst.id)}
                        className="h-4 w-4 accent-primary"
                      />
                      <span className="truncate">
                        {inst.name} ({inst.email})
                      </span>
                    </label>
                  ))}
                </fieldset>
              )}
            </div>
          ) : null}

          {mode === "promote-cohorts" || mode === "conclude-cohorts" ? (
            <div className="space-y-4">
              {mode === "promote-cohorts" && !promoteResult ? (
                <div className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-3">
                  <p className="text-xs font-semibold uppercase tracking-[0.06em] text-ink-muted">
                    Term progression mapping
                  </p>
                  {hierarchyQuery.isPending ? (
                    <p className="text-xs text-ink-muted">
                      Loading academic hierarchy...
                    </p>
                  ) : termTier ? (
                    sourceTermValues.length > 0 ? (
                      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                        {sourceTermValues.map((srcVal) => (
                          <div key={srcVal} className="space-y-1">
                            <label
                              htmlFor={`term-map-${srcVal}`}
                              className="block text-xs font-medium text-ink-strong"
                            >
                              Target value for {srcVal}
                            </label>
                            <input
                              id={`term-map-${srcVal}`}
                              type="text"
                              value={resolvedTierValueMap[srcVal] ?? ""}
                              onChange={(event) =>
                                setTierValueEdits((prev) => ({
                                  ...prev,
                                  [srcVal]: event.target.value,
                                }))
                              }
                              placeholder={`Next ${termTier.label}`}
                              className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                            />
                          </div>
                        ))}
                      </div>
                    ) : (
                      <p className="text-xs text-ink-muted">
                        Selected cohorts have no value set for {termTier.label}.
                      </p>
                    )
                  ) : (
                    <p className="text-xs text-ink-muted">
                      No TERM tier configured. Use optional tier overrides below
                      to specify target coordinates.
                    </p>
                  )}

                  <details className="text-xs">
                    <summary className="cursor-pointer font-medium text-primary">
                      Optional tier overrides
                    </summary>
                    <div className="mt-2 flex flex-wrap items-end gap-2">
                      <input
                        type="text"
                        aria-label="Override tier key"
                        value={overrideKey}
                        onChange={(event) => setOverrideKey(event.target.value)}
                        placeholder="Tier key (e.g. branch)"
                        className="h-8 rounded-sm border border-border-control bg-surface px-2 text-xs text-ink-strong"
                      />
                      <input
                        type="text"
                        aria-label="Override tier value"
                        value={overrideValue}
                        onChange={(event) =>
                          setOverrideValue(event.target.value)
                        }
                        placeholder="Value (blank = null)"
                        className="h-8 rounded-sm border border-border-control bg-surface px-2 text-xs text-ink-strong"
                      />
                      <button
                        type="button"
                        onClick={() => {
                          const k = overrideKey.trim();
                          if (!k) {
                            return;
                          }
                          setTierOverrides((prev) => ({
                            ...prev,
                            [k]: overrideValue.trim() || null,
                          }));
                          setOverrideKey("");
                          setOverrideValue("");
                        }}
                        className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                      >
                        Apply override
                      </button>
                    </div>
                    {Object.keys(tierOverrides).length > 0 ? (
                      <ul className="mt-2 flex flex-wrap gap-1.5">
                        {Object.entries(tierOverrides).map(([k, v]) => (
                          <li
                            key={k}
                            className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-surface px-2 py-0.5 text-xs text-ink-strong"
                          >
                            <span>
                              {k}: {v ?? "(None)"}
                            </span>
                            <button
                              type="button"
                              aria-label={`Remove override ${k}`}
                              onClick={() =>
                                setTierOverrides((prev) => {
                                  const next = { ...prev };
                                  delete next[k];
                                  return next;
                                })
                              }
                              className="text-ink-muted hover:text-ink-strong"
                            >
                              <X className="h-3 w-3" aria-hidden="true" />
                            </button>
                          </li>
                        ))}
                      </ul>
                    ) : null}
                  </details>
                </div>
              ) : null}

              {!(
                (mode === "promote-cohorts" && promoteResult) ||
                (mode === "conclude-cohorts" && concludeResult)
              ) ? (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div className="space-y-1">
                    <label
                      htmlFor="bulk-effective-at"
                      className="block text-sm font-medium text-ink-strong"
                    >
                      Effective at
                    </label>
                    <input
                      id="bulk-effective-at"
                      type="datetime-local"
                      required
                      value={effectiveAt}
                      onChange={(event) => setEffectiveAt(event.target.value)}
                      className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    />
                  </div>

                  {mode === "promote-cohorts" ? (
                    <>
                      <div className="space-y-1">
                        <label
                          htmlFor="bulk-target-effective-from"
                          className="block text-sm font-medium text-ink-strong"
                        >
                          Target effective from (optional)
                        </label>
                        <input
                          id="bulk-target-effective-from"
                          type="date"
                          value={targetEffectiveFrom}
                          onChange={(event) =>
                            setTargetEffectiveFrom(event.target.value)
                          }
                          className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                        />
                      </div>
                      <div className="space-y-1">
                        <label
                          htmlFor="bulk-target-effective-to"
                          className="block text-sm font-medium text-ink-strong"
                        >
                          Target effective to (optional)
                        </label>
                        <input
                          id="bulk-target-effective-to"
                          type="date"
                          value={targetEffectiveTo}
                          onChange={(event) =>
                            setTargetEffectiveTo(event.target.value)
                          }
                          className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                        />
                      </div>
                    </>
                  ) : null}

                  <div className="space-y-1.5 sm:col-span-2">
                    <label className="flex items-center gap-2 text-sm text-ink-strong">
                      <input
                        type="checkbox"
                        checked={closeSourceGroups}
                        onChange={(event) =>
                          setCloseSourceGroups(event.target.checked)
                        }
                        className="h-4 w-4 accent-primary"
                      />
                      <span>
                        {mode === "promote-cohorts"
                          ? "Close source cohorts after promotion"
                          : "Close source cohorts after conclusion"}
                      </span>
                    </label>
                    {closeSourceGroups ? (
                      <div className="space-y-1 pl-6">
                        <label
                          htmlFor="bulk-source-close-date"
                          className="block text-xs font-medium text-ink-strong"
                        >
                          Source close date
                        </label>
                        <input
                          id="bulk-source-close-date"
                          type="date"
                          value={sourceCloseDate}
                          onChange={(event) => {
                            setSourceCloseDateTouched(true);
                            setSourceCloseDate(event.target.value);
                          }}
                          className="h-9 w-full max-w-xs rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                        />
                      </div>
                    ) : null}
                  </div>
                </div>
              ) : null}

              <div className="space-y-2 rounded-sm border border-border-hairline p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="text-xs font-semibold uppercase tracking-[0.06em] text-ink-muted">
                    Excluded students ({excludedStudents.size})
                  </p>
                </div>

                {excludedStudents.size > 0 ? (
                  <ul
                    aria-label="Excluded students"
                    className="flex flex-wrap gap-1.5"
                  >
                    {[...excludedStudents.values()].map((stu) => (
                      <li
                        key={stu.id}
                        className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs font-medium text-ink-strong"
                      >
                        <span>
                          {stu.name}
                          {stu.enrollment_number
                            ? ` (${stu.enrollment_number})`
                            : ""}
                        </span>
                        {!(
                          (mode === "promote-cohorts" && promoteResult) ||
                          (mode === "conclude-cohorts" && concludeResult)
                        ) ? (
                          <button
                            type="button"
                            onClick={() => toggleExcludedStudent(stu)}
                            aria-label={`Include ${stu.name}`}
                            className="inline-flex h-4 w-4 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                          >
                            <X className="h-3 w-3" aria-hidden="true" />
                          </button>
                        ) : null}
                      </li>
                    ))}
                  </ul>
                ) : null}

                {!(
                  (mode === "promote-cohorts" && promoteResult) ||
                  (mode === "conclude-cohorts" && concludeResult)
                ) ? (
                  <div className="space-y-2">
                    <label
                      htmlFor="gate-student-exclude-search"
                      className="block text-xs font-medium text-ink-strong"
                    >
                      Search students to exclude
                    </label>
                    <input
                      id="gate-student-exclude-search"
                      type="search"
                      value={studentSearch}
                      onChange={(event) => setStudentSearch(event.target.value)}
                      placeholder="Search by name, email, or enrollment number"
                      className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong placeholder:text-ink-muted"
                    />
                    {studentSearch.trim().length > 0 ? (
                      studentSearchQuery.isPending ? (
                        <p className="text-xs text-ink-muted">
                          Searching students...
                        </p>
                      ) : studentSearchQuery.data &&
                        studentSearchQuery.data.length > 0 ? (
                        <ul className="max-h-32 space-y-1 overflow-y-auto rounded-sm border border-border-hairline p-1.5">
                          {studentSearchQuery.data.map((stu) => {
                            const isExcluded = excludedStudents.has(stu.id);
                            return (
                              <li
                                key={stu.id}
                                className="flex items-center justify-between gap-2 rounded-xs px-2 py-1 text-xs hover:bg-surface-muted"
                              >
                                <span className="truncate text-ink-strong">
                                  {stu.name} (
                                  {stu.enrollment_number ?? stu.email})
                                </span>
                                <button
                                  type="button"
                                  onClick={() =>
                                    toggleExcludedStudent({
                                      id: stu.id,
                                      name: stu.name,
                                      enrollment_number: stu.enrollment_number,
                                    })
                                  }
                                  className="shrink-0 rounded-xs border border-border-control bg-surface px-2 py-0.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                                >
                                  {isExcluded
                                    ? `Include ${stu.name}`
                                    : `Exclude ${stu.name}`}
                                </button>
                              </li>
                            );
                          })}
                        </ul>
                      ) : (
                        <p className="text-xs text-ink-muted">
                          No matching active students found.
                        </p>
                      )
                    ) : null}
                  </div>
                ) : null}
              </div>

              {mode === "promote-cohorts" && !promoteResult ? (
                <div className="space-y-3">
                  {promotePreviewQuery.isPending ? (
                    <p className="text-sm text-ink-muted">
                      Loading promotion preview...
                    </p>
                  ) : promotePreviewQuery.error ? (
                    <AlertBanner
                      variant="error"
                      message={
                        promotePreviewQuery.error instanceof ApiRequestError
                          ? promotePreviewQuery.error.message
                          : "Unable to preview cohort promotion."
                      }
                    />
                  ) : promotePreviewQuery.data ? (
                    <>
                      <div className="max-h-56 space-y-2 overflow-y-auto rounded-sm border border-border-hairline p-2">
                        {promotePreviewQuery.data.cohorts.map((cohort) => {
                          const slug = cohort.source_group.slug;
                          const expanded = expandedCohortSlugs.has(slug);
                          const rosterState = cohortRosters[slug];
                          return (
                            <div
                              key={cohort.source_group.id}
                              className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-2.5 text-xs"
                            >
                              <div className="flex flex-wrap items-start justify-between gap-2">
                                <div className="min-w-0 space-y-0.5">
                                  <p className="font-medium text-ink-strong">
                                    {cohort.source_group.label} →{" "}
                                    {cohort.target_label}
                                  </p>
                                  <p className="tabular-nums text-ink-muted">
                                    {cohort.eligible_count} eligible ·{" "}
                                    {cohort.excluded_count} excluded ·{" "}
                                    {cohort.active_student_count} active
                                  </p>
                                </div>
                                <div className="flex items-center gap-1.5">
                                  <span
                                    className={`inline-flex items-center rounded-xs border px-1.5 py-0.5 font-medium ${TARGET_STATUS_BADGE_CLASSES[cohort.target_status]}`}
                                  >
                                    {cohort.target_status}
                                  </span>
                                  {cohort.error_code ? (
                                    <span className="inline-flex items-center rounded-xs border border-status-red-border bg-status-red-soft px-1.5 py-0.5 font-mono text-status-red-text">
                                      {cohort.error_code}
                                    </span>
                                  ) : null}
                                  <button
                                    type="button"
                                    onClick={() => {
                                      void toggleCohortRoster(slug);
                                    }}
                                    className="rounded-xs border border-border-control bg-surface px-2 py-0.5 font-medium text-ink-strong hover:bg-surface-muted"
                                  >
                                    {expanded ? "Hide roster" : "Expand roster"}
                                  </button>
                                </div>
                              </div>

                              {expanded ? (
                                <div className="border-t border-border-hairline pt-2">
                                  {rosterState?.loading ? (
                                    <p className="text-ink-muted">
                                      Loading cohort roster...
                                    </p>
                                  ) : rosterState?.error ? (
                                    <p className="text-status-red-text">
                                      {rosterState.error}
                                    </p>
                                  ) : rosterState?.members.length ? (
                                    <ul className="max-h-32 space-y-1 overflow-y-auto">
                                      {rosterState.members.map((member) => {
                                        const isExcluded = excludedStudents.has(
                                          member.student_id,
                                        );
                                        return (
                                          <li key={member.student_id}>
                                            <label className="flex items-center gap-2 rounded-xs px-1.5 py-1 hover:bg-surface-muted">
                                              <input
                                                type="checkbox"
                                                checked={isExcluded}
                                                onChange={() =>
                                                  toggleExcludedStudent({
                                                    id: member.student_id,
                                                    name: member.name,
                                                    enrollment_number:
                                                      member.enrollment_number,
                                                  })
                                                }
                                                className="h-3.5 w-3.5 accent-primary"
                                              />
                                              <span className="text-ink-strong">
                                                Exclude {member.name} (
                                                {member.enrollment_number})
                                              </span>
                                            </label>
                                          </li>
                                        );
                                      })}
                                    </ul>
                                  ) : (
                                    <p className="text-ink-muted">
                                      No active students in this cohort.
                                    </p>
                                  )}
                                </div>
                              ) : null}
                            </div>
                          );
                        })}
                      </div>

                      {promotePreviewQuery.data.auto_create_groups.length >
                      0 ? (
                        <label className="flex items-start gap-2 rounded-sm border border-status-amber-border bg-status-amber-soft p-2.5 text-xs text-status-amber-text">
                          <input
                            type="checkbox"
                            checked={confirmAutoCreate}
                            onChange={(event) =>
                              setConfirmAutoCreate(event.target.checked)
                            }
                            className="mt-0.5 h-4 w-4 accent-primary"
                          />
                          <span>
                            Confirm auto-creating{" "}
                            {formatCountNoun(
                              promotePreviewQuery.data.auto_create_groups
                                .length,
                              "missing target group",
                              "missing target groups",
                            )}
                          </span>
                        </label>
                      ) : null}

                      {promotePreviewQuery.data.ineligible_students.length >
                      0 ? (
                        <div className="rounded-sm border border-status-amber-border bg-status-amber-soft p-2.5 text-xs text-status-amber-text">
                          <p className="font-semibold">
                            Ineligible students (
                            {
                              promotePreviewQuery.data.ineligible_students
                                .length
                            }
                            )
                          </p>
                          <ul className="mt-1 space-y-0.5">
                            {promotePreviewQuery.data.ineligible_students.map(
                              (stu) => (
                                <li key={stu.student_id}>
                                  {stu.name} ({stu.enrollment_number}):{" "}
                                  {stu.error_code} — {stu.error_message}
                                </li>
                              ),
                            )}
                          </ul>
                        </div>
                      ) : null}
                    </>
                  ) : null}
                </div>
              ) : null}

              {mode === "conclude-cohorts" && !concludeResult ? (
                <div className="space-y-3">
                  {concludePreviewQuery.isPending ? (
                    <p className="text-sm text-ink-muted">
                      Loading conclusion preview...
                    </p>
                  ) : concludePreviewQuery.error ? (
                    <AlertBanner
                      variant="error"
                      message={
                        concludePreviewQuery.error instanceof ApiRequestError
                          ? concludePreviewQuery.error.message
                          : "Unable to preview cohort conclusion."
                      }
                    />
                  ) : concludePreviewQuery.data ? (
                    <div className="max-h-56 space-y-2 overflow-y-auto rounded-sm border border-border-hairline p-2">
                      {concludePreviewQuery.data.cohorts.map((cohort) => {
                        const slug = cohort.source_group.slug;
                        const expanded = expandedCohortSlugs.has(slug);
                        const rosterState = cohortRosters[slug];
                        return (
                          <div
                            key={cohort.source_group.id}
                            className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-2.5 text-xs"
                          >
                            <div className="flex flex-wrap items-start justify-between gap-2">
                              <div className="min-w-0 space-y-0.5">
                                <p className="font-medium text-ink-strong">
                                  {cohort.source_group.label}
                                </p>
                                <p className="tabular-nums text-ink-muted">
                                  {cohort.eligible_count} eligible ·{" "}
                                  {cohort.excluded_count} excluded ·{" "}
                                  {cohort.active_student_count} active
                                </p>
                              </div>
                              <div className="flex items-center gap-1.5">
                                {cohort.error_code ? (
                                  <span className="inline-flex items-center rounded-xs border border-status-red-border bg-status-red-soft px-1.5 py-0.5 font-mono text-status-red-text">
                                    {cohort.error_code}
                                  </span>
                                ) : null}
                                <button
                                  type="button"
                                  onClick={() => {
                                    void toggleCohortRoster(slug);
                                  }}
                                  className="rounded-xs border border-border-control bg-surface px-2 py-0.5 font-medium text-ink-strong hover:bg-surface-muted"
                                >
                                  {expanded ? "Hide roster" : "Expand roster"}
                                </button>
                              </div>
                            </div>

                            {expanded ? (
                              <div className="border-t border-border-hairline pt-2">
                                {rosterState?.loading ? (
                                  <p className="text-ink-muted">
                                    Loading cohort roster...
                                  </p>
                                ) : rosterState?.error ? (
                                  <p className="text-status-red-text">
                                    {rosterState.error}
                                  </p>
                                ) : rosterState?.members.length ? (
                                  <ul className="max-h-32 space-y-1 overflow-y-auto">
                                    {rosterState.members.map((member) => {
                                      const isExcluded = excludedStudents.has(
                                        member.student_id,
                                      );
                                      return (
                                        <li key={member.student_id}>
                                          <label className="flex items-center gap-2 rounded-xs px-1.5 py-1 hover:bg-surface-muted">
                                            <input
                                              type="checkbox"
                                              checked={isExcluded}
                                              onChange={() =>
                                                toggleExcludedStudent({
                                                  id: member.student_id,
                                                  name: member.name,
                                                  enrollment_number:
                                                    member.enrollment_number,
                                                })
                                              }
                                              className="h-3.5 w-3.5 accent-primary"
                                            />
                                            <span className="text-ink-strong">
                                              Exclude {member.name} (
                                              {member.enrollment_number})
                                            </span>
                                          </label>
                                        </li>
                                      );
                                    })}
                                  </ul>
                                ) : (
                                  <p className="text-ink-muted">
                                    No active students in this cohort.
                                  </p>
                                )}
                              </div>
                            ) : null}
                          </div>
                        );
                      })}
                    </div>
                  ) : null}
                </div>
              ) : null}

              {promoteResult ? (
                <div className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-3 text-xs">
                  <p className="font-semibold text-ink-strong">
                    Promotion complete: {promoteResult.promoted_count} promoted
                    · {promoteResult.excluded_count} excluded ·{" "}
                    {promoteResult.failed_count} failed ·{" "}
                    {promoteResult.closed_source_count} source cohorts closed
                  </p>
                  {promoteResult.failures.length > 0 ? (
                    <ul className="space-y-1 text-status-red-text">
                      {promoteResult.failures.map((f) => (
                        <li key={f.student_id}>
                          <span className="font-mono">
                            {f.enrollment_number}
                          </span>
                          : {f.error_code} — {f.error_message}
                        </li>
                      ))}
                    </ul>
                  ) : null}
                  {promoteResult.target_groups.length > 0 ? (
                    <button
                      type="button"
                      onClick={() => {
                        onStageTargetGroups?.(promoteResult.target_groups);
                        onClose();
                      }}
                      className="inline-flex h-9 items-center justify-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover"
                    >
                      Stage new target cohorts in basket
                    </button>
                  ) : null}
                </div>
              ) : null}

              {concludeResult ? (
                <div className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-3 text-xs">
                  <p className="font-semibold text-ink-strong">
                    Conclusion complete: {concludeResult.concluded_count}{" "}
                    concluded · {concludeResult.excluded_count} excluded ·{" "}
                    {concludeResult.failed_count} failed ·{" "}
                    {concludeResult.closed_source_count} source cohorts closed
                  </p>
                  {concludeResult.failures.length > 0 ? (
                    <ul className="space-y-1 text-status-red-text">
                      {concludeResult.failures.map((f) => (
                        <li key={f.student_id}>
                          <span className="font-mono">
                            {f.enrollment_number}
                          </span>
                          : {f.error_code} — {f.error_message}
                        </li>
                      ))}
                    </ul>
                  ) : null}
                </div>
              ) : null}
            </div>
          ) : null}

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            <button
              type="button"
              disabled={submitting}
              onClick={onClose}
              className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60"
            >
              {(mode === "promote-cohorts" && promoteResult) ||
              (mode === "conclude-cohorts" && concludeResult)
                ? "Done"
                : "Cancel"}
            </button>
            {!(
              (mode === "promote-cohorts" && promoteResult) ||
              (mode === "conclude-cohorts" && concludeResult)
            ) ? (
              <button
                type="submit"
                disabled={
                  submitting ||
                  items.length === 0 ||
                  (mode === "close-terms" && openGroups.length === 0) ||
                  (mode === "promote-cohorts" &&
                    (promotePreviewQuery.isPending ||
                      Boolean(promotePreviewQuery.error) ||
                      !promotePreviewQuery.data ||
                      promoteHasBlockingErrors ||
                      promoteNeedsAutoCreateConfirm)) ||
                  (mode === "conclude-cohorts" &&
                    (concludePreviewQuery.isPending ||
                      Boolean(concludePreviewQuery.error) ||
                      !concludePreviewQuery.data ||
                      concludeHasBlockingErrors))
                }
                className={`inline-flex h-10 items-center justify-center rounded-sm px-4 text-sm font-medium text-surface disabled:opacity-60 ${
                  mode === "close-terms" || mode === "conclude-cohorts"
                    ? "bg-status-red-text hover:opacity-90"
                    : "bg-primary hover:bg-primary-hover"
                }`}
              >
                {mode === "close-terms"
                  ? `Close ${formatCountNoun(openGroups.length, "open group", "open groups")}`
                  : mode === "map-subjects"
                    ? selectedSubjectIds.length > 0
                      ? `Map ${formatCountNoun(selectedSubjectIds.length, "subject", "subjects")} to ${formatCountNoun(items.length, "group", "groups")}`
                      : `Map subjects to ${formatCountNoun(items.length, "group", "groups")}`
                    : mode === "promote-cohorts"
                      ? `Promote ${formatCountNoun(items.length, "cohort", "cohorts")}`
                      : mode === "conclude-cohorts"
                        ? `Conclude ${formatCountNoun(items.length, "cohort", "cohorts")}`
                        : `Assign to ${formatCountNoun(items.length, "group", "groups")}`}
              </button>
            ) : null}
          </div>
        </form>
      </div>
    </dialog>
  );
}
