import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  BrowserRouter,
  Navigate,
  Outlet,
  Route,
  Routes,
  useLocation,
} from "react-router-dom";
import { Toaster } from "sonner";
import { AuthProvider, useAuth } from "./auth/AuthProvider";
import {
  canManagePeople,
  canReadAuditLogs,
  canViewSubjects,
} from "./auth/roles";
import { Sidebar } from "./components/Sidebar";
import { TopBar } from "./components/TopBar";
import "./index.css";
import { AuditLogsPage } from "./pages/AuditLogsPage";
import { GroupDetailPage } from "./pages/GroupDetailPage";
import { GroupSubjectPage } from "./pages/GroupSubjectPage";
import { GroupsPage } from "./pages/GroupsPage";
import { HomePage } from "./pages/HomePage";
import { ImportsPage } from "./pages/ImportsPage";
import { LoginPage } from "./pages/LoginPage";
import { ManagePeoplePage } from "./pages/ManagePeoplePage";
import { PeopleDirectoryPage } from "./pages/PeopleDirectoryPage";
import { PersonDashboardPage } from "./pages/PersonDashboardPage";
import { SessionDetailPage } from "./pages/SessionDetailPage";
import { SessionsPage } from "./pages/SessionsPage";
import { SettingsPage } from "./pages/SettingsPage";
import { SpecialGroupsPage } from "./pages/SpecialGroupsPage";
import { SubjectsPage } from "./pages/SubjectsPage";

function LoadingScreen() {
  return (
    <section
      className="min-h-screen bg-canvas flex items-center justify-center p-6"
      aria-busy="true"
      aria-label="Loading workspace"
    >
      <div className="w-full max-w-md space-y-3 rounded-md border border-border-hairline bg-surface p-6">
        <div className="h-5 w-32 rounded-xs bg-surface-muted animate-pulse" />
        <div className="h-4 w-full rounded-xs bg-surface-muted animate-pulse" />
        <div className="h-4 w-2/3 rounded-xs bg-surface-muted animate-pulse" />
      </div>
    </section>
  );
}

function RequireAuth() {
  const { isLoading, isAuthenticated } = useAuth();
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
  const denseRoute = isDenseWorkspaceRoute(location.pathname);
  const [sidebarCollapsed, setSidebarCollapsed] = useState(() => denseRoute);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);

  useEffect(() => {
    setSidebarCollapsed(isDenseWorkspaceRoute(location.pathname));
  }, [location.pathname]);

  if (!person) {
    return <Navigate to="/login" replace />;
  }

  return (
    <div className="min-h-screen bg-canvas text-ink-body flex">
      <Sidebar
        person={person}
        collapsed={sidebarCollapsed}
        onToggleCollapse={() => setSidebarCollapsed((prev) => !prev)}
        mobileOpen={mobileNavOpen}
        onCloseMobile={() => setMobileNavOpen(false)}
      />

      <div className="min-w-0 flex-1 flex flex-col">
        <TopBar
          person={person}
          onOpenMobileNav={() => setMobileNavOpen(true)}
          onSwitchRole={switchRole}
          onLogout={logout}
        />

        <main className="flex-1 p-4 md:p-6">
          <div className="mx-auto w-full max-w-7xl">
            <Outlet />
          </div>
        </main>
      </div>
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
