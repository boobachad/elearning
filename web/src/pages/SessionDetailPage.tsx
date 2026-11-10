import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  FolderUp,
  Lock,
  Pencil,
  Plus,
  Trash2,
  X,
} from "lucide-react";
import { type FormEvent, useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  ApiRequestError,
  apiClient,
  type SpecialGroup,
  type TeachingSessionDetail,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { canMutateSessionContent } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";
import { Combobox, type ComboboxOption } from "../components/Combobox";
import { MaterialSectionAccordion } from "../components/MaterialSectionAccordion";
import { PreflightUploader } from "../components/PreflightUploader";
import { TextBlockEditor } from "../components/TextBlockEditor";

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

function formatTimestamp(iso: string | null | undefined): string {
  if (!iso) {
    return "—";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return date.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function formatRemainingCountdown(
  editableUntil: string | null | undefined,
  nowMs: number,
): string {
  if (!editableUntil) {
    return "window expired";
  }
  const targetMs = new Date(editableUntil).getTime();
  if (Number.isNaN(targetMs)) {
    return "window expired";
  }
  const diffMs = Math.max(0, targetMs - nowMs);
  if (diffMs === 0) {
    return "0m remaining";
  }
  const totalMinutes = Math.floor(diffMs / 60_000);
  const hours = Math.floor(totalMinutes / 60);
  const minutes = totalMinutes % 60;
  if (hours > 0) {
    return `${hours}h ${minutes}m remaining`;
  }
  const seconds = Math.floor((diffMs % 60_000) / 1000);
  if (minutes > 0) {
    return `${minutes}m remaining`;
  }
  return `${seconds}s remaining`;
}

/** Teaching session timeline workspace with GFM text blocks, flat material sections, and 24h lock enforcement. */
export function SessionDetailPage() {
  const { slug = "" } = useParams<{ slug: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { person } = useAuth();

  const [editingTitle, setEditingTitle] = useState(false);
  const [titleDraft, setTitleDraft] = useState("");
  const [addingGroupOpen, setAddingGroupOpen] = useState(false);
  const [selectedGroupToAdd, setSelectedGroupToAdd] = useState("");
  const [folderUploaderOpen, setFolderUploaderOpen] = useState(false);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [nowMs, setNowMs] = useState(() => Date.now());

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

  useEffect(() => {
    if (session?.lifecycle_state !== "ENDED") {
      return;
    }
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, [session?.lifecycle_state]);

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

  const openAcademicGroupsQuery = useQuery({
    queryKey: ["academic-groups", "open-for-session-edit"],
    enabled: Boolean(
      canEdit && addingGroupOpen && session?.group_type === "ACADEMIC",
    ),
    queryFn: async (): Promise<AcademicGroup[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: { query: { lifecycle: "OPEN" } },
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
    queryKey: ["special-groups", "open-for-session-edit"],
    enabled: Boolean(
      canEdit && addingGroupOpen && session?.group_type === "SPECIAL",
    ),
    queryFn: async (): Promise<SpecialGroup[]> => {
      const res = await apiClient.GET("/api/v1/special-groups", {
        params: { query: { lifecycle: "OPEN" } },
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

  const refreshSession = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["session-detail", slug] }),
      queryClient.invalidateQueries({ queryKey: ["sessions"] }),
    ]);
  };

  const handleSaveTitle = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!session || busy) {
      return;
    }
    const trimmed = titleDraft.trim();
    if (!trimmed) {
      setActionError("Session title is required.");
      return;
    }
    setBusy(true);
    setActionError(null);
    try {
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
      setEditingTitle(false);
      toast.success("Session title updated.");
      await refreshSession();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update session title.",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleEndSession = async () => {
    if (!session || busy) {
      return;
    }
    setBusy(true);
    setActionError(null);
    try {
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
      toast.success("Session ended. Editable for 24 hours.");
      await refreshSession();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError ? err.message : "Unable to end session.",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteSession = async () => {
    if (!session || busy) {
      return;
    }
    setBusy(true);
    setActionError(null);
    try {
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
      setDeleteDialogOpen(false);
      toast.success("Session deleted.");
      await queryClient.invalidateQueries({ queryKey: ["sessions"] });
      navigate("/sessions", { replace: true });
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to delete session.",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleRemoveGroup = async (groupId: string) => {
    if (!session || session.groups.length <= 1 || busy) {
      return;
    }
    setBusy(true);
    setActionError(null);
    try {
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
      toast.success("Removed participating group.");
      await refreshSession();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to remove participating group.",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleAddGroup = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!session || !selectedGroupToAdd || busy) {
      return;
    }
    setBusy(true);
    setActionError(null);
    try {
      const nextIds = Array.from(
        new Set([...session.groups.map((g) => g.id), selectedGroupToAdd]),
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
      setSelectedGroupToAdd("");
      setAddingGroupOpen(false);
      toast.success("Participating group added.");
      await refreshSession();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to add participating group.",
      );
    } finally {
      setBusy(false);
    }
  };

  if (sessionQuery.isPending) {
    return (
      <div className="space-y-4" aria-busy="true">
        <div className="h-8 w-1/3 rounded-xs bg-surface-muted animate-pulse" />
        <div className="h-24 w-full rounded-md bg-surface-muted animate-pulse" />
        <div className="h-48 w-full rounded-md bg-surface-muted animate-pulse" />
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
          className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to Sessions</span>
        </Link>
      </div>

      <header className="space-y-4 border-b border-border-hairline pb-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="min-w-0 flex-1 space-y-2">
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
                  className="inline-flex h-10 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
                >
                  Save title
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setEditingTitle(false)}
                  className="inline-flex h-10 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Cancel
                </button>
              </form>
            ) : (
              <div className="flex flex-wrap items-center gap-2.5">
                <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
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
                    className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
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
                    className="h-2 w-2 rounded-pill bg-status-green-border animate-pulse motion-reduce:animate-none"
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

              <span className="rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong">
                {session.group_type}
              </span>

              {session.subject_code ? (
                <span className="inline-flex items-center gap-1.5 rounded-xs border border-border-hairline bg-surface px-2 py-0.5 text-xs text-ink-strong">
                  <span className="font-mono font-semibold">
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

              <span className="text-xs tabular-nums text-ink-muted">
                Started {formatTimestamp(session.started_at)}
              </span>
            </div>
          </div>

          {canEdit && session.lifecycle_state === "LIVE" ? (
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                void handleEndSession();
              }}
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
            >
              End session
            </button>
          ) : null}
        </div>

        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-semibold uppercase tracking-wide text-ink-muted">
              Participating groups
            </span>
            {session.groups.map((grp) => {
              const isLastGroup = session.groups.length <= 1;
              return (
                <span
                  key={grp.id}
                  className="inline-flex items-center gap-1.5 rounded-xs border border-border-hairline bg-surface px-2.5 py-1 text-xs font-medium text-ink-strong"
                >
                  <Link
                    to={
                      grp.group_type === "ACADEMIC"
                        ? `/groups/${grp.slug}`
                        : `/special-groups/${grp.slug}`
                    }
                    className="hover:text-primary hover:underline"
                  >
                    {grp.name}
                  </Link>
                  {canEdit ? (
                    <button
                      type="button"
                      disabled={isLastGroup || busy}
                      aria-label={`Remove ${grp.name}`}
                      title={
                        isLastGroup
                          ? "Cannot remove the last participating group"
                          : `Remove ${grp.name}`
                      }
                      onClick={() => {
                        void handleRemoveGroup(grp.id);
                      }}
                      className="inline-flex h-4 w-4 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-status-red-text disabled:cursor-not-allowed disabled:opacity-40"
                    >
                      <X className="h-3 w-3" aria-hidden="true" />
                    </button>
                  ) : null}
                </span>
              );
            })}

            {canEdit && !addingGroupOpen ? (
              <button
                type="button"
                disabled={busy}
                onClick={() => setAddingGroupOpen(true)}
                className="inline-flex h-7 items-center gap-1 rounded-xs border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
              >
                <Plus className="h-3 w-3" aria-hidden="true" />
                <span>Add group</span>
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
                void handleAddGroup(event);
              }}
              className="flex flex-wrap items-end gap-2 rounded-sm border border-border-hairline bg-surface p-3"
            >
              <div className="min-w-64 flex-1">
                <Combobox
                  id="add-participating-group"
                  label={`Add OPEN ${session.group_type.toLowerCase()} group`}
                  value={selectedGroupToAdd}
                  options={addableGroupOptions}
                  onChange={setSelectedGroupToAdd}
                  placeholder="Select OPEN group..."
                />
              </div>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setAddingGroupOpen(false);
                  setSelectedGroupToAdd("");
                }}
                className="inline-flex h-10 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={busy || !selectedGroupToAdd}
                className="inline-flex h-10 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
              >
                Add group
              </button>
            </form>
          ) : null}
        </div>

        {session.lifecycle_state === "ENDED" ? (
          <AlertBanner
            variant="warning"
            message={`Editable until ${formatTimestamp(session.editable_until)} (${formatRemainingCountdown(session.editable_until, nowMs)}).`}
            action={
              canEdit ? (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setDeleteDialogOpen(true)}
                  className="inline-flex h-8 items-center gap-1.5 rounded-sm bg-status-red-text px-3 text-xs font-medium text-surface hover:opacity-90 disabled:opacity-50"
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

      <TextBlockEditor
        sessionSlug={session.slug}
        blocks={session.text_blocks}
        canEdit={canEdit}
        onSessionChanged={refreshSession}
      />

      {canEdit ? (
        <div className="space-y-3">
          {folderUploaderOpen ? (
            <PreflightUploader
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
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border-hairline bg-surface p-4">
              <div className="space-y-0.5">
                <p className="text-sm font-semibold text-ink-strong">
                  Upload material folders
                </p>
                <p className="text-xs text-ink-muted">
                  Max 200 MB per file. Folders up to 2 levels. No .zip or
                  archive files.
                </p>
              </div>
              <button
                type="button"
                onClick={() => setFolderUploaderOpen(true)}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover"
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

      {canEdit && deleteDialogOpen ? (
        <dialog
          ref={modalDialogRef}
          aria-labelledby="delete-session-dialog-title"
          onCancel={(event) => {
            event.preventDefault();
            setDeleteDialogOpen(false);
          }}
          className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
        >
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
                className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  void handleDeleteSession();
                }}
                className="inline-flex h-10 items-center justify-center rounded-sm bg-status-red-text px-4 text-sm font-medium text-surface hover:opacity-90 disabled:opacity-50"
              >
                Delete session
              </button>
            </div>
          </div>
        </dialog>
      ) : null}
    </div>
  );
}
