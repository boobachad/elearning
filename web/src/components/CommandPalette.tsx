import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  ArrowRight,
  BookOpen,
  CalendarClock,
  FolderKanban,
  GraduationCap,
  User,
  UserCog,
} from "lucide-react";
import { useDeferredValue, useMemo, useState } from "react";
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

type PaletteGroup =
  | "Navigation"
  | "Teaching Sessions"
  | "Academic Groups"
  | "Special Groups"
  | "Subjects"
  | "People"
  | "Switch Role"
  | "Appearance";

interface PaletteItem {
  id: string;
  group: PaletteGroup;
  label: string;
  meta?: string;
  code?: string;
  to?: string;
  roleSwitch?: Role;
  themeSwitch?: ThemePreference;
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

  for (const targetRole of person.roles) {
    if (targetRole !== role) {
      items.push({
        id: `role-${targetRole}`,
        group: "Switch Role",
        label: `Switch role to ${targetRole}`,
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

/** Keyboard-driven command palette backed by CommandDialog (Radix + cmdk) and useUiStore. */
export function CommandPalette({ person, onSwitchRole }: CommandPaletteProps) {
  const open = useUiStore((s) => s.commandPaletteOpen);
  const setOpen = useUiStore((s) => s.setCommandPaletteOpen);
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query);

  const trimmed = deferredQuery.trim();

  const searchQuery = useQuery({
    queryKey: ["command-palette", trimmed, person.active_role, person.id],
    enabled: open && trimmed.length >= 2,
    placeholderData: keepPreviousData,
    retry: false,
    queryFn: async ({ signal }): Promise<PaletteItem[]> => {
      const fetchSubjects = canViewSubjects(person.active_role)
        ? apiClient.GET("/api/v1/subjects", {
            params: { query: { q: trimmed, limit: 5 } },
            signal,
          })
        : Promise.resolve(null);

      const [sessionsRes, groupsRes, specialRes, subjectsRes, peopleRes] =
        await Promise.allSettled([
          apiClient.GET("/api/v1/sessions", {
            params: { query: { q: trimmed, limit: 5 } },
            signal,
          }),
          apiClient.GET("/api/v1/academic-groups", {
            params: { query: { q: trimmed, limit: 5 } },
            signal,
          }),
          apiClient.GET("/api/v1/special-groups", {
            params: { query: { q: trimmed, limit: 5 } },
            signal,
          }),
          fetchSubjects,
          apiClient.GET("/api/v1/people", {
            params: { query: { q: trimmed, limit: 5 } },
            signal,
          }),
        ]);

      const collected: PaletteItem[] = [];

      if (sessionsRes.status === "fulfilled" && sessionsRes.value.data) {
        for (const session of sessionsRes.value.data.items.slice(0, 5)) {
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
            meta: `${session.lifecycle_state} · ${session.instructor_name}`,
            to: `/sessions/${session.slug}`,
          });
        }
      }

      if (groupsRes.status === "fulfilled" && groupsRes.value.data) {
        for (const group of groupsRes.value.data.items.slice(0, 5)) {
          collected.push({
            id: `group-${group.id}`,
            group: "Academic Groups",
            label: group.label,
            code: group.anchor_id,
            meta: group.lifecycle_state,
            to: `/groups/${group.slug}`,
          });
        }
      }

      if (specialRes.status === "fulfilled" && specialRes.value.data) {
        for (const group of specialRes.value.data.items.slice(0, 4)) {
          collected.push({
            id: `special-${group.id}`,
            group: "Special Groups",
            label: group.name,
            code: group.anchor_id,
            meta: group.lifecycle_state,
            to: `/special-groups/${group.slug}`,
          });
        }
      }

      if (
        subjectsRes.status === "fulfilled" &&
        subjectsRes.value &&
        subjectsRes.value.data
      ) {
        for (const subject of subjectsRes.value.data.items.slice(0, 4)) {
          collected.push({
            id: `subject-${subject.id}`,
            group: "Subjects",
            label: subject.name,
            code: subject.subject_code,
            to: "/subjects",
          });
        }
      }

      if (peopleRes.status === "fulfilled" && peopleRes.value.data) {
        for (const member of peopleRes.value.data.items.slice(0, 4)) {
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

  const remoteItems = trimmed.length >= 2 ? (searchQuery.data ?? []) : [];
  const isSearching = trimmed.length >= 2 && searchQuery.isFetching;

  const staticItems = useMemo(() => buildStaticItems(person), [person]);

  const groupedItems = useMemo(() => {
    const lower = deferredQuery.trim().toLowerCase();
    const filteredStatic = lower
      ? staticItems.filter(
          (item) =>
            item.label.toLowerCase().includes(lower) ||
            item.group.toLowerCase().includes(lower),
        )
      : staticItems;
    const all =
      lower.length >= 2 ? [...remoteItems, ...filteredStatic] : filteredStatic;

    const groups = new Map<PaletteGroup, PaletteItem[]>();
    for (const item of all) {
      const existing = groups.get(item.group);
      if (existing) {
        existing.push(item);
      } else {
        groups.set(item.group, [item]);
      }
    }
    return Array.from(groups.entries());
  }, [deferredQuery, remoteItems, staticItems]);

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen);
    if (!nextOpen) {
      setQuery("");
    }
  };

  const activateItem = async (item: PaletteItem) => {
    handleOpenChange(false);
    if (item.themeSwitch) {
      useThemeStore.getState().setPreference(item.themeSwitch);
      return;
    }
    if (item.to) {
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
      <CommandInput
        aria-label="Search workspace"
        value={query}
        onValueChange={setQuery}
        placeholder="Search groups, subjects, sessions, people, or jump..."
      />

      <CommandList className="scrollbar-stable">
        {isSearching && groupedItems.length === 0 ? (
          <p className="px-3 py-6 text-center text-sm text-ink-muted">
            Searching workspace...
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
                        {item.label}
                      </span>
                      {item.code ? (
                        <span className="mono-id shrink-0 rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 text-xs text-ink-strong">
                          {item.code}
                        </span>
                      ) : null}
                    </span>
                    <span className="shrink-0 text-xs text-ink-muted">
                      {item.meta ?? item.group}
                    </span>
                  </CommandItem>
                ))}
              </CommandGroup>
            ))}
          </>
        )}
      </CommandList>

      <div className="flex items-center justify-between border-t border-border-hairline bg-surface-muted px-3.5 py-2 text-xs text-ink-muted">
        <span>Role scope: {person.active_role}</span>
        <span className="mono-id">Up/Down select · Enter open · Esc close</span>
      </div>
    </CommandDialog>
  );
}
