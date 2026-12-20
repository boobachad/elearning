import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  ChevronDown,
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
  useEffect,
  useMemo,
  useState,
} from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  ApiRequestError,
  apiClient,
  type SessionTextBlock,
  type SpecialGroup,
  type TeachingSessionDetail,
  toApiRequestError,
} from "@/api/client";
import { useAuth } from "@/auth/AuthProvider";
import { canMutateSessionContent } from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import { CountdownClock } from "@/components/CountdownClock";
import { ParticipatingGroups } from "@/components/ParticipatingGroups";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { FileUploader } from "@/features/sessions/FileUploader";
import { MaterialSectionAccordion } from "@/features/sessions/MaterialSectionAccordion";
import { formatTimestamp } from "@/lib/date";
import { formatBytes } from "@/lib/format";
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
    retry: false,
    staleTime: 5 * 60 * 1000,
  });
  const { slug = "" } = useParams<{ slug: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { person } = useAuth();

  const [editingTitle, setEditingTitle] = useState(false);
  const [titleDraft, setTitleDraft] = useState("");
  const [addingGroupOpen, setAddingGroupOpen] = useState(false);
  const [addGroupSearch, setAddGroupSearch] = useState("");
  const [selectedGroupToAdd, setSelectedGroupToAdd] = useState("");
  const [folderUploaderOpen, setFolderUploaderOpen] = useState(false);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
  const [jumpIndexOpen, setJumpIndexOpen] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const sessionQuery = useQuery({
    queryKey: ["session-detail", slug],
    enabled: Boolean(slug),
    queryFn: async (): Promise<TeachingSessionDetail> => {
      const res = await apiClient.GET("/api/v1/sessions/{slug}", {
        params: { path: { slug } },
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
    retry: false,
  });

  const session = sessionQuery.data;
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
    void queryClient.invalidateQueries({ queryKey: ["session", slug] });
    void queryClient.invalidateQueries({ queryKey: ["sessions"] });
  };

  const canEdit = Boolean(
    person &&
      session &&
      canMutateSessionContent(
        person.active_role,
        session.instructor_id,
        person.id,
        session.lifecycle_state,
      ),
  );

  const isSubBatchLocked = Boolean(session?.sub_batch);
  const trimmedAddGroupSearch = addGroupSearch.trim();

  const openAcademicGroupsQuery = useQuery({
    queryKey: [
      "academic-groups",
      "open-for-session-edit",
      trimmedAddGroupSearch,
    ],
    enabled: Boolean(
      canEdit &&
        !isSubBatchLocked &&
        addingGroupOpen &&
        session?.group_type === "ACADEMIC",
    ),
    queryFn: async ({ signal }): Promise<AcademicGroup[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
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
          "Unable to load OPEN academic groups.",
        );
      }
      return res.data.items.filter((g) => g.lifecycle_state === "OPEN");
    },
    retry: false,
  });

  const openSpecialGroupsQuery = useQuery({
    queryKey: [
      "special-groups",
      "open-for-session-edit",
      trimmedAddGroupSearch,
    ],
    enabled: Boolean(
      canEdit &&
        !isSubBatchLocked &&
        addingGroupOpen &&
        session?.group_type === "SPECIAL",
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
          "Unable to load OPEN special groups.",
        );
      }
      return res.data.items.filter((g) => g.lifecycle_state === "OPEN");
    },
    retry: false,
  });

  const addableGroupOptions = useMemo<ComboboxOption[]>(() => {
    if (!session) {
      return [];
    }
    const currentIds = new Set(session.groups.map((g) => g.id));
    if (session.group_type === "ACADEMIC") {
      return (openAcademicGroupsQuery.data ?? [])
        .filter((g) => !currentIds.has(g.id))
        .map((g) => ({ value: g.id, label: g.label, hint: g.anchor_id }));
    }
    return (openSpecialGroupsQuery.data ?? [])
      .filter((g) => !currentIds.has(g.id))
      .map((g) => ({ value: g.id, label: g.name, hint: g.anchor_id }));
  }, [openAcademicGroupsQuery.data, openSpecialGroupsQuery.data, session]);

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
      queryClient.invalidateQueries({ queryKey: ["session-detail", slug] }),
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
    mutationFn: async (groupId: string) => {
      if (!session) {
        throw new Error("Session unavailable.");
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
      await refreshSession();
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
    mutationFn: async (groupIdToAdd: string) => {
      if (!session) {
        throw new Error("Session unavailable.");
      }
      const nextIds = Array.from(
        new Set([...session.groups.map((g) => g.id), groupIdToAdd]),
      );
      const res = await apiClient.PUT("/api/v1/sessions/{slug}/groups", {
        params: { path: { slug: session.slug } },
        body:
          session.group_type === "ACADEMIC"
            ? { academic_group_ids: nextIds }
            : { special_group_ids: nextIds },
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
      toast.success("Participating group added.");
      await refreshSession();
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to add participating group.",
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

  const handleRemoveGroup = (groupId: string) => {
    if (!session || session.groups.length <= 1 || busy) {
      return;
    }
    setActionError(null);
    removeGroupMutation.mutate(groupId);
  };

  const handleAddGroup = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!session || !selectedGroupToAdd || busy) {
      return;
    }
    setActionError(null);
    addGroupMutation.mutate(selectedGroupToAdd);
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
        className="sticky top-14 z-10 flex flex-wrap items-center justify-between gap-3 rounded-md border border-border-hairline bg-canvas/95 px-4 py-2.5 backdrop-blur-xs"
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

      <article className="space-y-6 rounded-lg border border-border-hairline bg-surface p-6 md:p-10">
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
                    className="h-10 min-w-64 flex-1 rounded-sm border border-border-control bg-surface px-3 text-base font-semibold text-ink-strong"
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
                    <span>LIVE</span>
                  </span>
                ) : session.lifecycle_state === "ENDED" ? (
                  <span className="inline-flex items-center rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-semibold text-status-amber-text">
                    ENDED
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 rounded-xs border border-status-slate-border bg-status-slate-soft px-2 py-0.5 text-xs font-semibold text-status-slate-text">
                    <Lock className="h-3 w-3" aria-hidden="true" />
                    <span>LOCKED</span>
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

                {session.sub_batch ? (
                  <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-tint px-2 py-0.5 text-xs font-medium text-primary-hover">
                    Sub-batch: {session.sub_batch.name}
                  </span>
                ) : null}

                <span className="text-ink-body">
                  Instructor:{" "}
                  <strong className="font-medium text-ink-strong">
                    {session.instructor_name}
                  </strong>
                </span>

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

          <section id="session-groups" className="space-y-2.5">
            <div className="eyebrow-label">Participating groups</div>
            <div className="flex flex-wrap items-center gap-2.5">
              <ParticipatingGroups
                groups={session.groups}
                size="detail"
                linkable
                canRemove={canEdit && !isSubBatchLocked}
                subBatch={session.sub_batch}
                busy={busy}
                onRemove={(groupId) => {
                  void handleRemoveGroup(groupId);
                }}
              />

              {canEdit && !isSubBatchLocked && !addingGroupOpen ? (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setAddingGroupOpen(true)}
                  className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50"
                >
                  <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                  <span>Add group</span>
                </button>
              ) : null}
            </div>

            {session.sub_batch ? (
              <p className="text-xs text-ink-muted">
                Participating groups are locked to sub-batch{" "}
                <strong className="font-medium text-ink-strong">
                  {session.sub_batch.name}
                </strong>
                .
              </p>
            ) : canEdit && session.groups.length <= 1 ? (
              <p className="text-xs text-ink-muted">
                At least one participating group is required on a teaching
                session.
              </p>
            ) : null}

            {canEdit && !isSubBatchLocked && addingGroupOpen ? (
              <form
                onSubmit={(event) => {
                  void handleAddGroup(event);
                }}
                className="flex flex-wrap items-end gap-2 rounded-sm border border-border-hairline bg-canvas-well p-3"
              >
                <div className="min-w-64 flex-1">
                  <Combobox
                    id="add-participating-group"
                    label={`Add OPEN ${session.group_type.toLowerCase()} group`}
                    value={selectedGroupToAdd}
                    options={addableGroupOptions}
                    onChange={setSelectedGroupToAdd}
                    onQueryChange={setAddGroupSearch}
                    isLoading={
                      session.group_type === "ACADEMIC"
                        ? openAcademicGroupsQuery.isFetching
                        : openSpecialGroupsQuery.isFetching
                    }
                    placeholder="Type to search OPEN groups..."
                  />
                </div>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    setAddingGroupOpen(false);
                    setSelectedGroupToAdd("");
                  }}
                  className="btn-tactile inline-flex h-10 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busy || !selectedGroupToAdd}
                  className="btn-tactile inline-flex h-10 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
                >
                  Add group
                </button>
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
          className="space-y-4 border-t border-border-hairline pt-6"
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
          className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover"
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
