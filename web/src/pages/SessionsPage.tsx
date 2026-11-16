import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Lock, Plus, Search, X } from "lucide-react";
import { type FormEvent, useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  ApiRequestError,
  apiClient,
  type SessionGroupType,
  type SessionLifecycleFilter,
  type SpecialGroup,
  type Subject,
  type TeachingSessionSummary,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { canStartSession, canViewSessionContent } from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";
import { Combobox, type ComboboxOption } from "../components/Combobox";
import { ParticipatingGroups } from "../components/ParticipatingGroups";

type GroupTypeFilter = "ALL" | SessionGroupType;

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

/** Formats an ISO timestamp for session timeline cards. */
export function formatStartedAt(iso: string): string {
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

/** Semantic status badge for LIVE, ENDED, and LOCKED teaching sessions. */
export function SessionStatusBadge({
  state,
}: {
  state: TeachingSessionSummary["lifecycle_state"];
}) {
  if (state === "LIVE") {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-xs border border-status-green-border bg-status-green-soft px-2 py-0.5 text-xs font-semibold text-status-green-text">
        <span
          className="h-2 w-2 rounded-pill bg-status-green-border animate-pulse motion-reduce:animate-none"
          aria-hidden="true"
        />
        <span>LIVE</span>
      </span>
    );
  }
  if (state === "ENDED") {
    return (
      <span className="inline-flex items-center rounded-xs border border-status-amber-border bg-status-amber-soft px-2 py-0.5 text-xs font-semibold text-status-amber-text">
        ENDED
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1 rounded-xs border border-status-slate-border bg-status-slate-soft px-2 py-0.5 text-xs font-semibold text-status-slate-text">
      <Lock className="h-3 w-3" aria-hidden="true" />
      <span>LOCKED</span>
    </span>
  );
}

function StartSessionDialog({
  initialGroupType,
  initialGroupId,
  initialSubjectId,
  onClose,
  onCreated,
}: {
  initialGroupType: SessionGroupType;
  initialGroupId: string;
  initialSubjectId: string;
  onClose: () => void;
  onCreated: (slug: string) => Promise<void>;
}) {
  const [groupType, setGroupType] =
    useState<SessionGroupType>(initialGroupType);
  const [title, setTitle] = useState("");
  const [selectedGroupIds, setSelectedGroupIds] = useState<string[]>(() =>
    initialGroupId ? [initialGroupId] : [],
  );
  const [groupPickerValue, setGroupPickerValue] = useState("");
  const [subjectId, setSubjectId] = useState(initialSubjectId);
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const openAcademicGroupsQuery = useQuery({
    queryKey: ["academic-groups", "open-for-start-session"],
    enabled: groupType === "ACADEMIC",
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
    queryKey: ["special-groups", "open-for-start-session"],
    enabled: groupType === "SPECIAL",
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
      if (lists.length === 0) {
        return [];
      }
      let common = lists[0];
      for (let i = 1; i < lists.length; i += 1) {
        const nextIds = new Set(lists[i].map((s) => s.id));
        common = common.filter((s) => nextIds.has(s.id));
      }
      return common;
    },
    retry: false,
  });

  const selectedSet = useMemo(
    () => new Set(selectedGroupIds),
    [selectedGroupIds],
  );

  const availableGroups = useMemo(() => {
    if (groupType === "ACADEMIC") {
      return (openAcademicGroupsQuery.data ?? []).map((g) => ({
        id: g.id,
        label: g.label,
        hint: g.anchor_id,
      }));
    }
    return (openSpecialGroupsQuery.data ?? []).map((g) => ({
      id: g.id,
      label: g.name,
      hint: g.anchor_id,
    }));
  }, [groupType, openAcademicGroupsQuery.data, openSpecialGroupsQuery.data]);

  const groupOptions = useMemo<ComboboxOption[]>(
    () =>
      availableGroups
        .filter((g) => !selectedSet.has(g.id))
        .map((g) => ({
          value: g.id,
          label: g.label,
          hint: g.hint,
        })),
    [availableGroups, selectedSet],
  );

  const selectedGroupDetails = useMemo(
    () =>
      selectedGroupIds.map((id) => {
        const match = availableGroups.find((g) => g.id === id);
        return { id, label: match?.label ?? id };
      }),
    [availableGroups, selectedGroupIds],
  );

  const subjectOptions = useMemo<ComboboxOption[]>(
    () =>
      (mappedSubjectsQuery.data ?? []).map((s) => ({
        value: s.id,
        label: `${s.subject_code} — ${s.name}`,
      })),
    [mappedSubjectsQuery.data],
  );

  const handleGroupTypeChange = (nextType: SessionGroupType) => {
    setGroupType(nextType);
    setSelectedGroupIds([]);
    setGroupPickerValue("");
    setSubjectId("");
    setErrorMessage(null);
  };

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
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

    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/sessions", {
        body:
          groupType === "ACADEMIC"
            ? {
                title: trimmedTitle,
                group_type: "ACADEMIC",
                subject_id: subjectId,
                academic_group_ids: selectedGroupIds,
              }
            : {
                title: trimmedTitle,
                group_type: "SPECIAL",
                subject_id: null,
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
      toast.success("Teaching session started.");
      await onCreated(res.data.slug);
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to start teaching session.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="start-session-dialog-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="start-session-dialog-title"
            className="text-lg font-semibold text-ink-strong"
          >
            Start session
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

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form
          onSubmit={(event) => {
            void handleSubmit(event);
          }}
          className="space-y-4"
          noValidate
        >
          <div className="space-y-1.5">
            <label
              htmlFor="start-session-group-type"
              className="block text-sm font-medium text-ink-strong"
            >
              Group type
            </label>
            <select
              id="start-session-group-type"
              value={groupType}
              onChange={(event) =>
                handleGroupTypeChange(event.target.value as SessionGroupType)
              }
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ACADEMIC">Academic groups</option>
              <option value="SPECIAL">Special groups</option>
            </select>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="start-session-title"
              className="block text-sm font-medium text-ink-strong"
            >
              Session title
            </label>
            <input
              id="start-session-title"
              type="text"
              required
              value={title}
              onChange={(event) => setTitle(event.target.value)}
              placeholder="e.g. Week 3: Graph Traversal"
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted"
            />
          </div>

          <div className="space-y-2">
            <Combobox
              id="start-session-group-picker"
              label={
                groupType === "ACADEMIC"
                  ? "Participating OPEN academic groups"
                  : "Participating OPEN special groups"
              }
              value={groupPickerValue}
              options={groupOptions}
              onChange={(nextId) => {
                if (nextId && !selectedSet.has(nextId)) {
                  setSelectedGroupIds((prev) => [...prev, nextId]);
                  setGroupPickerValue("");
                  setSubjectId("");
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
                        setSubjectId("");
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

          {groupType === "ACADEMIC" ? (
            <Combobox
              id="start-session-subject"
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
          ) : null}

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            <button
              type="button"
              disabled={submitting}
              onClick={onClose}
              className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
            >
              {submitting ? "Starting..." : "Start session"}
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

/** Shared session summary list enforcing No Peeping on peer instructor sessions. */
export function SessionSummaryList({
  sessions,
  viewerRole,
  viewerId,
  emptyMessage,
}: {
  sessions: readonly TeachingSessionSummary[];
  viewerRole: Parameters<typeof canViewSessionContent>[0];
  viewerId: string;
  emptyMessage: string;
}) {
  if (sessions.length === 0) {
    return <p className="p-6 text-sm text-ink-muted">{emptyMessage}</p>;
  }

  return (
    <ul className="divide-y divide-border-hairline border-t border-border-hairline">
      {sessions.map((sess) => {
        const canOpen = canViewSessionContent(
          viewerRole,
          sess.instructor_id,
          viewerId,
        );

        return (
          <li key={sess.id} className="p-4 hover:bg-canvas">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0 flex-1 space-y-1.5">
                <div className="flex flex-wrap items-center gap-2">
                  {canOpen ? (
                    <Link
                      to={`/sessions/${sess.slug}`}
                      className="text-base font-semibold text-primary hover:underline"
                    >
                      {sess.title}
                    </Link>
                  ) : (
                    <span className="text-base font-semibold text-ink-strong">
                      {sess.title}
                    </span>
                  )}

                  <SessionStatusBadge state={sess.lifecycle_state} />

                  {sess.subject_code ? (
                    <span className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-surface px-2 py-0.5 text-xs text-ink-strong">
                      <span className="font-mono font-semibold">
                        {sess.subject_code}
                      </span>
                      {sess.subject_name ? (
                        <span className="text-ink-muted">
                          {sess.subject_name}
                        </span>
                      ) : null}
                    </span>
                  ) : null}
                </div>

                <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
                  <span>Instructor: {sess.instructor_name}</span>
                  <span aria-hidden="true">·</span>
                  <span className="tabular-nums">
                    Started {formatStartedAt(sess.started_at)}
                  </span>
                </div>

                {sess.groups.length > 0 ? (
                  <div className="flex flex-wrap items-center gap-2 pt-0.5">
                    <ParticipatingGroups groups={sess.groups} />
                  </div>
                ) : null}
              </div>

              {canOpen ? (
                <Link
                  to={`/sessions/${sess.slug}`}
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Open session
                </Link>
              ) : (
                <span className="text-xs text-ink-muted">Metadata only</span>
              )}
            </div>
          </li>
        );
      })}
    </ul>
  );
}

/** Teaching sessions list with search, group/lifecycle filters, No Peeping enforcement, and Start Session modal. */
export function SessionsPage() {
  const { person } = useAuth();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const [q, setQ] = useState("");
  const [groupTypeFilter, setGroupTypeFilter] =
    useState<GroupTypeFilter>("ALL");
  const [lifecycleFilter, setLifecycleFilter] =
    useState<SessionLifecycleFilter>("ALL");
  const [startModalOpen, setStartModalOpen] = useState(
    () => searchParams.get("start") === "1",
  );

  const canStart = person ? canStartSession(person.active_role) : false;

  useEffect(() => {
    if (searchParams.get("start") === "1" && canStart) {
      setStartModalOpen(true);
    }
  }, [canStart, searchParams]);

  const initialGroupType: SessionGroupType =
    searchParams.get("group_type") === "SPECIAL" ? "SPECIAL" : "ACADEMIC";
  const initialGroupId =
    initialGroupType === "SPECIAL"
      ? (searchParams.get("special_group_id") ?? "")
      : (searchParams.get("academic_group_id") ?? "");
  const initialSubjectId = searchParams.get("subject_id") ?? "";

  const sessionsQuery = useQuery({
    queryKey: ["sessions", q, groupTypeFilter, lifecycleFilter],
    queryFn: async (): Promise<TeachingSessionSummary[]> => {
      const res = await apiClient.GET("/api/v1/sessions", {
        params: {
          query: {
            q: q.trim() || undefined,
            group_type: groupTypeFilter === "ALL" ? undefined : groupTypeFilter,
            lifecycle_state:
              lifecycleFilter === "ALL" ? undefined : lifecycleFilter,
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load teaching sessions.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const closeStartModal = () => {
    setStartModalOpen(false);
    if (searchParams.has("start")) {
      const next = new URLSearchParams(searchParams);
      next.delete("start");
      next.delete("group_type");
      next.delete("academic_group_id");
      next.delete("special_group_id");
      next.delete("subject_id");
      setSearchParams(next, { replace: true });
    }
  };

  const sessions = sessionsQuery.data ?? [];

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
            Teaching sessions
          </h1>
        </div>

        {canStart ? (
          <button
            type="button"
            onClick={() => setStartModalOpen(true)}
            className="inline-flex h-10 items-center gap-1.5 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            <span>Start session</span>
          </button>
        ) : null}
      </header>

      <section
        aria-label="Filter sessions"
        className="rounded-md border border-border-hairline bg-surface p-4"
      >
        <div className="grid grid-cols-1 gap-4 md:grid-cols-4 md:items-end">
          <div className="md:col-span-2 space-y-1.5">
            <label
              htmlFor="sessions-search-q"
              className="block text-sm font-medium text-ink-strong"
            >
              Search sessions
            </label>
            <div className="relative">
              <Search
                className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
                aria-hidden="true"
              />
              <input
                id="sessions-search-q"
                type="search"
                value={q}
                onChange={(event) => setQ(event.target.value)}
                placeholder="Search title, subject, or group..."
                className="h-10 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="sessions-group-type-filter"
              className="block text-sm font-medium text-ink-strong"
            >
              Group type
            </label>
            <select
              id="sessions-group-type-filter"
              value={groupTypeFilter}
              onChange={(event) =>
                setGroupTypeFilter(event.target.value as GroupTypeFilter)
              }
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ALL">ALL</option>
              <option value="ACADEMIC">ACADEMIC</option>
              <option value="SPECIAL">SPECIAL</option>
            </select>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="sessions-lifecycle-filter"
              className="block text-sm font-medium text-ink-strong"
            >
              Lifecycle
            </label>
            <select
              id="sessions-lifecycle-filter"
              value={lifecycleFilter}
              onChange={(event) =>
                setLifecycleFilter(event.target.value as SessionLifecycleFilter)
              }
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
            >
              <option value="ALL">ALL</option>
              <option value="LIVE">LIVE</option>
              <option value="ENDED">ENDED</option>
              <option value="LOCKED">LOCKED</option>
            </select>
          </div>
        </div>

        <div className="mt-3 flex justify-end">
          <button
            type="button"
            onClick={() => {
              setQ("");
              setGroupTypeFilter("ALL");
              setLifecycleFilter("ALL");
            }}
            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
          >
            Clear filters
          </button>
        </div>
      </section>

      {sessionsQuery.error ? (
        <AlertBanner
          variant="error"
          message={
            sessionsQuery.error instanceof ApiRequestError
              ? sessionsQuery.error.message
              : "Unable to load teaching sessions."
          }
        />
      ) : null}

      <section className="rounded-md border border-border-hairline bg-surface">
        {sessionsQuery.isPending ? (
          <div className="space-y-3 p-5" aria-busy="true">
            <div className="h-5 w-1/3 rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-14 w-full rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-14 w-full rounded-xs bg-surface-muted animate-pulse" />
          </div>
        ) : person ? (
          <SessionSummaryList
            sessions={sessions}
            viewerRole={person.active_role}
            viewerId={person.id}
            emptyMessage="No teaching sessions match your current filters."
          />
        ) : null}
      </section>

      {canStart && startModalOpen ? (
        <StartSessionDialog
          initialGroupType={initialGroupType}
          initialGroupId={initialGroupId}
          initialSubjectId={initialSubjectId}
          onClose={closeStartModal}
          onCreated={async (createdSlug) => {
            closeStartModal();
            await queryClient.invalidateQueries({ queryKey: ["sessions"] });
            navigate(`/sessions/${createdSlug}`);
          }}
        />
      ) : null}
    </div>
  );
}
