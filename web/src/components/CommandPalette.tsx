import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  ArrowRight,
  BookOpen,
  CalendarClock,
  Clock,
  FolderKanban,
  GraduationCap,
  Search,
  User,
  UserCog,
  X,
} from "lucide-react";
import { type KeyboardEvent, useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import { formatRole } from "@/lib/format";
import { buildWorkspaceNavItems } from "@/lib/nav";
import { type ThemePreference, useThemeStore } from "@/stores/useThemeStore";
import { useUiStore } from "@/stores/useUiStore";
import {
  ApiRequestError,
  apiClient,
  type CurrentPersonResponse,
  type Role,
} from "../api/client";
import { canViewSessionContent, canViewSubjects } from "../auth/roles";

export interface CommandPaletteProps {
  person: CurrentPersonResponse;
  onSwitchRole: (role: Role) => Promise<unknown>;
}

type PaletteScope =
  | "Teaching Sessions"
  | "Academic Groups"
  | "Special Groups"
  | "Subjects"
  | "People";

type PaletteGroup =
  | "Recent"
  | "Search in"
  | "Teaching Sessions"
  | "Academic Groups"
  | "Special Groups"
  | "Subjects"
  | "People"
  | "Navigation"
  | "Switch Role"
  | "Appearance";

const GROUP_ORDER: readonly PaletteGroup[] = [
  "Recent",
  "Teaching Sessions",
  "Academic Groups",
  "Special Groups",
  "Subjects",
  "People",
  "Navigation",
  "Search in",
  "Switch Role",
  "Appearance",
];

interface PaletteItem {
  id: string;
  group: PaletteGroup;
  label: string;
  meta?: string;
  code?: string;
  to?: string;
  roleSwitch?: Role;
  themeSwitch?: ThemePreference;
  pushScope?: PaletteScope;
}

interface RecentEntry {
  id: string;
  label: string;
  to: string;
  code?: string;
  meta?: string;
}

const RECENTS_STORAGE_PREFIX = "elearn-cmd-recents:";
const MAX_RECENTS = 5;

function normalizeFold(value: string): string {
  return value
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase();
}

function readRecents(storageKey: string): RecentEntry[] {
  try {
    const raw = window.localStorage.getItem(storageKey);
    if (!raw) {
      return [];
    }
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) {
      return [];
    }
    return parsed
      .filter(
        (entry): entry is RecentEntry =>
          typeof entry === "object" &&
          entry !== null &&
          typeof (entry as { id?: unknown }).id === "string" &&
          typeof (entry as { label?: unknown }).label === "string" &&
          typeof (entry as { to?: unknown }).to === "string",
      )
      .slice(0, MAX_RECENTS);
  } catch {
    return [];
  }
}

function writeRecent(storageKey: string, entry: RecentEntry): RecentEntry[] {
  const existing = readRecents(storageKey).filter(
    (item) => item.to !== entry.to,
  );
  const next = [entry, ...existing].slice(0, MAX_RECENTS);
  try {
    window.localStorage.setItem(storageKey, JSON.stringify(next));
  } catch {
    // Ignore storage quota errors in restricted browsing contexts.
  }
  return next;
}

function HighlightedLabel({ text, query }: { text: string; query: string }) {
  const cleanQuery = normalizeFold(query.trim());
  if (!cleanQuery) {
    return <>{text}</>;
  }
  const foldedText = normalizeFold(text);
  const matchIdx = foldedText.indexOf(cleanQuery);
  if (matchIdx < 0) {
    return <>{text}</>;
  }
  const before = text.slice(0, matchIdx);
  const match = text.slice(matchIdx, matchIdx + cleanQuery.length);
  const after = text.slice(matchIdx + cleanQuery.length);
  return (
    <>
      {before}
      <strong className="font-semibold text-ink-strong underline decoration-primary/40 underline-offset-2">
        {match}
      </strong>
      {after}
    </>
  );
}

function formatLifecycleLabel(state: string): string {
  switch (state) {
    case "LIVE":
      return "Live";
    case "ENDED":
      return "Ended";
    case "OPEN":
      return "Open";
    case "CLOSED":
      return "Closed";
    case "NOT_STARTED":
      return "Not started";
    default:
      return state
        .toLowerCase()
        .replace(/_/g, " ")
        .replace(/^\w/, (ch) => ch.toUpperCase());
  }
}

function buildStaticItems(person: CurrentPersonResponse): PaletteItem[] {
  const role = person.active_role;
  const items: PaletteItem[] = buildWorkspaceNavItems(person).map((nav) => ({
    id: nav.id,
    group: "Navigation",
    label: nav.label,
    ...(nav.shortcut ? { meta: nav.shortcut } : {}),
    to: nav.to,
  }));

  const scopes: PaletteScope[] = [
    "Teaching Sessions",
    "Academic Groups",
    "Special Groups",
  ];
  if (canViewSubjects(role)) {
    scopes.push("Subjects");
  }
  if (role !== "STUDENT") {
    scopes.push("People");
  }
  for (const scope of scopes) {
    items.push({
      id: `scope-${scope}`,
      group: "Search in",
      label: `Search in ${scope}`,
      meta: "Scope",
      pushScope: scope,
    });
  }

  for (const targetRole of person.roles) {
    if (targetRole !== role) {
      items.push({
        id: `role-${targetRole}`,
        group: "Switch Role",
        label: `Switch role to ${formatRole(targetRole)}`,
        meta: "Shift+R",
        roleSwitch: targetRole,
      });
    }
  }

  items.push(
    {
      id: "theme-dark",
      group: "Appearance",
      label: "Switch to dark mode",
      themeSwitch: "dark",
    },
    {
      id: "theme-light",
      group: "Appearance",
      label: "Switch to light mode",
      themeSwitch: "light",
    },
    {
      id: "theme-system",
      group: "Appearance",
      label: "Use system color theme",
      themeSwitch: "system",
    },
  );

  return items;
}

function GroupIcon({ group }: { group: PaletteGroup }) {
  switch (group) {
    case "Recent":
      return (
        <Clock className="h-4 w-4 shrink-0 text-ink-muted" aria-hidden="true" />
      );
    case "Search in":
      return (
        <Search
          className="h-4 w-4 shrink-0 text-ink-muted"
          aria-hidden="true"
        />
      );
    case "Teaching Sessions":
      return (
        <CalendarClock
          className="h-4 w-4 shrink-0 text-ink-muted"
          aria-hidden="true"
        />
      );
    case "Academic Groups":
      return (
        <GraduationCap
          className="h-4 w-4 shrink-0 text-ink-muted"
          aria-hidden="true"
        />
      );
    case "Special Groups":
      return (
        <FolderKanban
          className="h-4 w-4 shrink-0 text-ink-muted"
          aria-hidden="true"
        />
      );
    case "Subjects":
      return (
        <BookOpen
          className="h-4 w-4 shrink-0 text-ink-muted"
          aria-hidden="true"
        />
      );
    case "People":
      return (
        <User className="h-4 w-4 shrink-0 text-ink-muted" aria-hidden="true" />
      );
    case "Switch Role":
      return (
        <UserCog
          className="h-4 w-4 shrink-0 text-ink-muted"
          aria-hidden="true"
        />
      );
    default:
      return (
        <ArrowRight
          className="h-4 w-4 shrink-0 text-ink-muted"
          aria-hidden="true"
        />
      );
  }
}

/** Keyboard-driven command palette backed by CommandDialog (Radix + cmdk) with recents, match bolding, and nested scope stack. */
export function CommandPalette({ person, onSwitchRole }: CommandPaletteProps) {
  const open = useUiStore((s) => s.commandPaletteOpen);
  const setOpen = useUiStore((s) => s.setCommandPaletteOpen);
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [scopeStack, setScopeStack] = useState<PaletteScope[]>([]);

  const recentsKey = `${RECENTS_STORAGE_PREFIX}${person.id}:${person.active_role}`;
  const [recents, setRecents] = useState<RecentEntry[]>(() =>
    typeof window !== "undefined" ? readRecents(recentsKey) : [],
  );

  useEffect(() => {
    if (open) {
      setRecents(readRecents(recentsKey));
    }
  }, [open, recentsKey]);

  useEffect(() => {
    const id = window.setTimeout(() => setDebouncedQuery(query), 180);
    return () => window.clearTimeout(id);
  }, [query]);

  const activeScope = scopeStack[scopeStack.length - 1] ?? null;
  const trimmed = debouncedQuery.trim();
  const shouldFetchRemote =
    open && (trimmed.length >= 2 || activeScope !== null);

  const searchQuery = useQuery({
    queryKey: [
      "command-palette",
      trimmed,
      activeScope,
      person.active_role,
      person.id,
    ],
    enabled: shouldFetchRemote,
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }): Promise<PaletteItem[]> => {
      const limit = activeScope ? 8 : 5;
      const queryParams =
        trimmed.length >= 1 ? { q: trimmed, limit } : { limit };

      const wantSessions = !activeScope || activeScope === "Teaching Sessions";
      const wantGroups = !activeScope || activeScope === "Academic Groups";
      const wantSpecial = !activeScope || activeScope === "Special Groups";
      const wantSubjects =
        canViewSubjects(person.active_role) &&
        (!activeScope || activeScope === "Subjects");
      const wantPeople =
        person.active_role !== "STUDENT" &&
        (!activeScope || activeScope === "People");

      const [sessionsRes, groupsRes, specialRes, subjectsRes, peopleRes] =
        await Promise.allSettled([
          wantSessions
            ? apiClient.GET("/api/v1/sessions", {
                params: { query: queryParams },
                signal,
              })
            : Promise.resolve(null),
          wantGroups
            ? apiClient.GET("/api/v1/academic-groups", {
                params: { query: queryParams },
                signal,
              })
            : Promise.resolve(null),
          wantSpecial
            ? apiClient.GET("/api/v1/special-groups", {
                params: { query: queryParams },
                signal,
              })
            : Promise.resolve(null),
          wantSubjects
            ? apiClient.GET("/api/v1/subjects", {
                params: { query: queryParams },
                signal,
              })
            : Promise.resolve(null),
          wantPeople
            ? apiClient.GET("/api/v1/people", {
                params: { query: queryParams },
                signal,
              })
            : Promise.resolve(null),
        ]);

      const collected: PaletteItem[] = [];

      if (sessionsRes.status === "fulfilled" && sessionsRes.value?.data) {
        for (const session of sessionsRes.value.data.items.slice(0, limit)) {
          if (
            !canViewSessionContent(
              person.active_role,
              session.instructor_id,
              person.id,
            )
          ) {
            continue;
          }
          collected.push({
            id: `session-${session.id}`,
            group: "Teaching Sessions",
            label: session.title,
            code: session.subject_code ?? session.anchor_id,
            meta: `${formatLifecycleLabel(session.lifecycle_state)} · ${session.instructor_name}`,
            to: `/sessions/${session.slug}`,
          });
        }
      }

      if (groupsRes.status === "fulfilled" && groupsRes.value?.data) {
        for (const group of groupsRes.value.data.items.slice(0, limit)) {
          collected.push({
            id: `group-${group.id}`,
            group: "Academic Groups",
            label: group.label,
            code: group.anchor_id,
            meta: formatLifecycleLabel(group.lifecycle_state),
            to: `/groups/${group.slug}`,
          });
        }
      }

      if (specialRes.status === "fulfilled" && specialRes.value?.data) {
        for (const group of specialRes.value.data.items.slice(0, limit)) {
          collected.push({
            id: `special-${group.id}`,
            group: "Special Groups",
            label: group.name,
            code: group.anchor_id,
            meta: formatLifecycleLabel(group.lifecycle_state),
            to: `/special-groups/${group.slug}`,
          });
        }
      }

      if (subjectsRes.status === "fulfilled" && subjectsRes.value?.data) {
        for (const subject of subjectsRes.value.data.items.slice(0, limit)) {
          collected.push({
            id: `subject-${subject.id}`,
            group: "Subjects",
            label: subject.name,
            code: subject.subject_code,
            to: "/subjects",
          });
        }
      }

      if (peopleRes.status === "fulfilled" && peopleRes.value?.data) {
        for (const member of peopleRes.value.data.items.slice(0, limit)) {
          const code = member.enrollment_number ?? member.employee_id;
          collected.push({
            id: `person-${member.id}`,
            group: "People",
            label: member.name,
            ...(code ? { code } : {}),
            meta: member.email,
            to: `/persons/${member.id}`,
          });
        }
      }

      return collected;
    },
  });

  const remoteItems = shouldFetchRemote ? (searchQuery.data ?? []) : [];
  const isSearching = shouldFetchRemote && searchQuery.isFetching;

  const staticItems = useMemo(() => buildStaticItems(person), [person]);

  const groupedItems = useMemo(() => {
    const folded = normalizeFold(debouncedQuery.trim());
    const all: PaletteItem[] = [];

    if (activeScope) {
      all.push(...remoteItems);
    } else {
      if (!folded && recents.length > 0) {
        for (const recent of recents) {
          all.push({
            id: `recent-${recent.id}`,
            group: "Recent",
            label: recent.label,
            ...(recent.code ? { code: recent.code } : {}),
            ...(recent.meta ? { meta: recent.meta } : {}),
            to: recent.to,
          });
        }
      }
      const filteredStatic = folded
        ? staticItems.filter(
            (item) =>
              normalizeFold(item.label).includes(folded) ||
              normalizeFold(item.group).includes(folded),
          )
        : staticItems;
      if (folded.length >= 2) {
        all.push(...remoteItems, ...filteredStatic);
      } else {
        all.push(...filteredStatic);
      }
    }

    const groups = new Map<PaletteGroup, PaletteItem[]>();
    for (const item of all) {
      const existing = groups.get(item.group);
      if (existing) {
        existing.push(item);
      } else {
        groups.set(item.group, [item]);
      }
    }

    return GROUP_ORDER.filter((group) => groups.has(group)).map(
      (group) => [group, groups.get(group) ?? []] as const,
    );
  }, [activeScope, debouncedQuery, recents, remoteItems, staticItems]);

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen);
    if (!nextOpen) {
      setQuery("");
      setScopeStack([]);
    }
  };

  const popScope = () => {
    setScopeStack((prev) => prev.slice(0, -1));
  };

  const handleInputKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229) {
      return;
    }
    if (
      event.key === "Backspace" &&
      query.length === 0 &&
      scopeStack.length > 0
    ) {
      event.preventDefault();
      popScope();
    } else if (event.key === "Escape" && scopeStack.length > 0) {
      event.preventDefault();
      event.stopPropagation();
      popScope();
    }
  };

  const activateItem = async (item: PaletteItem) => {
    if (item.pushScope) {
      const nextScope = item.pushScope;
      setScopeStack((prev) =>
        prev.includes(nextScope) ? prev : [...prev, nextScope],
      );
      setQuery("");
      return;
    }

    handleOpenChange(false);
    if (item.themeSwitch) {
      useThemeStore.getState().setPreference(item.themeSwitch);
      return;
    }
    if (item.to) {
      setRecents(
        writeRecent(recentsKey, {
          id: item.id,
          label: item.label,
          to: item.to,
          ...(item.code ? { code: item.code } : {}),
          ...(item.meta ? { meta: item.meta } : {}),
        }),
      );
      void navigate(item.to);
      return;
    }
    if (item.roleSwitch) {
      try {
        await onSwitchRole(item.roleSwitch);
      } catch (err) {
        toast.error(
          err instanceof ApiRequestError
            ? err.message
            : "Unable to switch role. Please try again.",
        );
      }
    }
  };

  return (
    <CommandDialog
      open={open}
      onOpenChange={handleOpenChange}
      title="Command palette"
      shouldFilter={false}
    >
      {scopeStack.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1.5 border-b border-border-hairline bg-surface-muted px-3 py-1.5 text-xs">
          <span className="text-ink-muted">Scope:</span>
          {scopeStack.map((scope, idx) => (
            <button
              key={scope}
              type="button"
              onClick={() => setScopeStack((prev) => prev.slice(0, idx))}
              className="inline-flex items-center gap-1 rounded-sm border border-border-hairline bg-surface px-2 py-0.5 font-medium text-ink-strong hover:bg-surface-tint"
            >
              <span>{scope}</span>
              <X className="h-3 w-3 text-ink-muted" aria-hidden="true" />
            </button>
          ))}
        </div>
      ) : null}

      <CommandInput
        aria-label="Search workspace"
        value={query}
        onValueChange={setQuery}
        onKeyDown={handleInputKeyDown}
        placeholder={
          activeScope
            ? `Filter ${activeScope.toLowerCase()}…`
            : person.active_role === "STUDENT"
              ? "Search groups, subjects, sessions, or jump…"
              : "Search groups, subjects, sessions, people, or jump…"
        }
      />

      <CommandList className="max-h-112 scrollbar-stable pb-3">
        {isSearching && groupedItems.length === 0 ? (
          <p className="px-3 py-6 text-center text-sm text-ink-muted">
            Searching workspace…
          </p>
        ) : (
          <>
            <CommandEmpty>No matching destinations.</CommandEmpty>
            {groupedItems.map(([group, items]) => (
              <CommandGroup key={group} heading={group}>
                {items.map((item) => (
                  <CommandItem
                    key={item.id}
                    value={item.id}
                    onSelect={() => {
                      void activateItem(item);
                    }}
                    className="justify-between gap-3"
                  >
                    <span className="flex min-w-0 items-center gap-2.5">
                      <GroupIcon group={item.group} />
                      <span title={item.label} className="truncate font-medium">
                        <HighlightedLabel text={item.label} query={trimmed} />
                      </span>
                      {item.code ? (
                        <span className="mono-id shrink-0 rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 text-xs text-ink-strong">
                          {item.code}
                        </span>
                      ) : null}
                    </span>
                    {item.meta || item.group !== "Navigation" ? (
                      <span
                        className={`shrink-0 text-xs text-ink-muted ${
                          item.group === "Navigation" ||
                          item.group === "Switch Role"
                            ? "hidden pointer-fine:inline"
                            : ""
                        }`}
                      >
                        {item.meta ?? item.group}
                      </span>
                    ) : null}
                  </CommandItem>
                ))}
              </CommandGroup>
            ))}
          </>
        )}
      </CommandList>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border-hairline bg-surface-muted px-3.5 py-2 text-xs text-ink-muted">
        <span>Role scope: {formatRole(person.active_role)}</span>
        <span className="mono-id hidden pointer-fine:inline">
          {scopeStack.length > 0
            ? "Backspace/Esc pop scope · Enter open"
            : "Up/Down select · Enter open · Esc close"}
        </span>
      </div>
    </CommandDialog>
  );
}
