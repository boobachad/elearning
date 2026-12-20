import {
  QueryClient,
  QueryClientProvider,
  QueryErrorResetBoundary,
} from "@tanstack/react-query";
import {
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
import { LoginPage } from "./pages/LoginPage";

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

function AuthenticatedLayout() {
  const { person, switchRole, logout } = useAuth();
  const location = useLocation();
  const navigate = useNavigate();
  const denseRoute = isDenseWorkspaceRoute(location.pathname);

  const commandPaletteOpen = useUiStore((s) => s.commandPaletteOpen);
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
        } else if (key === "p") {
          targetRoute = "/people";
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

  return (
    <div className="min-h-dvh bg-canvas text-ink-body flex">
      <Sidebar
        person={person}
        mobileOpen={mobileNavOpen}
        onOpenMobile={() => setMobileNavOpen(true)}
        onCloseMobile={() => setMobileNavOpen(false)}
      />

      <div className="min-w-0 flex-1 flex flex-col">
        <TopBar
          person={person}
          onOpenMobileNav={() => setMobileNavOpen(true)}
          onSwitchRole={switchRole}
          onLogout={logout}
          roleMenuOpenExternal={roleMenuOpen}
          onRoleMenuOpenChange={setRoleMenuOpen}
        />

        <main className="flex-1 p-4 pb-20 md:p-6">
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
          richColors
          mobileOffset={{
            bottom: "calc(4.5rem + env(safe-area-inset-bottom, 0px))",
            left: "16px",
            right: "16px",
          }}
        />
        <Routes>
          <Route path="/login" element={<LoginPage />} />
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
              <Route path="/sessions/new" element={<NewSessionPage />} />
              <Route path="/sessions/:slug" element={<SessionDetailPage />} />
              <Route path="/persons/:id" element={<PersonDashboardPage />} />
              <Route path="/people" element={<PeoplePage />} />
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
