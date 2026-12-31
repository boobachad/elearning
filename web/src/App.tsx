import {
  QueryClient,
  QueryClientProvider,
  QueryErrorResetBoundary,
} from "@tanstack/react-query";
import {
  type CSSProperties,
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import {
  BrowserRouter,
  Navigate,
  Outlet,
  Route,
  Routes,
  useLocation,
  useNavigate,
} from "react-router-dom";
import { Toaster } from "sonner";
import { ApiRequestError } from "@/api/client";
import { THEME_STORAGE_KEY, useThemeStore } from "@/stores/useThemeStore";
import { useUiStore } from "@/stores/useUiStore";
import { AuthProvider, useAuth } from "./auth/AuthProvider";
import {
  canManagePeople,
  canReadAuditLogs,
  canViewSubjects,
} from "./auth/roles";
import { RouteErrorBoundary } from "./components/RouteErrorBoundary";
import { Sidebar } from "./components/Sidebar";
import { TopBar } from "./components/TopBar";
import "./index.css";
import { prefetchRouteChunk, routeLoaders } from "./lib/prefetch";

const LoginPage = lazy(routeLoaders.login);

const CommandPalette = lazy(() =>
  import("./components/CommandPalette").then((m) => ({
    default: m.CommandPalette,
  })),
);

const AuditLogsPage = lazy(routeLoaders.auditLogs);
const GroupDetailPage = lazy(routeLoaders.groupDetail);
const GroupSubjectPage = lazy(routeLoaders.groupSubject);
const GroupsPage = lazy(routeLoaders.groups);
const HomePage = lazy(routeLoaders.home);
const ImportsPage = lazy(routeLoaders.imports);
const PeoplePage = lazy(routeLoaders.people);
const BulkActionsPage = lazy(routeLoaders.bulkActions);
const HierarchyConfigPage = lazy(routeLoaders.hierarchyConfig);
const NewSessionPage = lazy(routeLoaders.newSession);
const RosterOverhaulPage = lazy(routeLoaders.rosterOverhaul);
const PersonDashboardPage = lazy(routeLoaders.personDashboard);
const SessionDetailPage = lazy(routeLoaders.sessionDetail);
const SessionsPage = lazy(routeLoaders.sessions);
const SettingsPage = lazy(routeLoaders.settings);
const SpecialGroupsPage = lazy(routeLoaders.specialGroups);
const StudentAttendancePage = lazy(routeLoaders.studentAttendance);
const SubjectsPage = lazy(routeLoaders.subjects);

function isEditableElement(target: EventTarget | null): boolean {
  const candidates = [
    target instanceof HTMLElement ? target : null,
    typeof document !== "undefined" &&
    document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null,
  ];
  for (const el of candidates) {
    if (!el) {
      continue;
    }
    if (
      el instanceof HTMLInputElement ||
      el instanceof HTMLTextAreaElement ||
      el instanceof HTMLSelectElement ||
      el.isContentEditable
    ) {
      return true;
    }
  }
  return false;
}

function LoadingScreen() {
  return (
    <section
      className="min-h-dvh bg-canvas flex items-center justify-center p-6"
      aria-busy="true"
      aria-label="Loading workspace"
    >
      <div className="w-full max-w-md space-y-3 rounded-md border border-border-hairline bg-surface p-6">
        <div className="h-5 w-32 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
        <div className="h-4 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
        <div className="h-4 w-2/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
      </div>
    </section>
  );
}

function RequireAuth() {
  const { isLoading, isAuthenticated } = useAuth();
  const location = useLocation();

  useEffect(() => {
    if (isAuthenticated) {
      prefetchRouteChunk(location.pathname);
    }
  }, [isAuthenticated, location.pathname]);

  if (isLoading) {
    return <LoadingScreen />;
  }
  if (!isAuthenticated) {
    return <Navigate to="/login" replace />;
  }
  return <Outlet />;
}

function RequireManagementRole() {
  const { person } = useAuth();
  if (!person || !canManagePeople(person.active_role)) {
    return <Navigate to="/" replace />;
  }
  return <Outlet />;
}

function RequireSubjectsRole() {
  const { person } = useAuth();
  if (!person || !canViewSubjects(person.active_role)) {
    return <Navigate to="/groups" replace />;
  }
  return <Outlet />;
}

function RequirePeopleDirectoryRole() {
  const { person } = useAuth();
  if (!person || person.active_role === "STUDENT") {
    return <Navigate to="/" replace />;
  }
  return <Outlet />;
}

function RequireSessionCreatorRole() {
  const { person } = useAuth();
  if (!person || person.active_role === "STUDENT") {
    return <Navigate to="/sessions" replace />;
  }
  return <Outlet />;
}

function RequireStudentRole() {
  const { person } = useAuth();
  if (person?.active_role !== "STUDENT") {
    return <Navigate to="/" replace />;
  }
  return <Outlet />;
}

function RequireAuditLogsRole() {
  const { person } = useAuth();
  if (!person || !canReadAuditLogs(person.active_role)) {
    return <Navigate to="/" replace />;
  }
  return <Outlet />;
}

function isDenseWorkspaceRoute(pathname: string): boolean {
  const segments = pathname.split("/").filter(Boolean);
  if (segments.length === 2 && segments[0] === "sessions") {
    return true;
  }
  if (
    segments.length === 4 &&
    segments[0] === "groups" &&
    segments[2] === "subjects"
  ) {
    return true;
  }
  return false;
}

function resolveRouteTitle(pathname: string): string {
  if (pathname === "/") return "Home · eLearn";
  if (pathname === "/groups") return "Academic Groups · eLearn";
  if (pathname === "/groups/bulk-actions") return "Bulk Actions · eLearn";
  if (pathname === "/groups/hierarchy") return "Academic Hierarchy · eLearn";
  if (pathname.startsWith("/groups/")) return "Cohort Detail · eLearn";
  if (pathname === "/special-groups") return "Special Groups · eLearn";
  if (pathname.endsWith("/overhaul")) return "Roster Overhaul · eLearn";
  if (pathname.startsWith("/special-groups/")) return "Special Group · eLearn";
  if (pathname === "/subjects") return "Subjects · eLearn";
  if (pathname === "/sessions") return "Teaching Sessions · eLearn";
  if (pathname === "/sessions/new") return "New Session · eLearn";
  if (pathname.startsWith("/sessions/")) return "Session Detail · eLearn";
  if (pathname === "/attendance") return "My Attendance · eLearn";
  if (pathname === "/people") return "People Directory · eLearn";
  if (pathname.startsWith("/persons/")) return "Person Profile · eLearn";
  if (pathname === "/imports") return "Bulk Imports · eLearn";
  if (pathname === "/audit-logs") return "Audit Logs · eLearn";
  if (pathname === "/settings") return "Settings · eLearn";
  return "eLearn Workspace";
}

function AuthenticatedLayout() {
  const { person, switchRole, logout } = useAuth();
  const location = useLocation();
  const navigate = useNavigate();
  const denseRoute = isDenseWorkspaceRoute(location.pathname);

  const commandPaletteOpen = useUiStore((s) => s.commandPaletteOpen);
  const filePreviewDocked = useUiStore((s) => s.filePreviewDocked);
  const filePreviewWidth = useUiStore((s) => s.filePreviewWidth);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [roleMenuOpen, setRoleMenuOpen] = useState(false);
  void denseRoute;

  const chordPendingRef = useRef(false);
  const chordTimerRef = useRef<number | null>(null);

  const handleToggleSidebar = useCallback(() => {
    useUiStore.getState().toggleSidebar();
  }, []);

  useEffect(() => {
    if (!person) {
      return;
    }

    const clearChord = () => {
      chordPendingRef.current = false;
      if (chordTimerRef.current !== null) {
        window.clearTimeout(chordTimerRef.current);
        chordTimerRef.current = null;
      }
    };

    const handleKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        clearChord();
        setRoleMenuOpen(false);
        useUiStore.getState().toggleCommandPalette();
        return;
      }

      if (
        useUiStore.getState().commandPaletteOpen ||
        isEditableElement(event.target)
      ) {
        return;
      }

      if (event.metaKey || event.ctrlKey || event.altKey) {
        clearChord();
        return;
      }

      if (event.key === "[" && !event.shiftKey) {
        event.preventDefault();
        clearChord();
        handleToggleSidebar();
        return;
      }

      if (event.shiftKey && event.key.toLowerCase() === "r") {
        if (person.roles.length > 1) {
          event.preventDefault();
          clearChord();
          setRoleMenuOpen((prev) => !prev);
        }
        return;
      }

      if (event.shiftKey) {
        clearChord();
        return;
      }

      const key = event.key.toLowerCase();
      if (chordPendingRef.current) {
        clearChord();
        let targetRoute: string | null = null;
        if (key === "h") {
          targetRoute = "/";
        } else if (key === "g") {
          targetRoute = "/groups";
        } else if (key === "s") {
          targetRoute = "/sessions";
        } else if (key === "p" && person.active_role !== "STUDENT") {
          targetRoute = "/people";
        } else if (key === "a" && person.active_role === "STUDENT") {
          targetRoute = "/attendance";
        }
        if (targetRoute) {
          event.preventDefault();
          navigate(targetRoute);
        }
        return;
      }

      if (key === "g") {
        chordPendingRef.current = true;
        chordTimerRef.current = window.setTimeout(() => {
          chordPendingRef.current = false;
          chordTimerRef.current = null;
        }, 1000);
      }
    };

    document.addEventListener("keydown", handleKeyDown);
    return () => {
      clearChord();
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [handleToggleSidebar, navigate, person]);

  if (!person) {
    return <Navigate to="/login" replace />;
  }

  const dockedStyle: CSSProperties | undefined = filePreviewDocked
    ? ({ "--file-preview-w": `${filePreviewWidth}px` } as CSSProperties)
    : undefined;

  return (
    <div className="min-h-dvh overflow-x-clip bg-canvas text-ink-body flex">
      <title>{resolveRouteTitle(location.pathname)}</title>
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50 focus:rounded-sm focus:bg-primary focus:px-3 focus:py-2 focus:text-sm focus:font-medium focus:text-primary-foreground focus:shadow-popover"
      >
        Skip to main content
      </a>
      <Sidebar
        person={person}
        mobileOpen={mobileNavOpen}
        onOpenMobile={() => setMobileNavOpen(true)}
        onCloseMobile={() => setMobileNavOpen(false)}
      />

      <div
        style={dockedStyle}
        className={`min-w-0 flex-1 flex flex-col transition-[padding] duration-150 ${
          filePreviewDocked ? "workspace-docked-preview" : ""
        }`}
      >
        <TopBar
          person={person}
          onOpenMobileNav={() => setMobileNavOpen(true)}
          onSwitchRole={switchRole}
          onLogout={logout}
          roleMenuOpenExternal={roleMenuOpen}
          onRoleMenuOpenChange={setRoleMenuOpen}
        />

        <main
          id="main-content"
          tabIndex={-1}
          className="min-w-0 flex-1 p-4 pb-24 md:p-6"
        >
          <div className="mx-auto w-full max-w-7xl">
            <QueryErrorResetBoundary>
              {({ reset }) => (
                <RouteErrorBoundary onReset={reset}>
                  <Suspense
                    fallback={
                      <div
                        className="space-y-4 py-6"
                        role="status"
                        aria-label="Loading workspace"
                      >
                        <div className="h-7 w-48 animate-pulse motion-reduce:animate-none rounded-sm bg-surface-muted" />
                        <div className="h-32 w-full animate-pulse motion-reduce:animate-none rounded-md bg-surface-muted" />
                      </div>
                    }
                  >
                    <Outlet />
                  </Suspense>
                </RouteErrorBoundary>
              )}
            </QueryErrorResetBoundary>
          </div>
        </main>
      </div>

      {commandPaletteOpen ? (
        <Suspense fallback={null}>
          <CommandPalette person={person} onSwitchRole={switchRole} />
        </Suspense>
      ) : null}
    </div>
  );
}

/** Router-agnostic shell root containing QueryClientProvider, AuthProvider, Toaster, and Routes. */
export function AppShell() {
  const resolvedTheme = useThemeStore((s) => s.resolvedTheme);
  const syncSystemTheme = useThemeStore((s) => s.syncSystemTheme);
  const syncFromStorage = useThemeStore((s) => s.syncFromStorage);

  useEffect(() => {
    syncSystemTheme();
    if (typeof window === "undefined") {
      return;
    }
    const handleStorage = (event: StorageEvent) => {
      if (event.key === THEME_STORAGE_KEY) {
        syncFromStorage(event.newValue);
      }
    };
    window.addEventListener("storage", handleStorage);

    if (typeof window.matchMedia !== "function") {
      return () => window.removeEventListener("storage", handleStorage);
    }
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const handleChange = () => syncSystemTheme();
    media.addEventListener("change", handleChange);
    return () => {
      window.removeEventListener("storage", handleStorage);
      media.removeEventListener("change", handleChange);
    };
  }, [syncSystemTheme, syncFromStorage]);

  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: {
            refetchOnWindowFocus: false,
            staleTime: 30_000,
            retry: (failureCount, error) => {
              if (
                error instanceof ApiRequestError &&
                error.status >= 400 &&
                error.status < 500
              ) {
                return false;
              }
              return failureCount < 2;
            },
          },
        },
      }),
  );

  return (
    <QueryClientProvider client={queryClient}>
      <AuthProvider>
        <Toaster
          position="bottom-right"
          theme={resolvedTheme}
          toastOptions={{
            classNames: {
              toast:
                "rounded-md border border-border-hairline bg-popover text-ink-strong shadow-popover",
              title: "text-sm font-medium text-ink-strong",
              description: "text-xs text-ink-muted",
              actionButton:
                "rounded-sm bg-primary px-2.5 py-1 text-xs font-medium text-surface hover:bg-primary-hover",
              cancelButton:
                "rounded-sm border border-border-control bg-surface px-2.5 py-1 text-xs font-medium text-ink-strong hover:bg-surface-muted",
            },
          }}
          mobileOffset={{
            bottom: "calc(4.5rem + env(safe-area-inset-bottom, 0px))",
            left: "16px",
            right: "16px",
          }}
        />
        <Routes>
          <Route
            path="/login"
            element={
              <Suspense fallback={null}>
                <title>Sign in · eLearn</title>
                <LoginPage />
              </Suspense>
            }
          />
          <Route element={<RequireAuth />}>
            <Route element={<AuthenticatedLayout />}>
              <Route path="/" element={<HomePage />} />
              <Route path="/groups" element={<GroupsPage />} />
              <Route path="/groups/:slug" element={<GroupDetailPage />} />
              <Route
                path="/groups/:slug/subjects/:code"
                element={<GroupSubjectPage />}
              />
              <Route path="/special-groups" element={<SpecialGroupsPage />} />
              <Route
                path="/special-groups/:slug"
                element={<SpecialGroupsPage />}
              />
              <Route element={<RequireSubjectsRole />}>
                <Route path="/subjects" element={<SubjectsPage />} />
              </Route>
              <Route path="/sessions" element={<SessionsPage />} />
              <Route element={<RequireSessionCreatorRole />}>
                <Route path="/sessions/new" element={<NewSessionPage />} />
              </Route>
              <Route path="/sessions/:slug" element={<SessionDetailPage />} />
              <Route path="/persons/:id" element={<PersonDashboardPage />} />
              <Route element={<RequireStudentRole />}>
                <Route path="/attendance" element={<StudentAttendancePage />} />
              </Route>
              <Route element={<RequirePeopleDirectoryRole />}>
                <Route path="/people" element={<PeoplePage />} />
              </Route>
              <Route element={<RequireManagementRole />}>
                <Route
                  path="/groups/bulk-actions"
                  element={<BulkActionsPage />}
                />
                <Route
                  path="/groups/hierarchy"
                  element={<HierarchyConfigPage />}
                />
                <Route
                  path="/special-groups/:slug/overhaul"
                  element={<RosterOverhaulPage />}
                />
                <Route path="/imports" element={<ImportsPage />} />
              </Route>
              <Route element={<RequireAuditLogsRole />}>
                <Route path="/audit-logs" element={<AuditLogsPage />} />
              </Route>
              <Route path="/settings" element={<SettingsPage />} />
            </Route>
          </Route>
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </AuthProvider>
    </QueryClientProvider>
  );
}

/** Production SPA entrypoint wrapped in BrowserRouter. */
function App() {
  return (
    <BrowserRouter>
      <AppShell />
    </BrowserRouter>
  );
}

export default App;
