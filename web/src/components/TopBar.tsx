import {
  Check,
  ChevronDown,
  ChevronRight,
  LogOut,
  Menu,
  MoreHorizontal,
  Search,
  Settings,
  User,
} from "lucide-react";
import { Fragment, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { toast } from "sonner";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Kbd } from "@/components/ui/kbd";
import { formatRole } from "@/lib/format";
import { getInitials } from "@/lib/nav";
import { useBreadcrumbStore } from "@/stores/useBreadcrumbStore";
import { useUiStore } from "@/stores/useUiStore";
import {
  ApiRequestError,
  type CurrentPersonResponse,
  type Role,
} from "../api/client";
import { ThemeToggle } from "./ThemeToggle";

export interface TopBarProps {
  person: CurrentPersonResponse;
  onOpenMobileNav: () => void;
  onSwitchRole: (role: Role) => Promise<unknown>;
  onLogout: () => Promise<void>;
  roleMenuOpenExternal?: boolean;
  onRoleMenuOpenChange?: (open: boolean) => void;
}

interface Crumb {
  label: string;
  to?: string;
}

function buildBreadcrumbs(
  pathname: string,
  personId: string,
  activeRole: Role,
  labels: Record<string, string>,
): Crumb[] {
  if (pathname === "/") {
    return [{ label: "Home" }];
  }
  if (pathname === "/groups") {
    return [{ label: "Home", to: "/" }, { label: "Academic Groups" }];
  }
  if (pathname === "/groups/bulk-actions") {
    return [
      { label: "Home", to: "/" },
      { label: "Academic Groups", to: "/groups" },
      { label: "Bulk Actions" },
    ];
  }
  if (pathname === "/groups/hierarchy") {
    return [
      { label: "Home", to: "/" },
      { label: "Academic Groups", to: "/groups" },
      { label: "Configure Hierarchy" },
    ];
  }
  if (pathname.startsWith("/groups/")) {
    const rest = pathname.slice("/groups/".length).split("/").filter(Boolean);
    const [groupSlug, subRoute, subjectCode] = rest;
    if (rest.length === 1 && groupSlug !== undefined) {
      return [
        { label: "Home", to: "/" },
        { label: "Academic Groups", to: "/groups" },
        { label: labels[groupSlug] ?? "Group" },
      ];
    }
    if (
      rest.length >= 3 &&
      groupSlug !== undefined &&
      subRoute === "subjects" &&
      subjectCode !== undefined
    ) {
      return [
        { label: "Home", to: "/" },
        { label: "Academic Groups", to: "/groups" },
        { label: labels[groupSlug] ?? "Group", to: `/groups/${groupSlug}` },
        { label: labels[subjectCode] ?? decodeURIComponent(subjectCode) },
      ];
    }
  }
  if (pathname === "/special-groups") {
    return [{ label: "Home", to: "/" }, { label: "Special Groups" }];
  }
  if (pathname.startsWith("/special-groups/")) {
    const rest = pathname
      .slice("/special-groups/".length)
      .split("/")
      .filter(Boolean);
    const slug = rest[0] ?? "";
    if (rest[1] === "overhaul") {
      return [
        { label: "Home", to: "/" },
        { label: "Special Groups", to: "/special-groups" },
        {
          label: labels[slug] ?? "Special Group",
          to: `/special-groups/${slug}`,
        },
        { label: "Roster Overhaul" },
      ];
    }
    return [
      { label: "Home", to: "/" },
      { label: "Special Groups", to: "/special-groups" },
      { label: labels[slug] ?? "Special Group" },
    ];
  }
  if (pathname === "/subjects") {
    return [{ label: "Home", to: "/" }, { label: "Subjects" }];
  }
  if (pathname === "/sessions") {
    return [{ label: "Home", to: "/" }, { label: "Sessions" }];
  }
  if (pathname === "/sessions/new") {
    return [
      { label: "Home", to: "/" },
      { label: "Sessions", to: "/sessions" },
      { label: "Start Session" },
    ];
  }
  if (pathname.startsWith("/sessions/")) {
    const rest = pathname.slice("/sessions/".length).split("/").filter(Boolean);
    const slug = rest[0] ?? "";
    return [
      { label: "Home", to: "/" },
      { label: "Sessions", to: "/sessions" },
      { label: labels[slug] ?? "Session" },
    ];
  }
  if (pathname === "/attendance") {
    return [{ label: "Home", to: "/" }, { label: "Attendance" }];
  }
  if (pathname === "/people") {
    return [{ label: "Home", to: "/" }, { label: "People" }];
  }
  if (pathname === "/imports") {
    return [{ label: "Home", to: "/" }, { label: "Bulk Imports" }];
  }
  if (pathname === "/audit-logs") {
    return [{ label: "Home", to: "/" }, { label: "Audit Logs" }];
  }
  if (pathname === "/settings") {
    return [{ label: "Home", to: "/" }, { label: "Settings" }];
  }
  if (pathname.startsWith("/persons/")) {
    const targetId = pathname.slice("/persons/".length).split("/")[0] ?? "";
    if (targetId === personId) {
      return [{ label: "Home", to: "/" }, { label: "My Profile" }];
    }
    if (activeRole === "STUDENT") {
      return [
        { label: "Home", to: "/" },
        { label: labels[targetId] ?? "Profile" },
      ];
    }
    return [
      { label: "Home", to: "/" },
      { label: "People", to: "/people" },
      { label: labels[targetId] ?? "Profile" },
    ];
  }
  return [{ label: "Home", to: "/" }];
}

/** Sticky 56px top header bar with breadcrumbs, Cmd+K Command Palette trigger, unified role switcher pill, theme toggle, and monogram account menu. */
export function TopBar({
  person,
  onOpenMobileNav,
  onSwitchRole,
  onLogout,
  roleMenuOpenExternal,
  onRoleMenuOpenChange,
}: TopBarProps) {
  const location = useLocation();
  const breadcrumbLabels = useBreadcrumbStore((state) => state.labels);
  const setCommandPaletteOpen = useUiStore(
    (state) => state.setCommandPaletteOpen,
  );
  const navigate = useNavigate();
  const [roleMenuOpenInternal, setRoleMenuOpenInternal] = useState(false);
  const [userMenuOpen, setUserMenuOpen] = useState(false);
  const [switchingRole, setSwitchingRole] = useState(false);
  const [signingOut, setSigningOut] = useState(false);

  const roleMenuOpen = roleMenuOpenExternal ?? roleMenuOpenInternal;
  const setRoleMenuOpen = (next: boolean) => {
    if (onRoleMenuOpenChange) {
      onRoleMenuOpenChange(next);
    } else {
      setRoleMenuOpenInternal(next);
    }
  };

  const crumbs = buildBreadcrumbs(
    location.pathname,
    person.id,
    person.active_role,
    breadcrumbLabels,
  );
  const mobileParentCrumb =
    crumbs.length >= 3 ? crumbs[crumbs.length - 2] : undefined;
  const ancestorCrumbs = crumbs.slice(0, -1);
  const hasCollapsedAncestors = crumbs.length >= 3;
  const canSwitchRoles = person.roles.length > 1;
  const initials = getInitials(person.name);
  const activeRoleLabel = formatRole(person.active_role);

  const handleSelectRole = async (nextRole: Role) => {
    setRoleMenuOpen(false);
    if (nextRole === person.active_role || switchingRole) {
      return;
    }
    setSwitchingRole(true);
    try {
      await onSwitchRole(nextRole);
    } catch (err) {
      toast.error(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to switch role. Please try again.",
      );
    } finally {
      setSwitchingRole(false);
    }
  };

  const handleLogout = async () => {
    setUserMenuOpen(false);
    if (signingOut) {
      return;
    }
    setSigningOut(true);
    try {
      await onLogout();
    } catch (err) {
      toast.error(
        err instanceof ApiRequestError ? err.message : "Unable to sign out.",
      );
    } finally {
      setSigningOut(false);
    }
  };

  return (
    <header className="@container sticky top-0 z-20 flex h-14 items-center justify-between gap-1.5 border-b border-border-hairline bg-canvas/90 px-2.5 backdrop-blur-xs @md:gap-3 @md:px-5 @xl:gap-4 @xl:px-6">
      <div className="flex min-w-0 flex-1 items-center gap-1.5 @md:gap-2.5">
        <button
          type="button"
          onClick={onOpenMobileNav}
          aria-label="Open navigation"
          className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 w-8 shrink-0 items-center justify-center rounded-sm border border-border-hairline bg-surface text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary sm:h-9 sm:w-9 md:hidden"
        >
          <Menu className="h-4 w-4" aria-hidden="true" />
        </button>

        {mobileParentCrumb?.to ? (
          <Link
            to={mobileParentCrumb.to}
            aria-label={`Back to ${mobileParentCrumb.label}`}
            title={`Back to ${mobileParentCrumb.label}`}
            className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary pointer-coarse:min-h-11 pointer-coarse:min-w-11 @md:hidden"
          >
            <ChevronRight className="h-4 w-4 rotate-180" aria-hidden="true" />
          </Link>
        ) : null}

        <nav aria-label="Breadcrumb" className="min-w-0 flex-1">
          <ol className="flex min-w-0 items-center gap-1 text-sm @md:gap-1.5">
            {hasCollapsedAncestors ? (
              <>
                <li className="hidden shrink-0 items-center @md:inline-flex @4xl:hidden">
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <button
                        type="button"
                        aria-label="Show parent breadcrumbs"
                        title="Show full breadcrumb path"
                        className="btn-tactile inline-flex h-7 w-7 pointer-coarse:min-h-11 pointer-coarse:min-w-11 items-center justify-center rounded-xs text-ink-muted transition-colors duration-150 hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      >
                        <MoreHorizontal
                          className="h-4 w-4"
                          aria-hidden="true"
                        />
                      </button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent
                      align="start"
                      sideOffset={6}
                      aria-label="Breadcrumb path"
                      className="w-52 p-1"
                    >
                      {ancestorCrumbs.map((ancestor) => (
                        <DropdownMenuItem
                          key={`${ancestor.to ?? ancestor.label}:${ancestor.label}`}
                          disabled={!ancestor.to}
                          onSelect={() => {
                            if (ancestor.to) {
                              void navigate(ancestor.to);
                            }
                          }}
                          className="rounded-xs px-2.5 py-1.5 text-xs font-medium"
                        >
                          <span className="truncate">{ancestor.label}</span>
                        </DropdownMenuItem>
                      ))}
                    </DropdownMenuContent>
                  </DropdownMenu>
                </li>
                <li
                  aria-hidden="true"
                  className="hidden shrink-0 text-ink-muted @md:inline-flex @4xl:hidden"
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </li>
              </>
            ) : null}

            {crumbs.map((crumb, index) => {
              const isLast = index === crumbs.length - 1;
              const ancestorVisibilityClass = hasCollapsedAncestors
                ? "hidden shrink-0 whitespace-nowrap @4xl:inline-flex"
                : "hidden shrink-0 whitespace-nowrap @md:inline-flex";
              const separatorVisibilityClass = hasCollapsedAncestors
                ? "hidden shrink-0 text-ink-muted @4xl:inline-flex"
                : "hidden shrink-0 text-ink-muted @md:inline-flex";

              return (
                <Fragment
                  key={`${crumb.to ?? location.pathname}:${crumb.label}`}
                >
                  {index > 0 ? (
                    <li aria-hidden="true" className={separatorVisibilityClass}>
                      <ChevronRight className="h-3.5 w-3.5" />
                    </li>
                  ) : null}
                  <li
                    className={
                      !isLast
                        ? ancestorVisibilityClass
                        : "min-w-0 flex-1 truncate"
                    }
                  >
                    {crumb.to && !isLast ? (
                      <Link
                        to={crumb.to}
                        className="text-ink-muted transition-colors duration-150 hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      >
                        {crumb.label}
                      </Link>
                    ) : (
                      <span
                        aria-current={isLast ? "page" : undefined}
                        title={crumb.label}
                        className="block truncate font-medium text-ink-strong"
                      >
                        {crumb.label}
                      </span>
                    )}
                  </li>
                </Fragment>
              );
            })}
          </ol>
        </nav>
      </div>

      <button
        type="button"
        onClick={() => setCommandPaletteOpen(true)}
        aria-label="Open command palette"
        title="Search (⌘K)"
        className="btn-tactile hidden h-9 w-9 shrink-0 items-center justify-center rounded-sm border border-border-hairline bg-surface text-ink-muted shadow-control transition-colors duration-150 hover:border-border-strong hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary pointer-coarse:min-h-11 pointer-coarse:min-w-11 md:inline-flex @4xl:hidden"
      >
        <Search className="h-4 w-4" aria-hidden="true" />
      </button>

      <button
        type="button"
        onClick={() => setCommandPaletteOpen(true)}
        aria-label="Open command palette"
        className="btn-tactile hidden h-9 w-full max-w-xs shrink-0 items-center justify-between gap-3 rounded-sm border border-border-hairline bg-surface px-3 text-sm text-ink-muted shadow-control transition-colors duration-150 hover:border-border-strong hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary @4xl:inline-flex @5xl:max-w-sm"
      >
        <span className="flex min-w-0 items-center gap-2">
          <Search className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span className="truncate">
            {person.active_role === "STUDENT"
              ? "Search sessions, groups, subjects..."
              : "Search sessions, groups, people..."}
          </span>
        </span>
        <Kbd meta className="shrink-0">
          K
        </Kbd>
      </button>

      <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
        <ThemeToggle variant="compact" />

        {canSwitchRoles ? (
          <DropdownMenu
            open={roleMenuOpen}
            onOpenChange={(next) => {
              if (next) {
                setUserMenuOpen(false);
              }
              setRoleMenuOpen(next);
            }}
          >
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                disabled={switchingRole}
                aria-label={`Switch role (${activeRoleLabel})`}
                title="Switch active role"
                className="btn-tactile inline-flex h-9 items-center gap-1 rounded-sm border border-border-hairline bg-surface px-2 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary sm:gap-1.5 sm:px-2.5"
              >
                <span
                  className="hidden h-1.5 w-1.5 shrink-0 rounded-pill bg-primary sm:inline-block"
                  aria-hidden="true"
                />
                <span className="max-w-21 truncate whitespace-nowrap text-xs font-medium sm:max-w-none">
                  {activeRoleLabel}
                </span>
                <ChevronDown
                  className={`h-3.5 w-3.5 shrink-0 text-ink-muted transition-transform duration-150 ease-[var(--ease-out)] ${
                    roleMenuOpen ? "rotate-180" : ""
                  }`}
                  aria-hidden="true"
                />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent
              align="end"
              sideOffset={6}
              aria-label="Switch active role"
              className="w-52 p-1"
            >
              <div className="flex items-center justify-between px-2.5 py-1.5">
                <span className="eyebrow-label">Active role</span>
                <Kbd>Shift+R</Kbd>
              </div>
              <DropdownMenuRadioGroup
                value={person.active_role}
                onValueChange={(value) => {
                  void handleSelectRole(value as Role);
                }}
              >
                {person.roles.map((role) => {
                  const selected = role === person.active_role;
                  return (
                    <DropdownMenuRadioItem
                      key={role}
                      value={role}
                      className={`rounded-xs px-2.5 py-2 text-xs font-medium ${
                        selected
                          ? "bg-surface-tint text-ink-strong"
                          : "text-ink-body"
                      }`}
                    >
                      <span>{formatRole(role)}</span>
                      {selected ? (
                        <Check
                          className="h-3.5 w-3.5 shrink-0 text-primary"
                          aria-hidden="true"
                        />
                      ) : null}
                    </DropdownMenuRadioItem>
                  );
                })}
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        ) : (
          <span className="inline-flex h-9 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-sm border border-border-hairline bg-surface-muted px-2 text-xs font-medium text-ink-strong sm:px-2.5">
            <span
              className="hidden h-1.5 w-1.5 shrink-0 rounded-pill bg-primary sm:inline-block"
              aria-hidden="true"
            />
            <span className="text-xs font-medium">{activeRoleLabel}</span>
          </span>
        )}

        <DropdownMenu
          open={userMenuOpen}
          onOpenChange={(next) => {
            if (next) {
              setRoleMenuOpen(false);
            }
            setUserMenuOpen(next);
          }}
        >
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              aria-label={`Account menu (${person.name})`}
              className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-hairline bg-surface px-1.5 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary sm:gap-2 sm:px-2"
            >
              <span
                aria-hidden="true"
                className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-pill bg-surface-tint text-xs font-semibold text-primary"
              >
                {initials}
              </span>
              <span
                title={person.name}
                className="hidden max-w-32 truncate text-xs font-medium @2xl:inline"
              >
                {person.name}
              </span>
              <ChevronDown
                className={`hidden h-3.5 w-3.5 shrink-0 text-ink-muted transition-transform duration-150 ease-[var(--ease-out)] sm:inline ${
                  userMenuOpen ? "rotate-180" : ""
                }`}
                aria-hidden="true"
              />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            align="end"
            sideOffset={6}
            aria-label="Account menu"
            className="w-56 p-1"
          >
            <div className="mb-1 border-b border-border-hairline px-2.5 py-2">
              <p
                title={person.name}
                className="truncate text-sm font-semibold text-ink-strong"
              >
                {person.name}
              </p>
              <p
                title={person.email}
                className="truncate text-xs text-ink-muted"
              >
                {person.email}
              </p>
            </div>
            <DropdownMenuItem
              onSelect={() => {
                setUserMenuOpen(false);
                void navigate(`/persons/${person.id}`);
              }}
              className="rounded-xs px-2.5 py-2 text-xs font-medium"
            >
              <User
                className="h-3.5 w-3.5 shrink-0 text-ink-muted"
                aria-hidden="true"
              />
              <span>My Profile</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              onSelect={() => {
                setUserMenuOpen(false);
                void navigate("/settings");
              }}
              className="rounded-xs px-2.5 py-2 text-xs font-medium"
            >
              <Settings
                className="h-3.5 w-3.5 shrink-0 text-ink-muted"
                aria-hidden="true"
              />
              <span>Settings</span>
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              disabled={signingOut}
              onSelect={() => {
                void handleLogout();
              }}
              className="rounded-xs px-2.5 py-2 text-xs font-medium text-status-red-text data-[highlighted]:bg-status-red-soft data-[highlighted]:text-status-red-text"
            >
              <LogOut className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
              <span>Sign out</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </header>
  );
}
