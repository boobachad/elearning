import type { QueryClient } from "@tanstack/react-query";
import {
  apiClient,
  type CurrentPersonResponse,
  toApiRequestError,
} from "../api/client";
import { canReadAuditLogs, canViewSubjects } from "../auth/roles";
import { ACADEMIC_GROUPS_PAGE_SIZE } from "./academicGroups";
import { getLast30DaysFromIso, resolveBrowserTimeZone } from "./date";
import { queryKeys } from "./queryKeys";

export const routeLoaders = {
  home: () =>
    import("../pages/HomePage").then((m) => ({ default: m.HomePage })),
  login: () =>
    import("../pages/LoginPage").then((m) => ({ default: m.LoginPage })),
  groups: () =>
    import("@/features/groups/GroupsPage").then((m) => ({
      default: m.GroupsPage,
    })),
  groupDetail: () =>
    import("@/features/groups/GroupDetailPage").then((m) => ({
      default: m.GroupDetailPage,
    })),
  groupSubject: () =>
    import("@/features/groups/GroupSubjectPage").then((m) => ({
      default: m.GroupSubjectPage,
    })),
  specialGroups: () =>
    import("@/features/special-groups/SpecialGroupsPage").then((m) => ({
      default: m.SpecialGroupsPage,
    })),
  subjects: () =>
    import("../pages/SubjectsPage").then((m) => ({ default: m.SubjectsPage })),
  sessions: () =>
    import("@/features/sessions/SessionsPage").then((m) => ({
      default: m.SessionsPage,
    })),
  sessionDetail: () =>
    import("@/features/sessions/SessionDetailPage").then((m) => ({
      default: m.SessionDetailPage,
    })),
  people: () =>
    import("@/features/people/PeoplePage").then((m) => ({
      default: m.PeoplePage,
    })),
  personDashboard: () =>
    import("../pages/PersonDashboardPage").then((m) => ({
      default: m.PersonDashboardPage,
    })),
  bulkActions: () =>
    import("@/features/groups/BulkActionsPage").then((m) => ({
      default: m.BulkActionsPage,
    })),
  hierarchyConfig: () =>
    import("@/features/groups/HierarchyConfigPage").then((m) => ({
      default: m.HierarchyConfigPage,
    })),
  newSession: () =>
    import("@/features/sessions/NewSessionPage").then((m) => ({
      default: m.NewSessionPage,
    })),
  rosterOverhaul: () =>
    import("@/features/special-groups/RosterOverhaulPage").then((m) => ({
      default: m.RosterOverhaulPage,
    })),
  imports: () =>
    import("@/features/imports/ImportsPage").then((m) => ({
      default: m.ImportsPage,
    })),
  auditLogs: () =>
    import("@/features/audit/AuditLogsPage").then((m) => ({
      default: m.AuditLogsPage,
    })),
  settings: () =>
    import("../pages/SettingsPage").then((m) => ({ default: m.SettingsPage })),
  studentAttendance: () =>
    import("../pages/StudentAttendancePage").then((m) => ({
      default: m.StudentAttendancePage,
    })),
} as const;

const PREFETCH_STALE_TIME_MS = 30_000;

export const SESSIONS_LIST_PAGE_SIZE = 50;

/** Prefetches the lazy JS route chunk matching a destination path. */
export function prefetchRouteChunk(to: string): void {
  const pathname = to.split("?")[0] ?? "";
  if (pathname === "/") {
    void routeLoaders.home();
    return;
  }
  if (pathname === "/groups") {
    void routeLoaders.groups();
    return;
  }
  if (pathname === "/groups/bulk-actions") {
    void routeLoaders.bulkActions();
    return;
  }
  if (pathname === "/groups/hierarchy") {
    void routeLoaders.hierarchyConfig();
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
    pathname.startsWith("/special-groups/") &&
    pathname.endsWith("/overhaul")
  ) {
    void routeLoaders.rosterOverhaul();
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
  if (pathname === "/sessions/new") {
    void routeLoaders.newSession();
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
    return;
  }
  if (pathname === "/attendance") {
    void routeLoaders.studentAttendance();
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
      queryKey: queryKeys.homeRecentSessions(person.id, person.active_role),
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async ({ signal }) => {
        const res = await apiClient.GET("/api/v1/sessions", {
          params: { query: { limit: 20 } },
          signal,
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to prefetch recent sessions.",
          );
        }
        return res.data.items;
      },
    });
    return;
  }

  if (pathname === "/groups") {
    void queryClient.prefetchQuery({
      queryKey: queryKeys.academicHierarchy(),
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async ({ signal }) => {
        const res = await apiClient.GET("/api/v1/academic-hierarchy", {
          signal,
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to prefetch hierarchy.",
          );
        }
        return res.data;
      },
    });
    void queryClient.prefetchInfiniteQuery({
      queryKey: queryKeys.academicGroupsInfinite([], "OPEN", ""),
      initialPageParam: 0,
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async ({ pageParam, signal }) => {
        const offset = typeof pageParam === "number" ? pageParam : 0;
        const res = await apiClient.GET("/api/v1/academic-groups", {
          params: {
            query: {
              lifecycle: "OPEN",
              limit: ACADEMIC_GROUPS_PAGE_SIZE,
              ...(offset > 0 ? { offset } : {}),
            },
          },
          signal,
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to prefetch academic groups.",
          );
        }
        const totalCount = res.data.total_count ?? res.data.items.length;
        const loaded = offset + res.data.items.length;
        return {
          items: res.data.items,
          totalCount,
          nextOffset:
            loaded < totalCount && res.data.items.length > 0 ? loaded : null,
        };
      },
      getNextPageParam: (lastPage: { nextOffset: number | null }) =>
        lastPage.nextOffset,
    });
    return;
  }

  if (pathname === "/sessions") {
    const isStudent = person.active_role === "STUDENT";
    const tz = resolveBrowserTimeZone();
    const defaultFrom = isStudent ? undefined : getLast30DaysFromIso(tz);
    void queryClient.prefetchInfiniteQuery({
      queryKey: queryKeys.sessionsInfinite({
        search: "",
        lifecycle: "ALL",
        groupType: "ALL",
        from: defaultFrom ?? "",
        to: "",
      }),
      initialPageParam: 0,
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async ({ pageParam, signal }) => {
        const offset = typeof pageParam === "number" ? pageParam : 0;
        const res = await apiClient.GET("/api/v1/sessions", {
          params: {
            query: {
              ...(defaultFrom !== undefined ? { from: defaultFrom } : {}),
              limit: SESSIONS_LIST_PAGE_SIZE,
              ...(offset > 0 ? { offset } : {}),
            },
          },
          signal,
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to prefetch sessions.",
          );
        }
        const totalCount = res.data.total_count ?? res.data.items.length;
        const loaded = offset + res.data.items.length;
        return {
          items: res.data.items,
          totalCount,
          nextOffset:
            loaded < totalCount && res.data.items.length > 0 ? loaded : null,
        };
      },
      getNextPageParam: (lastPage: { nextOffset: number | null }) =>
        lastPage.nextOffset,
    });
    return;
  }

  if (pathname === "/subjects" && canViewSubjects(person.active_role)) {
    void queryClient.prefetchQuery({
      queryKey: queryKeys.subjectsList(""),
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async ({ signal }) => {
        const res = await apiClient.GET("/api/v1/subjects", { signal });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to prefetch subjects.",
          );
        }
        return res.data.items;
      },
    });
    return;
  }

  if (pathname === "/special-groups") {
    void queryClient.prefetchQuery({
      queryKey: queryKeys.specialGroupsList("ALL", ""),
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async ({ signal }) => {
        const res = await apiClient.GET("/api/v1/special-groups", {
          params: { query: { lifecycle: "ALL" } },
          signal,
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to prefetch special groups.",
          );
        }
        return res.data.items;
      },
    });
    return;
  }

  if (pathname === "/people" && person.active_role !== "STUDENT") {
    void queryClient.prefetchInfiniteQuery({
      queryKey: queryKeys.peopleInfinite("", "", "ALL"),
      initialPageParam: 0,
      staleTime: PREFETCH_STALE_TIME_MS,
      queryFn: async ({ pageParam, signal }) => {
        const offset = typeof pageParam === "number" ? pageParam : 0;
        const res = await apiClient.GET("/api/v1/people", {
          params: {
            query: { limit: 50, ...(offset > 0 ? { offset } : {}) },
          },
          signal,
        });
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to prefetch people.",
          );
        }
        const total = res.data.total_count ?? res.data.items.length;
        const loaded = offset + res.data.items.length;
        return {
          ...res.data,
          nextOffset:
            loaded < total && res.data.items.length > 0 ? loaded : null,
        };
      },
      getNextPageParam: (lastPage: { nextOffset: number | null }) =>
        lastPage.nextOffset,
    });
    return;
  }

  if (pathname === "/audit-logs" && canReadAuditLogs(person.active_role)) {
    void routeLoaders.auditLogs();
  }
}
