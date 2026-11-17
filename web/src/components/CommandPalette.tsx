import {
  ArrowRight,
  BookOpen,
  CalendarClock,
  FolderKanban,
  GraduationCap,
  Search,
  User,
  UserCog,
  X,
} from "lucide-react";
import {
  type KeyboardEvent,
  useCallback,
  useDeferredValue,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type CurrentPersonResponse,
  type Role,
} from "../api/client";
import {
  canInspectAllSessions,
  canManageAcademic,
  canManagePeople,
  canReadAuditLogs,
  canViewSessionContent,
  canViewSubjects,
} from "../auth/roles";
import { startViewTransitionIfSupported } from "../lib/prefetch";

export interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  person: CurrentPersonResponse;
  onSwitchRole: (role: Role) => Promise<unknown>;
}

interface PaletteItem {
  id: string;
  group:
    | "Navigation"
    | "Teaching Sessions"
    | "Academic Groups"
    | "Special Groups"
    | "Subjects"
    | "People"
    | "Switch Role";
  label: string;
  meta?: string;
  code?: string;
  to?: string;
  roleSwitch?: Role;
}

function buildStaticItems(person: CurrentPersonResponse): PaletteItem[] {
  const role = person.active_role;
  const items: PaletteItem[] = [
    {
      id: "nav-home",
      group: "Navigation",
      label: "Home",
      meta: "G H",
      to: "/",
    },
    {
      id: "nav-profile",
      group: "Navigation",
      label: "My Profile",
      to: `/persons/${person.id}`,
    },
    {
      id: "nav-groups",
      group: "Navigation",
      label: role === "STUDENT" ? "Academic Cohort" : "Academic Groups",
      meta: "G G",
      to: "/groups",
    },
    {
      id: "nav-special-groups",
      group: "Navigation",
      label: "Special Groups",
      to: "/special-groups",
    },
  ];

  if (canViewSubjects(role)) {
    items.push({
      id: "nav-subjects",
      group: "Navigation",
      label: "Subjects",
      meta: role === "STUDENT" ? "G S" : undefined,
      to: "/subjects",
    });
  }

  if (role !== "STUDENT") {
    items.push({
      id: "nav-sessions",
      group: "Navigation",
      label: canInspectAllSessions(role) ? "Sessions" : "My Sessions",
      meta: "G S",
      to: "/sessions",
    });
  }

  if (canManageAcademic(role)) {
    items.push({
      id: "nav-imports",
      group: "Navigation",
      label: "CSV Imports",
      to: "/imports",
    });
  }

  items.push({
    id: "nav-people",
    group: "Navigation",
    label: "People",
    meta: "G P",
    to: "/people",
  });

  if (canManagePeople(role)) {
    items.push({
      id: "nav-manage-people",
      group: "Navigation",
      label: "Manage People",
      to: "/manage/people",
    });
  }

  if (canReadAuditLogs(role)) {
    items.push({
      id: "nav-audit-logs",
      group: "Navigation",
      label: "Audit Logs",
      to: "/audit-logs",
    });
  }

  items.push({
    id: "nav-settings",
    group: "Navigation",
    label: "Settings",
    to: "/settings",
  });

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

  return items;
}

function GroupIcon({ group }: { group: PaletteItem["group"] }) {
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

/** Keyboard-driven native dialog command palette reusing role-scoped ?q= endpoints. */
export function CommandPalette({
  open,
  onClose,
  person,
  onSwitchRole,
}: CommandPaletteProps) {
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query);
  const [remoteItems, setRemoteItems] = useState<PaletteItem[]>([]);
  const [isSearching, setIsSearching] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);

  const inputRef = useRef<HTMLInputElement | null>(null);
  const previousFocusRef = useRef<HTMLElement | null>(null);

  const dialogRef = useCallback(
    (dialog: HTMLDialogElement | null) => {
      if (!dialog) {
        return;
      }
      if (!dialog.open) {
        previousFocusRef.current =
          document.activeElement instanceof HTMLElement
            ? document.activeElement
            : null;
        if (typeof dialog.showModal === "function") {
          dialog.showModal();
        } else {
          dialog.setAttribute("open", "");
        }
      }
      inputRef.current?.focus();

      const handleBackdropClick = (event: MouseEvent) => {
        if (event.target === dialog) {
          onClose();
        }
      };
      dialog.addEventListener("click", handleBackdropClick);
      return () => {
        dialog.removeEventListener("click", handleBackdropClick);
        if (dialog.open) {
          if (typeof dialog.close === "function") {
            dialog.close();
          } else {
            dialog.removeAttribute("open");
          }
        }
        previousFocusRef.current?.focus();
      };
    },
    [onClose],
  );

  useEffect(() => {
    if (!open) {
      setQuery("");
      setRemoteItems([]);
      setIsSearching(false);
      setActiveIndex(0);
    }
  }, [open]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const trimmed = deferredQuery.trim();
    if (trimmed.length < 2) {
      setRemoteItems([]);
      setIsSearching(false);
      return;
    }

    const controller = new AbortController();
    setIsSearching(true);

    const runSearch = async () => {
      const fetchSubjects = canViewSubjects(person.active_role)
        ? apiClient.GET("/api/v1/subjects", {
            params: { query: { q: trimmed } },
            signal: controller.signal,
          })
        : Promise.resolve(null);

      const [sessionsRes, groupsRes, specialRes, subjectsRes, peopleRes] =
        await Promise.allSettled([
          apiClient.GET("/api/v1/sessions", {
            params: { query: { q: trimmed } },
            signal: controller.signal,
          }),
          apiClient.GET("/api/v1/academic-groups", {
            params: { query: { q: trimmed } },
            signal: controller.signal,
          }),
          apiClient.GET("/api/v1/special-groups", {
            params: { query: { q: trimmed } },
            signal: controller.signal,
          }),
          fetchSubjects,
          apiClient.GET("/api/v1/people", {
            params: { query: { q: trimmed } },
            signal: controller.signal,
          }),
        ]);

      if (controller.signal.aborted) {
        return;
      }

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
          collected.push({
            id: `person-${member.id}`,
            group: "People",
            label: member.name,
            code: member.enrollment_number ?? member.employee_id ?? undefined,
            meta: member.email,
            to: `/persons/${member.id}`,
          });
        }
      }

      setRemoteItems(collected);
      setIsSearching(false);
    };

    void runSearch().catch(() => {
      if (!controller.signal.aborted) {
        setIsSearching(false);
      }
    });

    return () => {
      controller.abort();
    };
  }, [deferredQuery, open, person.active_role, person.id]);

  const staticItems = useMemo(() => buildStaticItems(person), [person]);

  const visibleItems = useMemo(() => {
    const trimmed = deferredQuery.trim().toLowerCase();
    const filteredStatic = trimmed
      ? staticItems.filter(
          (item) =>
            item.label.toLowerCase().includes(trimmed) ||
            item.group.toLowerCase().includes(trimmed),
        )
      : staticItems;
    return trimmed.length >= 2
      ? [...remoteItems, ...filteredStatic]
      : filteredStatic;
  }, [deferredQuery, remoteItems, staticItems]);

  const safeActiveIndex =
    visibleItems.length === 0
      ? 0
      : Math.min(activeIndex, visibleItems.length - 1);

  const activateItem = async (item: PaletteItem) => {
    onClose();
    if (item.to) {
      const target = item.to;
      startViewTransitionIfSupported(() => {
        navigate(target);
      });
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

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (visibleItems.length === 0) {
      return;
    }
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setActiveIndex((prev) => (prev + 1) % visibleItems.length);
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      setActiveIndex(
        (prev) => (prev - 1 + visibleItems.length) % visibleItems.length,
      );
      return;
    }
    if (event.key === "Enter") {
      event.preventDefault();
      const selected = visibleItems[safeActiveIndex];
      if (selected) {
        void activateItem(selected);
      }
    }
  };

  if (!open) {
    return null;
  }

  const activeItem = visibleItems[safeActiveIndex];

  return (
    <dialog
      ref={dialogRef}
      aria-label="Command palette"
      onClose={onClose}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="mx-auto mt-16 w-[calc(100%-2rem)] max-w-xl rounded-md border border-border-hairline bg-surface p-0 shadow-popover overscroll-contain"
    >
      <div className="flex items-center gap-2.5 border-b border-border-hairline px-3.5 py-2.5">
        <Search
          className="h-4 w-4 shrink-0 text-ink-muted"
          aria-hidden="true"
        />
        <input
          ref={inputRef}
          type="text"
          role="combobox"
          aria-label="Search workspace"
          aria-expanded={true}
          aria-controls="command-palette-listbox"
          aria-activedescendant={
            activeItem ? `cmd-opt-${activeItem.id}` : undefined
          }
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
            setActiveIndex(0);
          }}
          onKeyDown={handleKeyDown}
          placeholder="Search groups, subjects, sessions, people, or jump..."
          className="h-8 flex-1 bg-transparent text-sm text-ink-strong placeholder:text-ink-muted focus:outline-none"
        />
        <button
          type="button"
          onClick={onClose}
          aria-label="Close command palette"
          className="inline-flex h-7 w-7 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>

      <div
        id="command-palette-listbox"
        role="listbox"
        aria-label="Command results"
        className="max-h-96 overflow-y-auto p-2"
      >
        {isSearching && visibleItems.length === 0 ? (
          <p className="px-3 py-6 text-center text-sm text-ink-muted">
            Searching workspace...
          </p>
        ) : visibleItems.length === 0 ? (
          <p className="px-3 py-6 text-center text-sm text-ink-muted">
            No matching destinations.
          </p>
        ) : (
          <ul className="space-y-0.5">
            {visibleItems.map((item, idx) => {
              const isSelected = idx === safeActiveIndex;
              return (
                <li key={item.id}>
                  <button
                    type="button"
                    id={`cmd-opt-${item.id}`}
                    role="option"
                    aria-selected={isSelected}
                    onMouseEnter={() => setActiveIndex(idx)}
                    onClick={() => {
                      void activateItem(item);
                    }}
                    className={`flex w-full items-center justify-between gap-3 rounded-sm px-3 py-2 text-left text-sm transition-colors duration-150 ${
                      isSelected
                        ? "bg-surface-tint text-ink-strong"
                        : "text-ink-body hover:bg-surface-muted"
                    }`}
                  >
                    <span className="flex min-w-0 items-center gap-2.5">
                      <GroupIcon group={item.group} />
                      <span className="truncate font-medium">{item.label}</span>
                      {item.code ? (
                        <span className="mono-id shrink-0 rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 text-xs text-ink-strong">
                          {item.code}
                        </span>
                      ) : null}
                    </span>
                    <span className="shrink-0 text-xs text-ink-muted">
                      {item.meta ?? item.group}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </div>

      <div className="flex items-center justify-between border-t border-border-hairline bg-surface-muted px-3.5 py-2 text-xs text-ink-muted">
        <span>Role scope: {person.active_role}</span>
        <span className="mono-id">↑↓ select · ↵ open · Esc close</span>
      </div>
    </dialog>
  );
}
