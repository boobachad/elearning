import {
  BookOpen,
  CalendarClock,
  FileSpreadsheet,
  FolderKanban,
  GraduationCap,
  Home,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  ScrollText,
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

interface SidebarProps {
  person: CurrentPersonResponse;
  collapsed: boolean;
  onToggleCollapse: () => void;
  mobileOpen: boolean;
  onCloseMobile: () => void;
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
      label: "CSV Imports",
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
  onNavigate,
}: {
  items: NavItem[];
  collapsed: boolean;
  onNavigate?: () => void;
}) {
  return (
    <nav aria-label="Workspace" className="flex-1 space-y-1 p-2">
      {items.map((item) => {
        const Icon = item.icon;
        return (
          <NavLink
            key={item.to}
            to={item.to}
            end={item.end}
            title={collapsed ? item.label : undefined}
            onClick={onNavigate}
            className={({ isActive }) =>
              [
                "flex items-center gap-3 rounded-sm px-3 py-2 text-sm font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-surface",
                collapsed ? "justify-center px-2" : "",
                isActive
                  ? "bg-primary text-surface"
                  : "text-primary-soft hover:bg-rail-navy-hover hover:text-surface",
              ].join(" ")
            }
          >
            <Icon className="h-4 w-4 shrink-0" aria-hidden={true} />
            {collapsed ? (
              <span className="sr-only">{item.label}</span>
            ) : (
              <span className="truncate">{item.label}</span>
            )}
          </NavLink>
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
      label: "+ Start session",
      title: "Start session",
    };
  }
  if (canManageAcademic(role)) {
    return {
      to: "/groups",
      label: "+ Create group",
      title: "Create group",
    };
  }
  return null;
}

/** Persistent USWDS institutional navigation rail with collapsible icon mode and mobile drawer. */
export function Sidebar({
  person,
  collapsed,
  onToggleCollapse,
  mobileOpen,
  onCloseMobile,
}: SidebarProps) {
  const navItems = buildNavItems(person);
  const primaryCta = getPrimaryCta(person.active_role);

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
        className={`hidden md:flex shrink-0 flex-col bg-rail-navy text-surface border-r border-border-hairline transition-[width] duration-150 ${
          collapsed ? "w-16" : "w-58"
        }`}
      >
        <div
          className={`flex h-14 items-center border-b border-rail-navy-hover px-3 ${
            collapsed ? "justify-center" : "justify-between"
          }`}
        >
          {collapsed ? null : (
            <span className="px-1 text-base font-semibold tracking-tight text-surface">
              elearning
            </span>
          )}
          <button
            type="button"
            onClick={onToggleCollapse}
            aria-label={collapsed ? "Expand navigation" : "Collapse navigation"}
            aria-expanded={!collapsed}
            title={collapsed ? "Expand navigation" : "Collapse navigation"}
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-primary-soft hover:bg-rail-navy-hover hover:text-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-surface"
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
              className={`flex h-10 items-center gap-2 rounded-sm bg-primary px-3 text-sm font-medium text-surface transition-colors duration-150 hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-surface ${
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

        <NavList items={navItems} collapsed={collapsed} />
      </aside>

      {mobileOpen ? (
        <dialog
          ref={mobileDialogRef}
          aria-label="Mobile navigation"
          onClose={onCloseMobile}
          onCancel={(event) => {
            event.preventDefault();
            onCloseMobile();
          }}
          className="m-0 h-full max-h-none w-58 max-w-[80vw] bg-rail-navy p-0 text-surface backdrop:bg-ink-strong/40 overscroll-contain md:hidden"
        >
          <div className="flex h-full flex-col">
            <div className="flex h-14 items-center justify-between border-b border-rail-navy-hover px-4">
              <span className="text-base font-semibold tracking-tight text-surface">
                elearning
              </span>
              <button
                type="button"
                onClick={onCloseMobile}
                aria-label="Close navigation"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-primary-soft hover:bg-rail-navy-hover hover:text-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-surface"
              >
                <X className="h-4 w-4" aria-hidden={true} />
              </button>
            </div>
            {primaryCta ? (
              <div className="p-2 pb-0">
                <Link
                  to={primaryCta.to}
                  onClick={onCloseMobile}
                  className="flex h-10 items-center gap-2 rounded-sm bg-primary px-3 text-sm font-medium text-surface transition-colors duration-150 hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-surface"
                >
                  <Plus className="h-4 w-4 shrink-0" aria-hidden={true} />
                  <span className="truncate">{primaryCta.label}</span>
                </Link>
              </div>
            ) : null}

            <NavList
              items={navItems}
              collapsed={false}
              onNavigate={onCloseMobile}
            />
          </div>
        </dialog>
      ) : null}
    </>
  );
}
