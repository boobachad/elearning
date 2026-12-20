import { useQueryClient } from "@tanstack/react-query";
import {
  CalendarClock,
  GraduationCap,
  Home,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  Search,
  Settings,
  Users,
  X,
} from "lucide-react";
import { Link, NavLink } from "react-router-dom";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  buildGroupedWorkspaceNav,
  formatRoleLabel,
  getInitials,
  type WorkspaceNavItem as NavItem,
  type WorkspaceNavGroup,
} from "@/lib/nav";
import { useUiStore } from "@/stores/useUiStore";
import type { CurrentPersonResponse } from "../api/client";
import { canManageAcademic } from "../auth/roles";
import { prefetchRouteIntent } from "../lib/prefetch";

export interface SidebarProps {
  person: CurrentPersonResponse;
  mobileOpen: boolean;
  onOpenMobile?: () => void;
  onCloseMobile: () => void;
}

function SidebarNavItem({
  item,
  collapsed,
  person,
  onNavigate,
}: {
  item: NavItem;
  collapsed: boolean;
  person: CurrentPersonResponse;
  onNavigate?: () => void;
}) {
  const queryClient = useQueryClient();
  const Icon = item.icon;
  const triggerPrefetch = () => {
    prefetchRouteIntent(queryClient, item.to, person);
  };

  return (
    <div className="group relative">
      <NavLink
        to={item.to}
        aria-label={item.label}
        {...(item.end !== undefined ? { end: item.end } : {})}
        {...(collapsed ? { title: item.label } : {})}
        onPointerEnter={triggerPrefetch}
        onFocus={triggerPrefetch}
        {...(onNavigate !== undefined ? { onClick: onNavigate } : {})}
        className={({ isActive }) =>
          [
            "flex items-center gap-2.5 rounded-sm border px-2.5 py-1.5 text-sm font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary",
            collapsed ? "justify-center px-2 py-2" : "",
            isActive
              ? "border-border-hairline bg-surface text-ink-strong shadow-control"
              : "border-transparent text-ink-muted hover:bg-rail-hover hover:text-ink-strong",
          ].join(" ")
        }
      >
        {({ isActive }) => (
          <>
            <Icon
              className={`h-4 w-4 shrink-0 transition-colors duration-150 ${
                isActive
                  ? "text-primary"
                  : "text-ink-muted group-hover:text-ink-strong"
              }`}
              aria-hidden={true}
            />
            {collapsed ? (
              <span className="sr-only">{item.label}</span>
            ) : (
              <>
                <span className="min-w-0 flex-1 truncate">{item.label}</span>
                {item.shortcut ? (
                  <span
                    aria-hidden="true"
                    className="mono-id hidden shrink-0 text-xs font-medium text-ink-muted/70 opacity-0 transition-opacity duration-150 group-hover:opacity-100 sm:inline"
                  >
                    {item.shortcut}
                  </span>
                ) : null}
              </>
            )}
          </>
        )}
      </NavLink>
      {collapsed ? (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute left-full top-1/2 z-30 ml-2.5 -translate-y-1/2 whitespace-nowrap rounded-sm border border-border-hairline bg-surface px-2.5 py-1 text-xs font-medium text-ink-strong opacity-0 shadow-popover transition-opacity duration-150 group-hover:opacity-100 group-focus-within:opacity-100"
        >
          {item.label}
        </span>
      ) : null}
    </div>
  );
}

function GroupedNavList({
  groups,
  collapsed,
  person,
  onNavigate,
}: {
  groups: WorkspaceNavGroup[];
  collapsed: boolean;
  person: CurrentPersonResponse;
  onNavigate?: () => void;
}) {
  return (
    <nav
      aria-label="Workspace"
      className="flex-1 overflow-y-auto px-2.5 py-3 space-y-4"
    >
      {groups.map((group, index) => (
        <div key={group.id} className="space-y-1">
          {group.heading ? (
            collapsed ? (
              index > 0 ? (
                <div
                  aria-hidden="true"
                  className="mx-2 my-2 border-t border-border-hairline"
                />
              ) : null
            ) : (
              <p className="eyebrow-label px-2.5 pb-1">{group.heading}</p>
            )
          ) : null}
          <div className="space-y-0.5">
            {group.items.map((item) => (
              <SidebarNavItem
                key={item.to}
                item={item}
                collapsed={collapsed}
                person={person}
                {...(onNavigate !== undefined ? { onNavigate } : {})}
              />
            ))}
          </div>
        </div>
      ))}
    </nav>
  );
}

function SidebarFooter({
  person,
  collapsed,
  onNavigate,
}: {
  person: CurrentPersonResponse;
  collapsed: boolean;
  onNavigate?: () => void;
}) {
  const queryClient = useQueryClient();
  const initials = getInitials(person.name);
  const roleLabel = formatRoleLabel(person.active_role);

  return (
    <div className="border-t border-border-hairline p-2.5 space-y-1">
      <div className="group relative">
        <NavLink
          to="/settings"
          end
          {...(collapsed ? { title: "Settings" } : {})}
          onPointerEnter={() =>
            prefetchRouteIntent(queryClient, "/settings", person)
          }
          onFocus={() => prefetchRouteIntent(queryClient, "/settings", person)}
          {...(onNavigate !== undefined ? { onClick: onNavigate } : {})}
          className={({ isActive }) =>
            [
              "flex items-center gap-2.5 rounded-sm border px-2.5 py-1.5 text-sm font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary",
              collapsed ? "justify-center px-2 py-2" : "",
              isActive
                ? "border-border-hairline bg-surface text-ink-strong shadow-control"
                : "border-transparent text-ink-muted hover:bg-rail-hover hover:text-ink-strong",
            ].join(" ")
          }
        >
          {({ isActive }) => (
            <>
              <Settings
                className={`h-4 w-4 shrink-0 ${
                  isActive
                    ? "text-primary"
                    : "text-ink-muted group-hover:text-ink-strong"
                }`}
                aria-hidden={true}
              />
              {collapsed ? (
                <span className="sr-only">Settings</span>
              ) : (
                <span className="truncate">Settings</span>
              )}
            </>
          )}
        </NavLink>
        {collapsed ? (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute left-full top-1/2 z-30 ml-2.5 -translate-y-1/2 whitespace-nowrap rounded-sm border border-border-hairline bg-surface px-2.5 py-1 text-xs font-medium text-ink-strong opacity-0 shadow-popover transition-opacity duration-150 group-hover:opacity-100 group-focus-within:opacity-100"
          >
            Settings
          </span>
        ) : null}
      </div>

      <div className="group relative">
        <NavLink
          to={`/persons/${person.id}`}
          end
          {...(collapsed ? { title: `${person.name} (${roleLabel})` } : {})}
          onPointerEnter={() =>
            prefetchRouteIntent(queryClient, `/persons/${person.id}`, person)
          }
          onFocus={() =>
            prefetchRouteIntent(queryClient, `/persons/${person.id}`, person)
          }
          {...(onNavigate !== undefined ? { onClick: onNavigate } : {})}
          className={({ isActive }) =>
            [
              "flex items-center gap-2.5 rounded-sm border px-2 py-1.5 transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary",
              collapsed ? "justify-center" : "",
              isActive
                ? "border-border-hairline bg-surface shadow-control"
                : "border-transparent hover:bg-rail-hover",
            ].join(" ")
          }
        >
          <span
            aria-hidden="true"
            className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-pill border border-border-hairline bg-surface-tint text-xs font-semibold text-primary"
          >
            {initials}
          </span>
          {collapsed ? (
            <span className="sr-only">My Profile ({person.name})</span>
          ) : (
            <span className="min-w-0 flex-1">
              <span className="block truncate text-xs font-semibold text-ink-strong">
                {person.name}
              </span>
              <span className="block truncate text-xs text-ink-muted">
                {roleLabel}
              </span>
            </span>
          )}
        </NavLink>
        {collapsed ? (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute left-full top-1/2 z-30 ml-2.5 -translate-y-1/2 whitespace-nowrap rounded-sm border border-border-hairline bg-surface px-2.5 py-1 text-xs font-medium text-ink-strong opacity-0 shadow-popover transition-opacity duration-150 group-hover:opacity-100 group-focus-within:opacity-100"
          >
            My Profile
          </span>
        ) : null}
      </div>
    </div>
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
      to: "/sessions/new",
      label: "Start session",
      title: "Start session",
    };
  }
  if (canManageAcademic(role)) {
    return {
      to: "/groups?create=1",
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

/** Grouped institutional navigation rail with smooth '[' toggle, collapsed tooltips, pinned footer, and mobile quick-bar. */
export function Sidebar({
  person,
  mobileOpen,
  onOpenMobile,
  onCloseMobile,
}: SidebarProps) {
  const collapsed = useUiStore((state) => state.sidebarCollapsed);
  const toggleSidebar = useUiStore((state) => state.toggleSidebar);
  const setCommandPaletteOpen = useUiStore(
    (state) => state.setCommandPaletteOpen,
  );
  const { primaryGroups } = buildGroupedWorkspaceNav(person);
  const primaryCta = getPrimaryCta(person.active_role);
  const mobilePrimary = getMobilePrimaryDestination(person.active_role);
  const MobilePrimaryIcon = mobilePrimary.icon;

  return (
    <>
      <aside
        aria-label="Primary navigation"
        className={`sidebar-rail hidden md:flex shrink-0 flex-col bg-rail-surface text-ink-body border-r border-border-hairline ${
          collapsed ? "w-16" : "w-60"
        }`}
      >
        <div
          className={`flex h-14 items-center border-b border-border-hairline px-3 ${
            collapsed ? "justify-center" : "justify-between"
          }`}
        >
          {collapsed ? null : (
            <Link
              to="/"
              className="flex items-center gap-2 rounded-sm px-1 py-0.5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <span className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-sm bg-primary text-surface shadow-primary">
                <GraduationCap className="h-4 w-4" aria-hidden="true" />
              </span>
              <span className="font-display text-lg font-medium tracking-tight text-ink-strong">
                eLearn
              </span>
            </Link>
          )}
          <button
            type="button"
            onClick={toggleSidebar}
            aria-label={collapsed ? "Expand navigation" : "Collapse navigation"}
            aria-expanded={!collapsed}
            title={
              collapsed ? "Expand navigation ([)" : "Collapse navigation ([)"
            }
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted transition-colors duration-150 hover:bg-rail-hover hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            {collapsed ? (
              <PanelLeftOpen className="h-4 w-4" aria-hidden={true} />
            ) : (
              <PanelLeftClose className="h-4 w-4" aria-hidden={true} />
            )}
          </button>
        </div>

        {primaryCta ? (
          <div className="px-2.5 pt-3">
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

        <GroupedNavList
          groups={primaryGroups}
          collapsed={collapsed}
          person={person}
        />

        <SidebarFooter person={person} collapsed={collapsed} />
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
          onClick={() => setCommandPaletteOpen(true)}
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

      <Sheet
        open={mobileOpen}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            onCloseMobile();
          }
        }}
      >
        <SheetContent
          side="left"
          showCloseButton={false}
          aria-label="Mobile navigation"
          className="w-64 max-w-4/5 border-r border-border-hairline bg-rail-surface p-0 text-ink-body md:hidden"
        >
          <SheetTitle className="sr-only">Mobile navigation</SheetTitle>
          <SheetDescription className="sr-only">
            Workspace navigation links
          </SheetDescription>
          <div className="flex h-full flex-col pb-[env(safe-area-inset-bottom,0px)]">
            <div className="flex h-14 items-center justify-between border-b border-border-hairline px-3.5">
              <div className="flex items-center gap-2">
                <span className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-sm bg-primary text-surface shadow-primary">
                  <GraduationCap className="h-4 w-4" aria-hidden="true" />
                </span>
                <span className="font-display text-lg font-medium tracking-tight text-ink-strong">
                  eLearn
                </span>
              </div>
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
              <div className="px-2.5 pt-3">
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

            <GroupedNavList
              groups={primaryGroups}
              collapsed={false}
              person={person}
              onNavigate={onCloseMobile}
            />

            <SidebarFooter
              person={person}
              collapsed={false}
              onNavigate={onCloseMobile}
            />
          </div>
        </SheetContent>
      </Sheet>
    </>
  );
}
