import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  lazy,
  StrictMode,
  Suspense,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { createRoot } from "react-dom/client";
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
import { AuthProvider, useAuth } from "./auth/AuthProvider";
import {
  canManagePeople,
  canReadAuditLogs,
  canViewSubjects,
} from "./auth/roles";
import { DelayedSkeleton } from "./components/DelayedSkeleton";
import { Sidebar } from "./components/Sidebar";
import { TopBar } from "./components/TopBar";
import "./index.css";
import {
  prefetchRouteChunk,
  routeLoaders,
  startViewTransitionIfSupported,
} from "./lib/prefetch";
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
const ManagePeoplePage = lazy(routeLoaders.managePeople);
const PeopleDirectoryPage = lazy(routeLoaders.people);
const PersonDashboardPage = lazy(routeLoaders.personDashboard);
const SessionDetailPage = lazy(routeLoaders.sessionDetail);
const SessionsPage = lazy(routeLoaders.sessions);
const SettingsPage = lazy(routeLoaders.settings);
const SpecialGroupsPage = lazy(routeLoaders.specialGroups);
const SubjectsPage = lazy(routeLoaders.subjects);

const SIDEBAR_STORAGE_KEY = "newelearn_sidebar_collapsed";

function readStoredSidebarCollapsed(): boolean | null {
  if (typeof window === "undefined" || !window.localStorage) {
    return null;
  }
  try {
    const raw = window.localStorage.getItem(SIDEBAR_STORAGE_KEY);
    if (raw === "true") {
      return true;
    }
    if (raw === "false") {
      return false;
    }
    return null;
  } catch {
    // Ignore storage access failures in restricted browser/test contexts.
    return null;
  }
}

function writeStoredSidebarCollapsed(collapsed: boolean): void {
  if (typeof window === "undefined" || !window.localStorage) {
    return;
  }
  try {
    window.localStorage.setItem(
      SIDEBAR_STORAGE_KEY,
      collapsed ? "true" : "false",
    );
  } catch {
    // Ignore storage access failures in restricted browser/test contexts.
  }
}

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
      className="min-h-screen bg-canvas flex items-center justify-center p-6"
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
    if (isLoading || isAuthenticated) {
      prefetchRouteChunk(location.pathname);
    }
  }, [isAuthenticated, isLoading, location.pathname]);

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

  const [sidebarCollapsed, setSidebarCollapsed] = useState(() => {
    const stored = readStoredSidebarCollapsed();
    return stored !== null ? stored : denseRoute;
  });
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [commandPaletteOpen, setCommandPaletteOpen] = useState(false);
  const [roleMenuOpen, setRoleMenuOpen] = useState(false);

  const chordPendingRef = useRef(false);
  const chordTimerRef = useRef<number | null>(null);

  useEffect(() => {
    if (readStoredSidebarCollapsed() === null) {
      setSidebarCollapsed(isDenseWorkspaceRoute(location.pathname));
    }
  }, [location.pathname]);

  const handleToggleSidebar = useCallback(() => {
    setSidebarCollapsed((prev) => {
      const next = !prev;
      writeStoredSidebarCollapsed(next);
      return next;
    });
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
        setCommandPaletteOpen((prev) => !prev);
        return;
      }

      if (commandPaletteOpen || isEditableElement(event.target)) {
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
          targetRoute =
            person.active_role === "STUDENT" ? "/subjects" : "/sessions";
        } else if (key === "p") {
          targetRoute = "/people";
        }
        if (targetRoute) {
          event.preventDefault();
          const destination = targetRoute;
          startViewTransitionIfSupported(() => {
            navigate(destination);
          });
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
  }, [commandPaletteOpen, handleToggleSidebar, navigate, person]);

  if (!person) {
    return <Navigate to="/login" replace />;
  }

  return (
    <div className="min-h-screen bg-canvas text-ink-body flex">
      <Sidebar
        person={person}
        collapsed={sidebarCollapsed}
        onToggleCollapse={handleToggleSidebar}
        mobileOpen={mobileNavOpen}
        onOpenMobile={() => setMobileNavOpen(true)}
        onCloseMobile={() => setMobileNavOpen(false)}
        onOpenCommandPalette={() => setCommandPaletteOpen(true)}
      />

      <div className="min-w-0 flex-1 flex flex-col">
        <TopBar
          person={person}
          onOpenMobileNav={() => setMobileNavOpen(true)}
          onOpenCommandPalette={() => setCommandPaletteOpen(true)}
          onSwitchRole={switchRole}
          onLogout={logout}
          roleMenuOpenExternal={roleMenuOpen}
          onRoleMenuOpenChange={setRoleMenuOpen}
        />

        <main className="flex-1 p-4 pb-20 md:p-6">
          <div className="mx-auto w-full max-w-7xl">
            <Suspense fallback={<DelayedSkeleton />}>
              <Outlet />
            </Suspense>
          </div>
        </main>
      </div>

      {commandPaletteOpen ? (
        <Suspense fallback={null}>
          <CommandPalette
            open={commandPaletteOpen}
            onClose={() => setCommandPaletteOpen(false)}
            person={person}
            onSwitchRole={switchRole}
          />
        </Suspense>
      ) : null}
    </div>
  );
}

/** Router-agnostic shell root containing QueryClientProvider, AuthProvider, Toaster, and Routes. */
export function AppShell() {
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
        <Toaster position="bottom-right" />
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
              <Route path="/sessions/:slug" element={<SessionDetailPage />} />
              <Route path="/persons/:id" element={<PersonDashboardPage />} />
              <Route path="/people" element={<PeopleDirectoryPage />} />
              <Route element={<RequireManagementRole />}>
                <Route path="/manage/people" element={<ManagePeoplePage />} />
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
export function App() {
  return (
    <BrowserRouter>
      <AppShell />
    </BrowserRouter>
  );
}

const rootElement = document.getElementById("root");
if (rootElement) {
  createRoot(rootElement).render(
    <StrictMode>
      <App />
    </StrictMode>,
  );
}

export default App;
