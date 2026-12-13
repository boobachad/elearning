import { useQueryClient } from "@tanstack/react-query";
import {
  BookOpen,
  CalendarClock,
  FileSpreadsheet,
  FolderKanban,
  GraduationCap,
  Home,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  ScrollText,
  Search,
  Settings,
  User,
  UserCog,
  Users,
  X,
} from "lucide-react";
import { type ComponentType, useCallback } from "react";
import { Link, NavLink } from "react-router-dom";
import type { CurrentPersonResponse } from "../api/client";
import {
  canInspectAllSessions,
  canManageAcademic,
  canManagePeople,
  canReadAuditLogs,
  canViewSubjects,
} from "../auth/roles";
import { prefetchRouteIntent } from "../lib/prefetch";

export interface SidebarProps {
  person: CurrentPersonResponse;
  collapsed: boolean;
  onToggleCollapse: () => void;
  mobileOpen: boolean;
  onOpenMobile?: () => void;
  onCloseMobile: () => void;
  onOpenCommandPalette?: () => void;
}

interface NavItem {
  to: string;
  label: string;
  icon: ComponentType<{ className?: string; "aria-hidden"?: boolean }>;
  end?: boolean;
}

function buildNavItems(person: CurrentPersonResponse): NavItem[] {
  const role = person.active_role;
  const items: NavItem[] = [
    { to: "/", label: "Home", icon: Home, end: true },
    {
      to: `/persons/${person.id}`,
      label: "My Profile",
      icon: User,
      end: true,
    },
  ];

  if (role === "STUDENT") {
    items.push(
      { to: "/sessions", label: "Sessions", icon: CalendarClock },
      { to: "/groups", label: "Academic Cohort", icon: GraduationCap },
      { to: "/subjects", label: "Subjects", icon: BookOpen },
      { to: "/special-groups", label: "Special Groups", icon: FolderKanban },
    );
  } else if (canManageAcademic(role)) {
    items.push(
      { to: "/groups", label: "Academic Groups", icon: GraduationCap },
      { to: "/special-groups", label: "Special Groups", icon: FolderKanban },
      { to: "/subjects", label: "Subjects", icon: BookOpen },
    );
    if (canInspectAllSessions(role)) {
      items.push({ to: "/sessions", label: "Sessions", icon: CalendarClock });
    }
    items.push({
      to: "/imports",
      label: "Bulk Imports",
      icon: FileSpreadsheet,
      end: true,
    });
  } else {
    items.push(
      { to: "/sessions", label: "My Sessions", icon: CalendarClock },
      { to: "/groups", label: "Academic Groups", icon: GraduationCap },
      { to: "/special-groups", label: "Special Groups", icon: FolderKanban },
    );
    if (canViewSubjects(role)) {
      items.push({ to: "/subjects", label: "Subjects", icon: BookOpen });
    }
  }

  items.push({ to: "/people", label: "People", icon: Users, end: true });

  if (canManagePeople(role)) {
    items.push({
      to: "/manage/people",
      label: "Manage People",
      icon: UserCog,
      end: true,
    });
  }

  if (canReadAuditLogs(role)) {
    items.push({
      to: "/audit-logs",
      label: "Audit Logs",
      icon: ScrollText,
      end: true,
    });
  }

  items.push({ to: "/settings", label: "Settings", icon: Settings, end: true });
  return items;
}

function NavList({
  items,
  collapsed,
  person,
  onNavigate,
}: {
  items: NavItem[];
  collapsed: boolean;
  person: CurrentPersonResponse;
  onNavigate?: () => void;
}) {
  const queryClient = useQueryClient();

  return (
    <nav aria-label="Workspace" className="flex-1 space-y-1 p-2">
      {items.map((item) => {
        const Icon = item.icon;
        const triggerPrefetch = () => {
          prefetchRouteIntent(queryClient, item.to, person);
        };
        return (
          <div key={item.to} className="group relative">
            <NavLink
              to={item.to}
              end={item.end}
              title={collapsed ? item.label : undefined}
              onPointerEnter={triggerPrefetch}
              onFocus={triggerPrefetch}
              onClick={onNavigate}
              className={({ isActive }) =>
                [
                  "flex items-center gap-3 rounded-sm border px-2.5 py-2 text-sm font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary",
                  collapsed ? "justify-center px-2" : "",
                  isActive
                    ? "border-border-hairline bg-surface text-ink-strong shadow-control"
                    : "border-transparent text-ink-muted hover:bg-rail-hover hover:text-ink-strong",
                ].join(" ")
              }
            >
              {({ isActive }) => (
                <>
                  <Icon
                    className={`h-4 w-4 shrink-0 ${
                      isActive
                        ? "text-primary"
                        : "text-ink-muted group-hover:text-ink-strong"
                    }`}
                    aria-hidden={true}
                  />
                  {collapsed ? (
                    <span className="sr-only">{item.label}</span>
                  ) : (
                    <span className="truncate">{item.label}</span>
                  )}
                </>
              )}
            </NavLink>
            {collapsed ? (
              <span
                aria-hidden="true"
                className="pointer-events-none absolute left-full top-1/2 z-30 ml-2 -translate-y-1/2 whitespace-nowrap rounded-sm border border-border-hairline bg-surface px-2.5 py-1 text-xs font-medium text-ink-strong opacity-0 shadow-popover transition-opacity duration-150 group-hover:opacity-100 group-focus-within:opacity-100"
              >
                {item.label}
              </span>
            ) : null}
          </div>
        );
      })}
    </nav>
  );
}

interface PrimaryCta {
  to: string;
  label: string;
  title: string;
}

function getPrimaryCta(
  role: CurrentPersonResponse["active_role"],
): PrimaryCta | null {
  if (role === "FACULTY" || role === "GUEST_INSTRUCTOR") {
    return {
      to: "/sessions?start=1",
      label: "Start session",
      title: "Start session",
    };
  }
  if (canManageAcademic(role)) {
    return {
      to: "/groups",
      label: "Create group",
      title: "Create group",
    };
  }
  return null;
}

function getMobilePrimaryDestination(
  role: CurrentPersonResponse["active_role"],
): { to: string; label: string; icon: NavItem["icon"] } {
  if (role === "FACULTY" || role === "GUEST_INSTRUCTOR") {
    return { to: "/sessions", label: "Sessions", icon: CalendarClock };
  }
  if (role === "STUDENT") {
    return { to: "/groups", label: "Cohort", icon: GraduationCap };
  }
  return { to: "/groups", label: "Groups", icon: GraduationCap };
}

/** Unified warm stone institutional navigation rail with explicit '[' toggle, collapsed tooltips, and mobile quick-bar. */
export function Sidebar({
  person,
  collapsed,
  onToggleCollapse,
  mobileOpen,
  onOpenMobile,
  onCloseMobile,
  onOpenCommandPalette,
}: SidebarProps) {
  const navItems = buildNavItems(person);
  const primaryCta = getPrimaryCta(person.active_role);
  const mobilePrimary = getMobilePrimaryDestination(person.active_role);
  const MobilePrimaryIcon = mobilePrimary.icon;

  const mobileDialogRef = useCallback(
    (dialog: HTMLDialogElement | null) => {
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
      const handleBackdropClick = (event: MouseEvent) => {
        if (event.target === dialog) {
          onCloseMobile();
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
      };
    },
    [onCloseMobile],
  );

  return (
    <>
      <aside
        aria-label="Primary navigation"
        className={`hidden md:flex shrink-0 flex-col bg-rail-surface text-ink-body border-r border-border-hairline transition-[width] duration-150 ${
          collapsed ? "w-15" : "w-56"
        }`}
      >
        <div
          className={`flex h-14 items-center border-b border-border-hairline px-3 ${
            collapsed ? "justify-center" : "justify-between"
          }`}
        >
          {collapsed ? null : (
            <span className="px-1 text-base font-semibold tracking-tight text-ink-strong">
              elearning
            </span>
          )}
          <button
            type="button"
            onClick={onToggleCollapse}
            aria-label={collapsed ? "Expand navigation" : "Collapse navigation"}
            aria-expanded={!collapsed}
            title={
              collapsed ? "Expand navigation ([)" : "Collapse navigation ([)"
            }
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-rail-hover hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            {collapsed ? (
              <PanelLeftOpen className="h-4 w-4" aria-hidden={true} />
            ) : (
              <PanelLeftClose className="h-4 w-4" aria-hidden={true} />
            )}
          </button>
        </div>

        {primaryCta ? (
          <div className="p-2 pb-0">
            <Link
              to={primaryCta.to}
              title={collapsed ? primaryCta.title : undefined}
              className={`btn-tactile flex h-9 items-center gap-2 rounded-sm bg-primary px-3 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${
                collapsed ? "justify-center px-2" : ""
              }`}
            >
              <Plus className="h-4 w-4 shrink-0" aria-hidden={true} />
              {collapsed ? (
                <span className="sr-only">{primaryCta.label}</span>
              ) : (
                <span className="truncate">{primaryCta.label}</span>
              )}
            </Link>
          </div>
        ) : null}

        <NavList items={navItems} collapsed={collapsed} person={person} />
      </aside>

      <nav
        aria-label="Mobile quick navigation"
        style={{ paddingBottom: "env(safe-area-inset-bottom)" }}
        className="fixed inset-x-0 bottom-0 z-30 grid grid-cols-5 border-t border-border-hairline bg-surface/95 backdrop-blur-xs md:hidden"
      >
        <NavLink
          to="/"
          end
          className={({ isActive }) =>
            `flex flex-col items-center justify-center gap-0.5 py-2 text-xs font-medium ${
              isActive ? "text-primary" : "text-ink-muted"
            }`
          }
        >
          <Home className="h-4 w-4" aria-hidden="true" />
          <span>Home</span>
        </NavLink>
        <NavLink
          to={mobilePrimary.to}
          className={({ isActive }) =>
            `flex flex-col items-center justify-center gap-0.5 py-2 text-xs font-medium ${
              isActive ? "text-primary" : "text-ink-muted"
            }`
          }
        >
          <MobilePrimaryIcon className="h-4 w-4" aria-hidden={true} />
          <span>{mobilePrimary.label}</span>
        </NavLink>
        <NavLink
          to="/people"
          end
          className={({ isActive }) =>
            `flex flex-col items-center justify-center gap-0.5 py-2 text-xs font-medium ${
              isActive ? "text-primary" : "text-ink-muted"
            }`
          }
        >
          <Users className="h-4 w-4" aria-hidden="true" />
          <span>People</span>
        </NavLink>
        <button
          type="button"
          onClick={onOpenCommandPalette}
          className="flex flex-col items-center justify-center gap-0.5 py-2 text-xs font-medium text-ink-muted hover:text-ink-strong"
        >
          <Search className="h-4 w-4" aria-hidden="true" />
          <span>Search</span>
        </button>
        <button
          type="button"
          onClick={onOpenMobile}
          className="flex flex-col items-center justify-center gap-0.5 py-2 text-xs font-medium text-ink-muted hover:text-ink-strong"
        >
          <Menu className="h-4 w-4" aria-hidden="true" />
          <span>Menu</span>
        </button>
      </nav>

      {mobileOpen ? (
        <dialog
          ref={mobileDialogRef}
          aria-label="Mobile navigation"
          onClose={onCloseMobile}
          onCancel={(event) => {
            event.preventDefault();
            onCloseMobile();
          }}
          className="m-0 h-full max-h-none w-56 max-w-[80vw] rounded-none border-r border-border-hairline bg-rail-surface p-0 text-ink-body backdrop:bg-ink-strong/40 overscroll-contain md:hidden"
        >
          <div className="flex h-full flex-col">
            <div className="flex h-14 items-center justify-between border-b border-border-hairline px-4">
              <span className="text-base font-semibold tracking-tight text-ink-strong">
                elearning
              </span>
              <button
                type="button"
                onClick={onCloseMobile}
                aria-label="Close navigation"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-rail-hover hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                <X className="h-4 w-4" aria-hidden={true} />
              </button>
            </div>
            {primaryCta ? (
              <div className="p-2 pb-0">
                <Link
                  to={primaryCta.to}
                  onClick={onCloseMobile}
                  className="btn-tactile flex h-9 items-center gap-2 rounded-sm bg-primary px-3 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                >
                  <Plus className="h-4 w-4 shrink-0" aria-hidden={true} />
                  <span className="truncate">{primaryCta.label}</span>
                </Link>
              </div>
            ) : null}

            <NavList
              items={navItems}
              collapsed={false}
              person={person}
              onNavigate={onCloseMobile}
            />
          </div>
        </dialog>
      ) : null}
    </>
  );
}
