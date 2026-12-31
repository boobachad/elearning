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
  Users,
  X,
} from "lucide-react";
import { Link, NavLink, useMatch } from "react-router-dom";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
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
  const match = useMatch({ path: item.to, end: item.end ?? false });
  const isActive = Boolean(match);
  const Icon = item.icon;
  const triggerPrefetch = () => {
    prefetchRouteIntent(queryClient, item.to, person);
  };

  const link = (
    <Link
      to={item.to}
      aria-label={item.label}
      aria-current={isActive ? "page" : undefined}
      onPointerEnter={triggerPrefetch}
      onFocus={triggerPrefetch}
      {...(onNavigate !== undefined ? { onClick: onNavigate } : {})}
      className={[
        "flex items-center rounded-sm border text-sm font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary",
        collapsed
          ? "mx-auto h-9 w-9 justify-center p-0"
          : "gap-2.5 px-2.5 py-1.5",
        isActive
          ? "border-border-hairline bg-surface text-ink-strong shadow-control"
          : "border-transparent text-ink-muted hover:bg-rail-hover hover:text-ink-strong",
      ].join(" ")}
    >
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
              className="mono-id hidden shrink-0 text-xs font-medium text-ink-muted opacity-0 transition-opacity duration-150 group-hover:opacity-100 pointer-fine:inline"
            >
              {item.shortcut}
            </span>
          ) : null}
        </>
      )}
    </Link>
  );

  if (collapsed) {
    return (
      <div className="group relative">
        <Tooltip>
          <TooltipTrigger asChild>{link}</TooltipTrigger>
          <TooltipContent side="right">{item.label}</TooltipContent>
        </Tooltip>
      </div>
    );
  }

  return <div className="group relative">{link}</div>;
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
      className={`flex-1 overflow-y-auto py-3 space-y-4 ${collapsed ? "px-1.5" : "px-2.5"}`}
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
  footerItems,
  collapsed,
  onNavigate,
}: {
  person: CurrentPersonResponse;
  footerItems: NavItem[];
  collapsed: boolean;
  onNavigate?: () => void;
}) {
  const queryClient = useQueryClient();
  const profilePath = `/persons/${person.id}`;
  const isProfileActive = Boolean(useMatch({ path: profilePath, end: true }));
  const initials = getInitials(person.name);
  const roleLabel = formatRoleLabel(person.active_role);
  const settingsItems = footerItems.filter((item) => item.to !== profilePath);

  const profileLink = (
    <Link
      to={profilePath}
      aria-label={`My Profile (${person.name})`}
      aria-current={isProfileActive ? "page" : undefined}
      onPointerEnter={() =>
        prefetchRouteIntent(queryClient, profilePath, person)
      }
      onFocus={() => prefetchRouteIntent(queryClient, profilePath, person)}
      {...(onNavigate !== undefined ? { onClick: onNavigate } : {})}
      className={[
        "flex items-center rounded-sm border transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary",
        collapsed
          ? "mx-auto h-9 w-9 justify-center p-0"
          : "gap-2.5 px-2 py-1.5",
        isProfileActive
          ? "border-border-hairline bg-surface shadow-control"
          : "border-transparent hover:bg-rail-hover",
      ].join(" ")}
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
    </Link>
  );

  return (
    <div
      className={`border-t border-border-hairline py-2.5 space-y-1 ${
        collapsed ? "px-1.5" : "px-2.5"
      }`}
    >
      {settingsItems.map((item) => (
        <SidebarNavItem
          key={item.to}
          item={item}
          collapsed={collapsed}
          person={person}
          {...(onNavigate !== undefined ? { onNavigate } : {})}
        />
      ))}

      <div className="group relative">
        {collapsed ? (
          <Tooltip>
            <TooltipTrigger asChild>{profileLink}</TooltipTrigger>
            <TooltipContent side="right">
              {person.name} ({roleLabel})
            </TooltipContent>
          </Tooltip>
        ) : (
          profileLink
        )}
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
  const { primaryGroups, footerItems } = buildGroupedWorkspaceNav(person);
  const primaryCta = getPrimaryCta(person.active_role);
  const mobilePrimary = getMobilePrimaryDestination(person.active_role);
  const MobilePrimaryIcon = mobilePrimary.icon;

  const showPeopleMobileTab = person.active_role !== "STUDENT";

  return (
    <TooltipProvider delayDuration={180}>
      <aside
        aria-label="Primary navigation"
        className={`sidebar-rail hidden md:sticky md:top-0 md:flex md:h-dvh md:overflow-hidden shrink-0 flex-col bg-rail-surface text-ink-body border-r border-border-hairline ${
          collapsed ? "w-12" : "w-64"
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
          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                onClick={toggleSidebar}
                aria-label={
                  collapsed ? "Expand navigation" : "Collapse navigation"
                }
                aria-expanded={!collapsed}
                className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 w-8 items-center justify-center rounded-sm text-ink-muted transition-colors duration-150 hover:bg-rail-hover hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                {collapsed ? (
                  <PanelLeftOpen className="h-4 w-4" aria-hidden={true} />
                ) : (
                  <PanelLeftClose className="h-4 w-4" aria-hidden={true} />
                )}
              </button>
            </TooltipTrigger>
            <TooltipContent side="right">
              {collapsed ? "Expand navigation ([)" : "Collapse navigation ([)"}
            </TooltipContent>
          </Tooltip>
        </div>

        {primaryCta ? (
          <div className={`pt-3 ${collapsed ? "px-1.5" : "px-2.5"}`}>
            <Tooltip>
              <TooltipTrigger asChild>
                <Link
                  to={primaryCta.to}
                  className={`btn-tactile flex h-9 items-center rounded-sm bg-primary text-sm font-medium text-surface shadow-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${
                    collapsed ? "mx-auto w-9 justify-center p-0" : "gap-2 px-3"
                  }`}
                >
                  <Plus className="h-4 w-4 shrink-0" aria-hidden={true} />
                  {collapsed ? (
                    <span className="sr-only">{primaryCta.label}</span>
                  ) : (
                    <span className="truncate">{primaryCta.label}</span>
                  )}
                </Link>
              </TooltipTrigger>
              {collapsed ? (
                <TooltipContent side="right">{primaryCta.title}</TooltipContent>
              ) : null}
            </Tooltip>
          </div>
        ) : null}

        <GroupedNavList
          groups={primaryGroups}
          collapsed={collapsed}
          person={person}
        />

        <SidebarFooter
          person={person}
          footerItems={footerItems}
          collapsed={collapsed}
        />
        <button
          type="button"
          onClick={toggleSidebar}
          aria-label={
            collapsed ? "Expand sidebar rail" : "Collapse sidebar rail"
          }
          title={
            collapsed ? "Expand navigation ([)" : "Collapse navigation ([)"
          }
          className="btn-tactile absolute inset-y-0 right-0 z-20 hidden w-1.5 cursor-col-resize bg-transparent transition-colors duration-150 hover:bg-primary/20 focus-visible:bg-primary/30 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring md:block"
        />
      </aside>

      <nav
        aria-label="Mobile quick navigation"
        className={`fixed inset-x-0 bottom-0 z-30 grid ${
          showPeopleMobileTab ? "grid-cols-5" : "grid-cols-4"
        } border-t border-border-hairline bg-surface pb-safe shadow-popover md:hidden`}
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
        {showPeopleMobileTab ? (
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
        ) : null}
        <button
          type="button"
          onClick={() => setCommandPaletteOpen(true)}
          className="btn-tactile flex flex-col items-center justify-center gap-0.5 py-2 text-xs font-medium text-ink-muted hover:text-ink-strong"
        >
          <Search className="h-4 w-4" aria-hidden="true" />
          <span>Search</span>
        </button>
        <button
          type="button"
          onClick={onOpenMobile}
          className="btn-tactile flex flex-col items-center justify-center gap-0.5 py-2 text-xs font-medium text-ink-muted hover:text-ink-strong"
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
          <div className="flex h-full flex-col pb-safe">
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
                className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-rail-hover hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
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
              footerItems={footerItems}
              collapsed={false}
              onNavigate={onCloseMobile}
            />
          </div>
        </SheetContent>
      </Sheet>
    </TooltipProvider>
  );
}
