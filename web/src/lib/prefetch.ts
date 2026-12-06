import type { QueryClient } from "@tanstack/react-query";
import { apiClient, type CurrentPersonResponse } from "../api/client";
import { canReadAuditLogs, canViewSubjects } from "../auth/roles";
import { ACADEMIC_GROUPS_PAGE_SIZE } from "./academicGroups";

export const routeLoaders = {
  home: () =>
    import("../pages/HomePage").then((m) => ({ default: m.HomePage })),
  groups: () =>
    import("../pages/GroupsPage").then((m) => ({ default: m.GroupsPage })),
  groupDetail: () =>
    import("../pages/GroupDetailPage").then((m) => ({
      default: m.GroupDetailPage,
    })),
  groupSubject: () =>
    import("../pages/GroupSubjectPage").then((m) => ({
      default: m.GroupSubjectPage,
    })),
  specialGroups: () =>
    import("../pages/SpecialGroupsPage").then((m) => ({
      default: m.SpecialGroupsPage,
    })),
  subjects: () =>
    import("../pages/SubjectsPage").then((m) => ({ default: m.SubjectsPage })),
  sessions: () =>
    import("../pages/SessionsPage").then((m) => ({ default: m.SessionsPage })),
  sessionDetail: () =>
    import("../pages/SessionDetailPage").then((m) => ({
      default: m.SessionDetailPage,
    })),
  people: () =>
    import("../pages/PeopleDirectoryPage").then((m) => ({
      default: m.PeopleDirectoryPage,
    })),
  personDashboard: () =>
    import("../pages/PersonDashboardPage").then((m) => ({
      default: m.PersonDashboardPage,
    })),
  managePeople: () =>
    import("../pages/ManagePeoplePage").then((m) => ({
      default: m.ManagePeoplePage,
    })),
  imports: () =>
    import("../pages/ImportsPage").then((m) => ({ default: m.ImportsPage })),
  auditLogs: () =>
    import("../pages/AuditLogsPage").then((m) => ({
      default: m.AuditLogsPage,
    })),
  settings: () =>
    import("../pages/SettingsPage").then((m) => ({ default: m.SettingsPage })),
} as const;

const PREFETCH_STALE_TIME_MS = 30_000;

/** Prefetches the lazy JS route chunk matching a destination path. */
export function prefetchRouteChunk(to: string): void {
  const pathname = to.split("?")[0];
  if (pathname === "/") {
    void routeLoaders.home();
    return;
  }
  if (pathname === "/groups") {
    void routeLoaders.groups();
    return;
  }
  if (pathname.startsWith("/groups/")) {
    const segments = pathname
      .slice("/groups/".length)
      .split("/")
      .filter(Boolean);
    if (segments.length >= 3 && segments[1] === "subjects") {
      void routeLoaders.groupSubject();
    } else {
      void routeLoaders.groupDetail();
    }
    return;
  }
  if (
    pathname === "/special-groups" ||
    pathname.startsWith("/special-groups/")
  ) {
    void routeLoaders.specialGroups();
    return;
  }
  if (pathname === "/subjects") {
    void routeLoaders.subjects();
    return;
  }
  if (pathname === "/sessions") {
    void routeLoaders.sessions();
    return;
  }
  if (pathname.startsWith("/sessions/")) {
    void routeLoaders.sessionDetail();
    return;
  }
  if (pathname === "/people") {
    void routeLoaders.people();
    return;
  }
  if (pathname.startsWith("/persons/")) {
    void routeLoaders.personDashboard();
    return;
  }
  if (pathname === "/manage/people") {
    void routeLoaders.managePeople();
    return;
  }
  if (pathname === "/imports") {
    void routeLoaders.imports();
    return;
  }
  if (pathname === "/audit-logs") {
    void routeLoaders.auditLogs();
    return;
  }
  if (pathname === "/settings") {
    void routeLoaders.settings();
  }
}

/** Prefetches both route chunk and baseline query data on pointer/focus intent. */
export function prefetchRouteIntent(
  queryClient: QueryClient,
  to: string,
  person: CurrentPersonResponse,
): void {
  prefetchRouteChunk(to);
  const pathname = to.split("?")[0];

  if (pathname === "/") {
    void queryClient.prefetchQuery({
      queryKey: ["home", "recent-sessions", person.id, person.active_role],
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async () => {
        const res = await apiClient.GET("/api/v1/sessions");
        return res.data?.items ?? [];
      },
    });
    return;
  }

  if (pathname === "/groups") {
    void queryClient.prefetchQuery({
      queryKey: ["academic-hierarchy"],
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async () => {
        const res = await apiClient.GET("/api/v1/academic-hierarchy");
        return res.data;
      },
    });
    void queryClient.prefetchQuery({
      queryKey: ["academic-groups", "list", [], "OPEN", "", 0],
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async () => {
        const res = await apiClient.GET("/api/v1/academic-groups", {
          params: {
            query: {
              lifecycle: "OPEN",
              limit: ACADEMIC_GROUPS_PAGE_SIZE,
            },
          },
        });
        return {
          items: res.data?.items ?? [],
          totalCount: res.data?.total_count ?? res.data?.items.length ?? 0,
        };
      },
    });
    return;
  }

  if (pathname === "/sessions") {
    void queryClient.prefetchQuery({
      queryKey: ["sessions", "", "ALL", "ALL"],
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async () => {
        const res = await apiClient.GET("/api/v1/sessions", {
          params: { query: { lifecycle_state: "ALL" } },
        });
        return res.data?.items ?? [];
      },
    });
    return;
  }

  if (pathname === "/subjects" && canViewSubjects(person.active_role)) {
    void queryClient.prefetchQuery({
      queryKey: ["subjects", "list", ""],
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async () => {
        const res = await apiClient.GET("/api/v1/subjects");
        return res.data?.items ?? [];
      },
    });
    return;
  }

  if (pathname === "/special-groups") {
    void queryClient.prefetchQuery({
      queryKey: ["special-groups", "list", "ALL", ""],
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async () => {
        const res = await apiClient.GET("/api/v1/special-groups", {
          params: { query: { lifecycle: "ALL" } },
        });
        return res.data?.items ?? [];
      },
    });
    return;
  }

  if (pathname === "/people") {
    void queryClient.prefetchQuery({
      queryKey: ["people", "directory", "", "ALL"],
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async () => {
        const res = await apiClient.GET("/api/v1/people");
        return res.data?.items ?? [];
      },
    });
    return;
  }

  if (pathname === "/audit-logs" && canReadAuditLogs(person.active_role)) {
    void routeLoaders.auditLogs();
  }
}

/** Runs a state/route transition inside document.startViewTransition when supported and motion is allowed. */
export function startViewTransitionIfSupported(update: () => void): void {
  if (typeof document === "undefined") {
    update();
    return;
  }
  const prefersReduced =
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (!prefersReduced && typeof document.startViewTransition === "function") {
    document.startViewTransition(update);
    return;
  }
  update();
}
