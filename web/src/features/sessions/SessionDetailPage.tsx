import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  ChevronDown,
  ClipboardCheck,
  FileText,
  FolderUp,
  List,
  Lock,
  Pencil,
  Plus,
  Trash2,
  X,
} from "lucide-react";
import {
  type FormEvent,
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from "react";
import {
  Link,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicSubBatch,
  ApiRequestError,
  apiClient,
  type SessionAcademicAudienceInput,
  type SessionTextBlock,
  type SpecialGroup,
  type StudentSessionAttendanceResponse,
  type TeachingSessionDetail,
  type TeachingSessionSummary,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { canMutateSessionContent } from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import { TONE_BADGE_CLASS } from "@/components/AttendanceBreakdownBar";
import { AudienceTreePicker } from "@/components/AudienceTreePicker";
import { CountdownClock } from "@/components/CountdownClock";
import { ParticipatingGroups } from "@/components/ParticipatingGroups";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { FileUploader } from "@/features/sessions/FileUploader";
import { MaterialSectionAccordion } from "@/features/sessions/MaterialSectionAccordion";
import { SessionAttendanceTab } from "@/features/sessions/SessionAttendanceTab";
import { formatTimestamp } from "@/lib/date";
import { formatBytes } from "@/lib/format";
import { queryKeys } from "@/lib/queryKeys";
import { useBreadcrumbStore } from "@/stores/useBreadcrumbStore";

const TextBlockEditor = lazy(() =>
  import("@/features/sessions/TextBlockEditor").then((m) => ({
    default: m.TextBlockEditor,
  })),
);

function extractBlockHeading(block: SessionTextBlock, index: number): string {
  for (const line of block.content.split("\n")) {
    const trimmed = line.trim();
    const match = trimmed.match(/^#{1,4}\s+(.+)$/);
    if (match?.[1]) {
      return match[1].trim();
    }
  }
  return `Note ${index + 1}`;
}

/** Editorial teaching session workspace with sticky sub-nav, Newsreader reading sheet, lazy GFM editor, and Worker-backed materials. */
export function SessionDetailPage() {
  const authConfigQuery = useQuery({
    queryKey: ["auth", "config"],
    queryFn: async ({ signal }) => {
      const res = await apiClient.GET("/api/v1/auth/config", { signal });
      if (res.error || !res.data) {
        return null;
      }
      return res.data;
    },
    staleTime: 5 * 60 * 1000,
  });
  const { slug = "" } = useParams<{ slug: string }>();
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { person } = useAuth();

  const isStudent = person?.active_role === "STUDENT";
  const showStaffAttendanceTab = Boolean(person && !isStudent);
  const activeSessionTab: "content" | "attendance" =
    showStaffAttendanceTab && searchParams.get("tab") === "attendance"
      ? "attendance"
      : "content";
  const setActiveSessionTab = (nextTab: "content" | "attendance") => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (nextTab === "content") {
          next.delete("tab");
        } else {
          next.set("tab", nextTab);
        }
        return next;
      },
      { replace: true },
    );
  };

  const [editingTitle, setEditingTitle] = useState(false);
  const [titleDraft, setTitleDraft] = useState("");
  const [addingGroupOpen, setAddingGroupOpen] = useState(false);
  const [addGroupSearch, setAddGroupSearch] = useState("");
  const [selectedGroupToAdd, setSelectedGroupToAdd] = useState("");
  const [selectedAudiencesDraft, setSelectedAudiencesDraft] = useState<
    SessionAcademicAudienceInput[]
  >([]);
  const [knownAcademicGroups, setKnownAcademicGroups] = useState<
    Record<string, AcademicGroup>
  >({});
  const [subBatchesByGroup, setSubBatchesByGroup] = useState<
    Record<string, readonly AcademicSubBatch[]>
  >({});
  const [loadingSubBatchesByGroup, setLoadingSubBatchesByGroup] = useState<
    Record<string, boolean>
  >({});
  const [folderUploaderOpen, setFolderUploaderOpen] = useState(false);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
  const [jumpIndexOpen, setJumpIndexOpen] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const sessionQuery = useQuery({
    queryKey: queryKeys.sessionDetail(slug),
    enabled: Boolean(slug),
    queryFn: async ({ signal }): Promise<TeachingSessionDetail> => {
      const res = await apiClient.GET("/api/v1/sessions/{slug}", {
        params: { path: { slug } },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load teaching session.",
        );
      }
      return res.data;
    },
  });

  const session = sessionQuery.data;

  const myAttendanceQuery = useQuery({
    queryKey: queryKeys.mySessionAttendance(session?.id ?? ""),
    enabled: Boolean(isStudent && session?.id),
    queryFn: async ({ signal }): Promise<StudentSessionAttendanceResponse> => {
      if (!session?.id) {
        throw new Error("Session ID is required");
      }
      const res = await apiClient.GET("/api/v1/sessions/{id}/my-attendance", {
        params: { path: { id: session.id } },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load attendance status.",
        );
      }
      return res.data;
    },
  });
  const setBreadcrumbLabel = useBreadcrumbStore((state) => state.setLabel);
  const editWindowKey = `${slug ?? ""}:${session?.lifecycle_state ?? ""}:${session?.editable_until ?? ""}`;
  const [expiredWindowKey, setExpiredWindowKey] = useState<string | null>(null);
  const editWindowExpired = expiredWindowKey === editWindowKey;

  useEffect(() => {
    if (slug && session?.title) {
      setBreadcrumbLabel(slug, session.title);
    }
  }, [session?.title, setBreadcrumbLabel, slug]);

  const handleEditWindowExpire = () => {
    setExpiredWindowKey(editWindowKey);
    void queryClient.invalidateQueries({
      queryKey: queryKeys.sessionDetail(slug),
    });
    void queryClient.invalidateQueries({ queryKey: ["sessions"] });
  };

  const canEdit = Boolean(
    person &&
      session &&
      !editWindowExpired &&
      canMutateSessionContent(
        person.active_role,
        session.instructor_id,
        person.id,
        session.lifecycle_state,
      ),
  );

  const trimmedAddGroupSearch = addGroupSearch.trim();

  const openAcademicGroupsQuery = useQuery({
    queryKey: [
      "academic-groups",
      "open-for-session-edit",
      session?.subject_id ?? "",
      trimmedAddGroupSearch,
    ],
    enabled: Boolean(
      canEdit &&
        addingGroupOpen &&
        session?.group_type === "ACADEMIC" &&
        session.subject_id,
    ),
    queryFn: async ({ signal }): Promise<AcademicGroup[]> => {
      const subjectId = session?.subject_id;
      if (!subjectId) {
        return [];
      }
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: {
          query: {
            lifecycle: "OPEN",
            subject_id: subjectId,
            ...(trimmedAddGroupSearch ? { q: trimmedAddGroupSearch } : {}),
            limit: 50,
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
      return res.data.items.filter((g) => g.lifecycle_state === "OPEN");
    },
  });

  const openSpecialGroupsQuery = useQuery({
    queryKey: [
      "special-groups",
      "open-for-session-edit",
      trimmedAddGroupSearch,
    ],
    enabled: Boolean(
      canEdit && addingGroupOpen && session?.group_type === "SPECIAL",
    ),
    queryFn: async ({ signal }): Promise<SpecialGroup[]> => {
      const res = await apiClient.GET("/api/v1/special-groups", {
        params: {
          query: {
            lifecycle: "OPEN",
            ...(trimmedAddGroupSearch ? { q: trimmedAddGroupSearch } : {}),
            limit: 50,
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

  const liveSessionsQuery = useQuery({
    queryKey: ["sessions", "live-for-session-edit", session?.id ?? ""],
    enabled: Boolean(
      canEdit &&
        addingGroupOpen &&
        session?.group_type === "ACADEMIC" &&
        session.lifecycle_state === "LIVE",
    ),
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
      return res.data.items.filter((item) => item.id !== session?.id);
    },
  });

  const fallbackGroupLabels = useMemo<Record<string, string>>(() => {
    const labels: Record<string, string> = {};
    for (const grp of session?.groups ?? []) {
      if (grp.group_type === "ACADEMIC" && grp.name) {
        labels[grp.id] = grp.name;
      }
    }
    return labels;
  }, [session?.groups]);

  useEffect(() => {
    const items = openAcademicGroupsQuery.data;
    if (!items || items.length === 0) {
      return;
    }
    setKnownAcademicGroups((prev) => {
      const next = { ...prev };
      for (const grp of items) {
        next[grp.id] = grp;
      }
      return next;
    });
  }, [openAcademicGroupsQuery.data]);

  const handleExpandAudienceGroup = useCallback(
    async (group: AcademicGroup) => {
      if (subBatchesByGroup[group.id] || loadingSubBatchesByGroup[group.id]) {
        return;
      }
      setLoadingSubBatchesByGroup((prev) => ({ ...prev, [group.id]: true }));
      try {
        const res = await apiClient.GET(
          "/api/v1/academic-groups/{slug}/sub-batches",
          {
            params: { path: { slug: group.slug } },
          },
        );
        if (!res.error && res.data) {
          setSubBatchesByGroup((prev) => ({
            ...prev,
            [group.id]: res.data.items,
          }));
        }
      } finally {
        setLoadingSubBatchesByGroup((prev) => ({ ...prev, [group.id]: false }));
      }
    },
    [loadingSubBatchesByGroup, subBatchesByGroup],
  );

  const addableGroupOptions = useMemo<ComboboxOption[]>(() => {
    if (session?.group_type !== "SPECIAL") {
      return [];
    }
    const currentIds = new Set(session.groups.map((g) => g.id));
    return (openSpecialGroupsQuery.data ?? [])
      .filter((g) => !currentIds.has(g.id))
      .map((g) => ({ value: g.id, label: g.name, hint: g.anchor_id }));
  }, [openSpecialGroupsQuery.data, session]);

  const sortedBlockJumps = useMemo(() => {
    if (!session || session.text_blocks.length < 3) {
      return [];
    }
    return [...session.text_blocks]
      .sort((a, b) => a.position - b.position)
      .map((block, index) => ({
        id: block.id,
        title: extractBlockHeading(block, index),
      }));
  }, [session]);

  const refreshSession = async () => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: queryKeys.sessionDetail(slug),
      }),
      queryClient.invalidateQueries({ queryKey: ["sessions"] }),
    ]);
  };

  const saveTitleMutation = useMutation({
    mutationFn: async (trimmed: string) => {
      if (!session) {
        throw new Error("Session unavailable.");
      }
      const res = await apiClient.PATCH("/api/v1/sessions/{slug}", {
        params: { path: { slug: session.slug } },
        body: { title: trimmed },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update session title.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      setEditingTitle(false);
      toast.success("Session title updated.");
      await refreshSession();
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update session title.",
      );
    },
  });

  const endSessionMutation = useMutation({
    mutationFn: async () => {
      if (!session) {
        throw new Error("Session unavailable.");
      }
      const res = await apiClient.POST("/api/v1/sessions/{slug}/end", {
        params: { path: { slug: session.slug } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to end session.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      toast.success("Session ended. Editable for 24 hours.");
      await refreshSession();
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError ? err.message : "Unable to end session.",
      );
    },
  });

  const deleteSessionMutation = useMutation({
    mutationFn: async () => {
      if (!session) {
        throw new Error("Session unavailable.");
      }
      const res = await apiClient.DELETE("/api/v1/sessions/{slug}", {
        params: { path: { slug: session.slug } },
      });
      if (res.error) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to delete session.",
        );
      }
    },
    onSuccess: async () => {
      setDeleteDialogOpen(false);
      toast.success("Session deleted.");
      await queryClient.invalidateQueries({ queryKey: ["sessions"] });
      void navigate("/sessions", { replace: true });
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to delete session.",
      );
    },
  });

  const removeGroupMutation = useMutation({
    mutationFn: async ({
      groupId,
      subBatchId,
    }: {
      groupId: string;
      subBatchId: string | null;
    }) => {
      if (!session) {
        throw new Error("Session unavailable.");
      }
      if (session.group_type === "ACADEMIC") {
        const remainingAudiences: SessionAcademicAudienceInput[] =
          session.groups
            .filter(
              (g) =>
                !(
                  g.id === groupId &&
                  (g.sub_batch?.id ?? null) === (subBatchId ?? null)
                ),
            )
            .map((g) => ({
              academic_group_id: g.id,
              sub_batch_id: g.sub_batch?.id ?? null,
            }));
        const res = await apiClient.PUT("/api/v1/sessions/{slug}/groups", {
          params: { path: { slug: session.slug } },
          body: { audiences: remainingAudiences },
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to remove participating group.",
          );
        }
        return res.data;
      }
      const res = await apiClient.DELETE(
        "/api/v1/sessions/{slug}/groups/{groupId}",
        {
          params: { path: { slug: session.slug, groupId } },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to remove participating group.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      toast.success("Removed participating group.");
      await Promise.all([
        refreshSession(),
        queryClient.invalidateQueries({ queryKey: ["attendance"] }),
      ]);
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to remove participating group.",
      );
    },
  });

  const addGroupMutation = useMutation({
    mutationFn: async (
      payload:
        | { kind: "ACADEMIC"; audiences: SessionAcademicAudienceInput[] }
        | { kind: "SPECIAL"; groupIdToAdd: string },
    ) => {
      if (!session) {
        throw new Error("Session unavailable.");
      }
      if (payload.kind === "ACADEMIC") {
        const res = await apiClient.PUT("/api/v1/sessions/{slug}/groups", {
          params: { path: { slug: session.slug } },
          body: { audiences: payload.audiences },
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to update participating cohorts.",
          );
        }
        return res.data;
      }
      const nextIds = Array.from(
        new Set([...session.groups.map((g) => g.id), payload.groupIdToAdd]),
      );
      const res = await apiClient.PUT("/api/v1/sessions/{slug}/groups", {
        params: { path: { slug: session.slug } },
        body: { special_group_ids: nextIds },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to add participating group.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      setSelectedGroupToAdd("");
      setAddingGroupOpen(false);
      toast.success("Participating groups updated.");
      await Promise.all([
        refreshSession(),
        queryClient.invalidateQueries({ queryKey: ["attendance"] }),
      ]);
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update participating groups.",
      );
    },
  });

  const busy =
    saveTitleMutation.isPending ||
    endSessionMutation.isPending ||
    deleteSessionMutation.isPending ||
    removeGroupMutation.isPending ||
    addGroupMutation.isPending;

  const handleSaveTitle = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!session || busy) {
      return;
    }
    const trimmed = titleDraft.trim();
    if (!trimmed) {
      setActionError("Session title is required.");
      return;
    }
    setActionError(null);
    saveTitleMutation.mutate(trimmed);
  };

  const handleEndSession = () => {
    if (!session || busy) {
      return;
    }
    setActionError(null);
    endSessionMutation.mutate();
  };

  const handleDeleteSession = () => {
    if (!session || busy) {
      return;
    }
    setActionError(null);
    deleteSessionMutation.mutate();
  };

  const handleRemoveGroup = (groupId: string, subBatchId?: string | null) => {
    if (!session || session.groups.length <= 1 || busy) {
      return;
    }
    setActionError(null);
    removeGroupMutation.mutate({ groupId, subBatchId: subBatchId ?? null });
  };

  const handleOpenAddGroup = () => {
    if (session?.group_type === "ACADEMIC") {
      setSelectedAudiencesDraft(
        session.groups.map((g) => ({
          academic_group_id: g.id,
          sub_batch_id: g.sub_batch?.id ?? null,
        })),
      );
    }
    setAddingGroupOpen(true);
  };

  const handleAddGroup = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!session || busy) {
      return;
    }
    if (session.group_type === "ACADEMIC") {
      if (selectedAudiencesDraft.length === 0) {
        setActionError("Select at least one cohort or sub-batch.");
        return;
      }
      setActionError(null);
      addGroupMutation.mutate({
        kind: "ACADEMIC",
        audiences: selectedAudiencesDraft,
      });
      return;
    }
    if (!selectedGroupToAdd) {
      return;
    }
    setActionError(null);
    addGroupMutation.mutate({
      kind: "SPECIAL",
      groupIdToAdd: selectedGroupToAdd,
    });
  };

  if (sessionQuery.isPending) {
    return (
      <div className="space-y-4" aria-busy="true">
        <div className="h-8 w-1/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
        <div className="h-24 w-full rounded-md bg-surface-muted animate-pulse motion-reduce:animate-none" />
        <div className="h-48 w-full rounded-md bg-surface-muted animate-pulse motion-reduce:animate-none" />
      </div>
    );
  }

  if (sessionQuery.error || !session) {
    const errMsg =
      sessionQuery.error instanceof ApiRequestError
        ? sessionQuery.error.message
        : "Unable to load teaching session.";
    return (
      <div className="space-y-4">
        <AlertBanner
          variant="error"
          title="Session unavailable"
          message={errMsg}
          action={
            <Link
              to="/sessions"
              className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
            >
              Back to Sessions
            </Link>
          }
        />
      </div>
    );
  }

  const lockedTimestamp = formatTimestamp(
    session.editable_until ?? session.ended_at ?? session.updated_at,
  );

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Link
          to="/sessions"
          className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to Sessions</span>
        </Link>
      </div>

      <nav
        aria-label="Session sections"
        className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border-hairline bg-canvas px-4 py-2.5 md:sticky md:top-14 md:z-10 md:bg-canvas/95 md:backdrop-blur-xs"
      >
        <div className="flex flex-wrap items-center gap-1.5">
          <a
            href="#session-notes"
            className="inline-flex h-8 items-center rounded-pill border border-border-hairline bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted tabular-nums"
          >
            Session notes ({session.text_blocks.length})
          </a>
          <a
            href="#session-materials"
            className="inline-flex h-8 items-center rounded-pill border border-border-hairline bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted tabular-nums"
          >
            Materials ({session.material_sections.length})
          </a>
          <a
            href="#session-groups"
            className="inline-flex h-8 items-center rounded-pill border border-border-hairline bg-surface px-3 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted tabular-nums"
          >
            Groups ({session.groups.length})
          </a>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {session.lifecycle_state === "LIVE" ? (
            <>
              <CountdownClock mode="elapsed" startedAt={session.started_at} />
              {canEdit ? (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    void handleEndSession();
                  }}
                  className="btn-tactile inline-flex h-8 items-center justify-center rounded-sm bg-primary px-3 text-xs font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
                >
                  End session
                </button>
              ) : null}
            </>
          ) : session.lifecycle_state === "ENDED" && !editWindowExpired ? (
            <CountdownClock
              mode="remaining"
              variant="compact"
              editableUntil={session.editable_until ?? null}
              onExpire={handleEditWindowExpire}
            />
          ) : (
            <span className="inline-flex items-center gap-1 rounded-xs border border-status-slate-border bg-status-slate-soft px-2 py-0.5 text-xs font-semibold text-status-slate-text">
              <Lock className="h-3 w-3" aria-hidden="true" />
              <span>Locked</span>
            </span>
          )}
        </div>
      </nav>

      <article className="space-y-6 rounded-md border border-border-hairline bg-surface p-6 md:p-10">
        <header className="space-y-4 border-b border-border-hairline pb-6">
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="min-w-0 flex-1 space-y-2.5">
              {canEdit && editingTitle ? (
                <form
                  onSubmit={(event) => {
                    void handleSaveTitle(event);
                  }}
                  className="flex flex-wrap items-center gap-2"
                  noValidate
                >
                  <label htmlFor="session-title-input" className="sr-only">
                    Session title
                  </label>
                  <input
                    id="session-title-input"
                    type="text"
                    value={titleDraft}
                    onChange={(event) => setTitleDraft(event.target.value)}
                    className="h-10 min-w-0 w-full sm:min-w-64 sm:flex-1 rounded-sm border border-border-control bg-surface px-3 text-base font-semibold text-ink-strong"
                  />
                  <button
                    type="submit"
                    disabled={busy}
                    className="btn-tactile inline-flex h-10 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
                  >
                    Save title
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setEditingTitle(false)}
                    className="btn-tactile inline-flex h-10 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                  >
                    Cancel
                  </button>
                </form>
              ) : (
                <div className="flex flex-wrap items-center gap-3">
                  <h1 className="font-display text-2xl font-medium tracking-tight text-ink-strong md:text-3xl">
                    {session.title}
                  </h1>
                  {canEdit ? (
                    <button
                      type="button"
                      aria-label="Edit session title"
                      onClick={() => {
                        setTitleDraft(session.title);
                        setEditingTitle(true);
                        setActionError(null);
                      }}
                      className="btn-tactile inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                    >
                      <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
                      <span>Edit title</span>
                    </button>
                  ) : null}
                </div>
              )}

              <div className="flex flex-wrap items-center gap-2.5 text-sm">
                {session.lifecycle_state === "LIVE" ? (
                  <span className="inline-flex items-center gap-1.5 rounded-xs border border-status-green-border bg-status-green-soft px-2 py-0.5 text-xs font-semibold text-status-green-text">
                    <span
                      className="h-2 w-2 shrink-0 rounded-pill bg-status-green-border"
                      aria-hidden="true"
                    />
                    <span>Live</span>
                  </span>
                ) : session.lifecycle_state === "ENDED" ? (
                  <span className="inline-flex items-center rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-semibold text-status-amber-text">
                    Ended
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 rounded-xs border border-status-slate-border bg-status-slate-soft px-2 py-0.5 text-xs font-semibold text-status-slate-text">
                    <Lock className="h-3 w-3" aria-hidden="true" />
                    <span>Locked</span>
                  </span>
                )}

                {session.subject_code ? (
                  <span className="inline-flex items-center gap-1.5 rounded-xs border border-border-hairline bg-canvas-well px-2 py-0.5 text-xs text-ink-strong">
                    <span className="mono-id font-semibold">
                      {session.subject_code}
                    </span>
                    {session.subject_name ? (
                      <span className="text-ink-muted">
                        {session.subject_name}
                      </span>
                    ) : null}
                  </span>
                ) : null}

                <span className="text-ink-body">
                  Instructor:{" "}
                  <strong className="font-medium text-ink-strong">
                    {session.instructor_name}
                  </strong>
                </span>

                {isStudent && myAttendanceQuery.data?.taken ? (
                  myAttendanceQuery.data.status ? (
                    <span
                      className={`inline-flex items-center gap-1 rounded-xs border px-2 py-0.5 text-xs font-semibold ${TONE_BADGE_CLASS[myAttendanceQuery.data.status.tone]}`}
                    >
                      <ClipboardCheck className="h-3 w-3" aria-hidden="true" />
                      <span>{myAttendanceQuery.data.status.label}</span>
                    </span>
                  ) : (
                    <span className="inline-flex items-center gap-1 rounded-xs border border-status-slate-border bg-status-slate-soft px-2 py-0.5 text-xs font-semibold text-status-slate-text">
                      <ClipboardCheck className="h-3 w-3" aria-hidden="true" />
                      <span>Unmarked</span>
                    </span>
                  )
                ) : null}

                <span className="text-xs tabular-nums text-ink-muted">
                  Started {formatTimestamp(session.started_at)}
                </span>
              </div>
            </div>
          </div>

          {sortedBlockJumps.length >= 3 ? (
            <div className="space-y-2">
              <button
                type="button"
                aria-expanded={jumpIndexOpen}
                onClick={() => setJumpIndexOpen((prev) => !prev)}
                className="inline-flex h-8 items-center gap-1.5 rounded-pill border border-border-hairline bg-canvas-well px-3 text-xs font-medium text-ink-strong hover:bg-rail-hover"
              >
                <List
                  className="h-3.5 w-3.5 text-ink-muted"
                  aria-hidden="true"
                />
                <span>In this session ({sortedBlockJumps.length})</span>
                <ChevronDown
                  className={`h-3.5 w-3.5 text-ink-muted transition-transform duration-150 ${
                    jumpIndexOpen ? "rotate-180" : ""
                  }`}
                  aria-hidden="true"
                />
              </button>

              {jumpIndexOpen ? (
                <ul className="flex flex-wrap gap-2 rounded-sm bg-canvas-well p-3">
                  {sortedBlockJumps.map((item) => (
                    <li key={item.id}>
                      <a
                        href={`#block-${item.id}`}
                        className="inline-flex items-center rounded-xs bg-surface px-2.5 py-1 text-xs font-medium text-primary hover:underline"
                      >
                        {item.title}
                      </a>
                    </li>
                  ))}
                </ul>
              ) : null}
            </div>
          ) : null}

          <section id="session-groups" className="scroll-mt-28 space-y-2.5">
            <div className="eyebrow-label">Participating groups</div>
            <div className="flex flex-wrap items-center gap-2.5">
              <ParticipatingGroups
                groups={session.groups}
                size="detail"
                linkable
                canRemove={canEdit}
                busy={busy}
                onRemove={(groupId, subBatchId) => {
                  handleRemoveGroup(groupId, subBatchId);
                }}
              />

              {canEdit && !addingGroupOpen ? (
                <button
                  type="button"
                  disabled={busy}
                  onClick={handleOpenAddGroup}
                  className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50"
                >
                  <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                  <span>
                    {session.group_type === "ACADEMIC"
                      ? "Edit audiences"
                      : "Add group"}
                  </span>
                </button>
              ) : null}
            </div>

            {canEdit && session.groups.length <= 1 ? (
              <p className="text-xs text-ink-muted">
                At least one participating group is required on a teaching
                session.
              </p>
            ) : null}

            {canEdit && addingGroupOpen ? (
              <form
                onSubmit={(event) => {
                  handleAddGroup(event);
                }}
                className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-3"
              >
                {session.group_type === "ACADEMIC" ? (
                  <AudienceTreePicker
                    groups={openAcademicGroupsQuery.data ?? []}
                    knownGroupsById={knownAcademicGroups}
                    fallbackGroupLabels={fallbackGroupLabels}
                    subBatchesByGroup={subBatchesByGroup}
                    loadingSubBatchesByGroup={loadingSubBatchesByGroup}
                    value={selectedAudiencesDraft}
                    onChange={setSelectedAudiencesDraft}
                    onExpandGroup={(group) => {
                      void handleExpandAudienceGroup(group);
                    }}
                    searchQuery={addGroupSearch}
                    onSearchQueryChange={setAddGroupSearch}
                    liveSessions={
                      session.lifecycle_state === "LIVE"
                        ? (liveSessionsQuery.data ?? [])
                        : []
                    }
                    isLoading={openAcademicGroupsQuery.isFetching}
                    disabled={busy}
                  />
                ) : (
                  <div className="min-w-0 w-full sm:min-w-64">
                    <Combobox
                      id="add-participating-group"
                      label="Add open special group"
                      value={selectedGroupToAdd}
                      options={addableGroupOptions}
                      onChange={setSelectedGroupToAdd}
                      onQueryChange={setAddGroupSearch}
                      isLoading={openSpecialGroupsQuery.isFetching}
                      placeholder="Type to search open groups..."
                    />
                  </div>
                )}
                <div className="flex flex-wrap items-center justify-end gap-2">
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => {
                      setAddingGroupOpen(false);
                      setSelectedGroupToAdd("");
                      setAddGroupSearch("");
                      setActionError(null);
                    }}
                    className="btn-tactile inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={
                      busy ||
                      (session.group_type === "ACADEMIC"
                        ? selectedAudiencesDraft.length === 0
                        : !selectedGroupToAdd)
                    }
                    className="btn-tactile inline-flex h-9 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
                  >
                    {session.group_type === "ACADEMIC"
                      ? "Save audiences"
                      : "Add group"}
                  </button>
                </div>
              </form>
            ) : null}
          </section>

          {session.lifecycle_state === "ENDED" && !editWindowExpired ? (
            <AlertBanner
              variant="warning"
              message={
                <CountdownClock
                  mode="remaining"
                  variant="banner"
                  editableUntil={session.editable_until ?? null}
                  onExpire={handleEditWindowExpire}
                />
              }
              action={
                canEdit ? (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setDeleteDialogOpen(true)}
                    className="btn-tactile inline-flex h-8 items-center gap-1.5 rounded-sm bg-status-red-text px-3 text-xs font-medium text-surface shadow-primary hover:opacity-90 disabled:opacity-50"
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>Delete session</span>
                  </button>
                ) : undefined
              }
            />
          ) : null}

          {session.lifecycle_state === "LOCKED" ? (
            <AlertBanner
              variant="info"
              message={`Locked — edits closed on ${lockedTimestamp}.`}
            />
          ) : null}
        </header>

        {actionError ? (
          <AlertBanner variant="error" message={actionError} />
        ) : null}

        {showStaffAttendanceTab ? (
          <Tabs
            value={activeSessionTab}
            onValueChange={(value) =>
              setActiveSessionTab(value as "content" | "attendance")
            }
          >
            <TabsList
              aria-label="Session workspace view"
              className="w-full justify-start gap-1 border-b border-border-hairline"
            >
              <TabsTrigger
                value="content"
                className="inline-flex h-10 shrink-0 items-center gap-1.5 border-b-2 border-transparent px-3 text-sm font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong data-[state=active]:border-primary data-[state=active]:text-ink-strong"
              >
                <FileText className="h-3.5 w-3.5" aria-hidden="true" />
                <span>Materials &amp; Notes</span>
              </TabsTrigger>
              <TabsTrigger
                value="attendance"
                className="inline-flex h-10 shrink-0 items-center gap-1.5 border-b-2 border-transparent px-3 text-sm font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong data-[state=active]:border-primary data-[state=active]:text-ink-strong"
              >
                <ClipboardCheck className="h-3.5 w-3.5" aria-hidden="true" />
                <span>Attendance</span>
              </TabsTrigger>
            </TabsList>
          </Tabs>
        ) : null}

        {showStaffAttendanceTab &&
        person &&
        activeSessionTab === "attendance" ? (
          <SessionAttendanceTab
            sessionId={session.id}
            lifecycleState={session.lifecycle_state}
            viewerRole={person.active_role}
            canEditWindow={canEdit}
          />
        ) : (
          <>
            <Suspense
              fallback={
                <div
                  className="h-24 w-full animate-pulse motion-reduce:animate-none rounded-md bg-surface-muted"
                  role="status"
                  aria-label="Loading session notes"
                />
              }
            >
              <TextBlockEditor
                sessionSlug={session.slug}
                blocks={session.text_blocks}
                canEdit={canEdit}
                onSessionChanged={refreshSession}
              />
            </Suspense>

            <div
              id="session-materials"
              className="scroll-mt-28 space-y-4 border-t border-border-hairline pt-6"
            >
              {canEdit ? (
                <div className="space-y-3">
                  {folderUploaderOpen ? (
                    <FileUploader
                      sessionId={session.id}
                      mode="timeline"
                      existingSections={session.material_sections.map((s) => ({
                        id: s.id,
                        name: s.name,
                      }))}
                      onUploadComplete={async () => {
                        setFolderUploaderOpen(false);
                        await refreshSession();
                      }}
                      onCancel={() => setFolderUploaderOpen(false)}
                    />
                  ) : (
                    <div className="flex flex-wrap items-center justify-between gap-3 rounded-md bg-canvas-well p-4">
                      <div className="space-y-0.5">
                        <p className="text-sm font-semibold text-ink-strong">
                          Upload material folders
                        </p>
                        <p className="text-xs text-ink-muted">
                          Max{" "}
                          {formatBytes(
                            authConfigQuery.data?.max_upload_bytes ??
                              200 * 1024 * 1024,
                          )}{" "}
                          per file. Folders up to 2 levels. No .zip or archive
                          files.
                        </p>
                      </div>
                      <button
                        type="button"
                        onClick={() => setFolderUploaderOpen(true)}
                        className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover"
                      >
                        <FolderUp className="h-4 w-4" aria-hidden="true" />
                        <span>+ Upload Folder(s)</span>
                      </button>
                    </div>
                  )}
                </div>
              ) : null}

              <MaterialSectionAccordion
                sessionId={session.id}
                sessionSlug={session.slug}
                sections={session.material_sections}
                canEdit={canEdit}
                onSessionChanged={refreshSession}
              />
            </div>
          </>
        )}
      </article>

      <Dialog
        open={Boolean(canEdit && deleteDialogOpen)}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            setDeleteDialogOpen(false);
          }
        }}
      >
        <DialogContent
          showCloseButton={false}
          aria-labelledby="delete-session-dialog-title"
          className="m-auto w-full sm:max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
        >
          <DialogTitle className="sr-only">Delete session</DialogTitle>
          <DialogDescription className="sr-only">
            Confirm deleting this teaching session
          </DialogDescription>
          <div className="space-y-4">
            <div className="flex items-center justify-between border-b border-border-hairline pb-3">
              <h2
                id="delete-session-dialog-title"
                className="text-lg font-semibold text-ink-strong"
              >
                Delete session
              </h2>
              <button
                type="button"
                onClick={() => setDeleteDialogOpen(false)}
                aria-label="Close dialog"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </button>
            </div>

            <p className="text-sm text-ink-body">
              Delete {session.title}? This removes all text blocks and uploaded
              files.
            </p>

            <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
              <button
                type="button"
                disabled={busy}
                onClick={() => setDeleteDialogOpen(false)}
                className="btn-tactile inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  void handleDeleteSession();
                }}
                className="btn-tactile inline-flex h-10 items-center justify-center rounded-sm bg-status-red-text px-4 text-sm font-medium text-surface shadow-primary hover:opacity-90 disabled:opacity-50"
              >
                Delete session
              </button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
