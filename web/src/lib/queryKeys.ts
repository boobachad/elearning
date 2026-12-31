/**
 * Centralized TanStack Query key factory (SSOT §3 Track 7).
 * Keeps prefetch, list, infinite-list, detail, and invalidation keys in lockstep.
 */
export const queryKeys = {
  homeLiveSessions: (personId: string, activeRole: string) =>
    ["home", "sessions", "live", personId, activeRole] as const,
  homeEndedSessions: (personId: string, activeRole: string) =>
    ["home", "sessions", "ended", personId, activeRole] as const,
  homeRecentSessions: (personId: string, activeRole: string) =>
    ["home", "recent-sessions", personId, activeRole] as const,
  personDashboard: (id: string) => ["person", "dashboard", id] as const,
  academicHierarchy: () => ["academic-hierarchy"] as const,
  academicGroupsInfinite: (
    prefix: readonly string[],
    lifecycle: string,
    search: string,
    hasActiveStudents?: boolean,
  ) =>
    [
      "academic-groups",
      "infinite",
      prefix,
      lifecycle,
      search,
      hasActiveStudents ?? null,
    ] as const,
  academicGroupDetail: (slug: string) => ["academic-group", slug] as const,
  sessionsInfinite: (params: {
    search: string;
    includeContent?: boolean;
    lifecycle: string;
    groupType: string;
    from: string;
    to: string;
  }) =>
    [
      "sessions",
      "infinite",
      params.search,
      Boolean(params.includeContent),
      params.lifecycle,
      params.groupType,
      params.from,
      params.to,
    ] as const,
  sessionDetail: (slug: string) => ["session-detail", slug] as const,
  subjectsList: (search: string) => ["subjects", "list", search] as const,
  specialGroupsList: (lifecycle: string, search: string) =>
    ["special-groups", "list", lifecycle, search] as const,
  peopleInfinite: (search: string, role: string, status: string) =>
    ["people", "infinite", search, role, status] as const,
  auditLogsInfinite: (params: {
    operation: string;
    outcome: string;
    targetType: string;
    actorId: string;
    from: string;
    to: string;
    q: string;
  }) =>
    [
      "audit-logs",
      "infinite",
      params.operation,
      params.outcome,
      params.targetType,
      params.actorId,
      params.from,
      params.to,
      params.q,
    ] as const,
  attendanceStatuses: (includeInactive = false) =>
    ["attendance", "statuses", includeInactive] as const,
  sessionAttendance: (sessionId: string) =>
    ["attendance", "session", sessionId] as const,
  mySessionAttendance: (sessionId: string) =>
    ["attendance", "my-session", sessionId] as const,
  myAttendanceSummary: (groupId?: string) =>
    ["attendance", "my-summary", groupId ?? ""] as const,
  cohortAttendance: (slug: string, filterKey: string) =>
    ["attendance", "cohort", slug, filterKey] as const,
} as const;
