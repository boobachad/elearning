import {
  ChevronDown,
  ChevronRight,
  LogOut,
  Menu,
  Search,
  Settings,
  UserCircle,
} from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { toast } from "sonner";
import {
  ApiRequestError,
  type CurrentPersonResponse,
  type Role,
} from "../api/client";

export interface TopBarProps {
  person: CurrentPersonResponse;
  onOpenMobileNav: () => void;
  onOpenCommandPalette?: () => void;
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
): Crumb[] {
  if (pathname === "/") {
    return [{ label: "Home" }];
  }
  if (pathname === "/groups") {
    return [{ label: "Home", to: "/" }, { label: "Academic Groups" }];
  }
  if (pathname.startsWith("/groups/")) {
    const rest = pathname.slice("/groups/".length).split("/").filter(Boolean);
    if (rest.length === 1) {
      return [
        { label: "Home", to: "/" },
        { label: "Academic Groups", to: "/groups" },
        { label: "Group" },
      ];
    }
    if (rest.length >= 3 && rest[1] === "subjects") {
      return [
        { label: "Home", to: "/" },
        { label: "Academic Groups", to: "/groups" },
        { label: "Group", to: `/groups/${rest[0]}` },
        { label: decodeURIComponent(rest[2]) },
      ];
    }
  }
  if (pathname === "/special-groups") {
    return [{ label: "Home", to: "/" }, { label: "Special Groups" }];
  }
  if (pathname.startsWith("/special-groups/")) {
    return [
      { label: "Home", to: "/" },
      { label: "Special Groups", to: "/special-groups" },
      { label: "Special Group" },
    ];
  }
  if (pathname === "/subjects") {
    return [{ label: "Home", to: "/" }, { label: "Subjects" }];
  }
  if (pathname === "/sessions") {
    return [{ label: "Home", to: "/" }, { label: "Sessions" }];
  }
  if (pathname.startsWith("/sessions/")) {
    if (activeRole === "STUDENT") {
      return [{ label: "Home", to: "/" }, { label: "Session" }];
    }
    return [
      { label: "Home", to: "/" },
      { label: "Sessions", to: "/sessions" },
      { label: "Session" },
    ];
  }
  if (pathname === "/people") {
    return [{ label: "Home", to: "/" }, { label: "People" }];
  }
  if (pathname === "/manage/people") {
    return [{ label: "Home", to: "/" }, { label: "Manage People" }];
  }
  if (pathname === "/imports") {
    return [{ label: "Home", to: "/" }, { label: "CSV Imports" }];
  }
  if (pathname === "/audit-logs") {
    return [{ label: "Home", to: "/" }, { label: "Audit Logs" }];
  }
  if (pathname === "/settings") {
    return [{ label: "Home", to: "/" }, { label: "Settings" }];
  }
  if (pathname.startsWith("/persons/")) {
    const targetId = pathname.slice("/persons/".length).split("/")[0];
    if (targetId === personId) {
      return [{ label: "Home", to: "/" }, { label: "My Profile" }];
    }
    return [
      { label: "Home", to: "/" },
      { label: "People", to: "/people" },
      { label: "Profile" },
    ];
  }
  return [{ label: "Home", to: "/" }];
}

/** Sticky 56px warm-paper top header bar with breadcrumbs, Cmd+K Command Palette trigger, role switcher, and user menu. */
export function TopBar({
  person,
  onOpenMobileNav,
  onOpenCommandPalette,
  onSwitchRole,
  onLogout,
  roleMenuOpenExternal,
  onRoleMenuOpenChange,
}: TopBarProps) {
  const location = useLocation();
  const navigate = useNavigate();
  const [roleMenuOpenInternal, setRoleMenuOpenInternal] = useState(false);
  const [userMenuOpen, setUserMenuOpen] = useState(false);
  const [switchingRole, setSwitchingRole] = useState(false);
  const [signingOut, setSigningOut] = useState(false);

  const roleMenuOpen = roleMenuOpenExternal ?? roleMenuOpenInternal;
  const setRoleMenuOpen = (next: boolean | ((prev: boolean) => boolean)) => {
    const resolved = typeof next === "function" ? next(roleMenuOpen) : next;
    if (onRoleMenuOpenChange) {
      onRoleMenuOpenChange(resolved);
    } else {
      setRoleMenuOpenInternal(resolved);
    }
  };

  const roleMenuRef = useRef<HTMLDivElement | null>(null);
  const userMenuRef = useRef<HTMLDivElement | null>(null);

  const crumbs = buildBreadcrumbs(
    location.pathname,
    person.id,
    person.active_role,
  );
  const canSwitchRoles = person.roles.length > 1;

  useEffect(() => {
    if (!roleMenuOpen && !userMenuOpen) {
      return;
    }
    const handlePointerDown = (event: MouseEvent) => {
      const target = event.target as Node | null;
      if (
        roleMenuRef.current &&
        target &&
        !roleMenuRef.current.contains(target)
      ) {
        if (onRoleMenuOpenChange) {
          onRoleMenuOpenChange(false);
        } else {
          setRoleMenuOpenInternal(false);
        }
      }
      if (
        userMenuRef.current &&
        target &&
        !userMenuRef.current.contains(target)
      ) {
        setUserMenuOpen(false);
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        if (onRoleMenuOpenChange) {
          onRoleMenuOpenChange(false);
        } else {
          setRoleMenuOpenInternal(false);
        }
        setUserMenuOpen(false);
      }
    };
    document.addEventListener("mousedown", handlePointerDown);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handlePointerDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [onRoleMenuOpenChange, roleMenuOpen, userMenuOpen]);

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
    <header className="sticky top-0 z-20 flex h-14 items-center justify-between gap-4 border-b border-border-hairline bg-canvas/90 backdrop-blur-xs px-4 md:px-6">
      <div className="flex min-w-0 items-center gap-3">
        <button
          type="button"
          onClick={onOpenMobileNav}
          aria-label="Open navigation"
          className="inline-flex h-9 w-9 items-center justify-center rounded-sm border border-border-hairline bg-surface text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary md:hidden"
        >
          <Menu className="h-4 w-4" aria-hidden="true" />
        </button>

        <nav aria-label="Breadcrumb" className="min-w-0">
          <ol className="flex items-center gap-1.5 text-sm">
            {crumbs.map((crumb, index) => {
              const isLast = index === crumbs.length - 1;
              return (
                <Fragment key={crumb.label}>
                  {index > 0 ? (
                    <li
                      aria-hidden="true"
                      className="hidden text-ink-muted sm:inline-flex"
                    >
                      <ChevronRight className="h-3.5 w-3.5" />
                    </li>
                  ) : null}
                  <li
                    className={
                      !isLast ? "hidden truncate sm:inline-flex" : "truncate"
                    }
                  >
                    {crumb.to && !isLast ? (
                      <Link
                        to={crumb.to}
                        className="text-ink-muted hover:text-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      >
                        {crumb.label}
                      </Link>
                    ) : (
                      <span
                        aria-current={isLast ? "page" : undefined}
                        className="font-medium text-ink-strong"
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

      {onOpenCommandPalette ? (
        <button
          type="button"
          onClick={onOpenCommandPalette}
          aria-label="Open command palette"
          className="hidden h-9 w-full max-w-sm items-center justify-between gap-3 rounded-pill border border-border-hairline bg-surface px-3.5 text-sm text-ink-muted shadow-control transition-colors duration-150 hover:border-border-control hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary md:inline-flex"
        >
          <span className="flex min-w-0 items-center gap-2">
            <Search className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            <span className="truncate">Jump or search...</span>
          </span>
          <kbd className="mono-id shrink-0 rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 text-xs font-medium text-ink-muted">
            ⌘K
          </kbd>
        </button>
      ) : null}

      <div className="flex shrink-0 items-center gap-2.5">
        <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2 py-1 text-xs font-medium text-ink-strong">
          {person.active_role}
        </span>

        {canSwitchRoles ? (
          <div ref={roleMenuRef} className="relative">
            <button
              type="button"
              disabled={switchingRole}
              aria-haspopup="menu"
              aria-expanded={roleMenuOpen}
              onClick={() => {
                setUserMenuOpen(false);
                setRoleMenuOpen((prev) => !prev);
              }}
              className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <span>Switch role</span>
              <ChevronDown
                className="h-3.5 w-3.5 text-ink-muted"
                aria-hidden="true"
              />
            </button>

            {roleMenuOpen ? (
              <div
                role="menu"
                aria-label="Switch active role"
                className="absolute right-0 mt-1.5 w-48 rounded-md border border-border-hairline bg-surface py-1 shadow-popover"
              >
                {person.roles.map((role) => {
                  const selected = role === person.active_role;
                  return (
                    <button
                      key={role}
                      type="button"
                      role="menuitemradio"
                      aria-checked={selected}
                      onClick={() => {
                        void handleSelectRole(role);
                      }}
                      className={`flex w-full items-center justify-between px-3 py-2 text-left text-sm transition-colors duration-150 ${
                        selected
                          ? "bg-primary-soft font-semibold text-primary"
                          : "text-ink-body hover:bg-surface-muted"
                      }`}
                    >
                      <span>{role}</span>
                      {selected ? (
                        <span className="text-xs font-medium text-primary">
                          Active
                        </span>
                      ) : null}
                    </button>
                  );
                })}
              </div>
            ) : null}
          </div>
        ) : null}

        <div ref={userMenuRef} className="relative">
          <button
            type="button"
            aria-label={`Account menu (${person.name})`}
            aria-haspopup="menu"
            aria-expanded={userMenuOpen}
            onClick={() => {
              setRoleMenuOpen(false);
              setUserMenuOpen((prev) => !prev);
            }}
            className="btn-tactile inline-flex h-9 items-center gap-2 rounded-sm border border-border-hairline bg-surface px-2.5 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            <UserCircle className="h-4 w-4 text-ink-muted" aria-hidden="true" />
            <span className="hidden max-w-36 truncate sm:inline">
              {person.name}
            </span>
            <ChevronDown
              className="h-3.5 w-3.5 text-ink-muted"
              aria-hidden="true"
            />
          </button>

          {userMenuOpen ? (
            <div
              role="menu"
              aria-label="Account menu"
              className="absolute right-0 mt-1.5 w-48 rounded-md border border-border-hairline bg-surface py-1 shadow-popover"
            >
              <div className="border-b border-border-hairline px-3 py-2">
                <p className="truncate text-sm font-medium text-ink-strong">
                  {person.name}
                </p>
                <p className="truncate text-xs text-ink-muted">
                  {person.email}
                </p>
              </div>
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  setUserMenuOpen(false);
                  navigate("/settings");
                }}
                className="flex w-full items-center gap-2 px-3 py-2 text-left text-sm text-ink-body hover:bg-surface-muted"
              >
                <Settings
                  className="h-4 w-4 text-ink-muted"
                  aria-hidden="true"
                />
                <span>Settings</span>
              </button>
              <button
                type="button"
                role="menuitem"
                disabled={signingOut}
                onClick={() => {
                  void handleLogout();
                }}
                className="flex w-full items-center gap-2 px-3 py-2 text-left text-sm text-status-red-text hover:bg-status-red-soft disabled:opacity-60"
              >
                <LogOut className="h-4 w-4" aria-hidden="true" />
                <span>Sign out</span>
              </button>
            </div>
          ) : null}
        </div>
      </div>
    </header>
  );
}
