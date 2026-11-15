import type { Role, SessionLifecycleState } from "../api/client";

export const ALL_ROLES: readonly Role[] = [
  "ADMIN",
  "MANAGEMENT",
  "FACULTY",
  "GUEST_INSTRUCTOR",
  "STUDENT",
];

const ELEVATED_ROLES: ReadonlySet<Role> = new Set(["ADMIN", "MANAGEMENT"]);

/** Returns true when activeRole grants people governance access (/manage/people). */
export function canManagePeople(activeRole: Role): boolean {
  return activeRole === "ADMIN" || activeRole === "MANAGEMENT";
}

/** Returns true when activeRole grants academic hierarchy, group, subject, and placement management. */
export function canManageAcademic(activeRole: Role): boolean {
  return activeRole === "ADMIN" || activeRole === "MANAGEMENT";
}

/** Returns true when activeRole can start a teaching session. */
export function canStartSession(activeRole: Role): boolean {
  return (
    activeRole === "ADMIN" ||
    activeRole === "MANAGEMENT" ||
    activeRole === "FACULTY" ||
    activeRole === "GUEST_INSTRUCTOR"
  );
}

/** Returns true when activeRole can inspect all teaching sessions regardless of instructor. */
export function canInspectAllSessions(activeRole: Role): boolean {
  return activeRole === "ADMIN" || activeRole === "MANAGEMENT";
}

/** Returns true when viewer may open and read session content (enforces No Peeping on peer instructor timelines). */
export function canViewSessionContent(
  activeRole: Role,
  instructorId: string,
  viewerId: string,
): boolean {
  if (
    activeRole === "ADMIN" ||
    activeRole === "MANAGEMENT" ||
    activeRole === "STUDENT"
  ) {
    return true;
  }
  return instructorId === viewerId;
}

/** Returns true when viewer may mutate a non-locked teaching session's blocks, files, or metadata. */
export function canMutateSessionContent(
  activeRole: Role,
  instructorId: string,
  viewerId: string,
  lifecycleState: SessionLifecycleState,
): boolean {
  if (lifecycleState === "LOCKED") {
    return false;
  }
  if (activeRole === "ADMIN" || activeRole === "MANAGEMENT") {
    return true;
  }
  if (activeRole === "FACULTY" || activeRole === "GUEST_INSTRUCTOR") {
    return instructorId === viewerId;
  }
  return false;
}

/** Returns true when activeRole can browse the global Subjects directory (/subjects). */
export function canViewSubjects(activeRole: Role): boolean {
  return (
    activeRole === "ADMIN" ||
    activeRole === "MANAGEMENT" ||
    activeRole === "FACULTY" ||
    activeRole === "STUDENT"
  );
}

/** Returns true when activeRole can unlink Google SSO identities. */
export function canUnlinkGoogle(activeRole: Role): boolean {
  return activeRole === "ADMIN";
}

/** Returns true when activeRole grants read access to append-only audit logs (/audit-logs). */
export function canReadAuditLogs(activeRole: Role): boolean {
  return activeRole === "ADMIN" || activeRole === "MANAGEMENT";
}

/** Returns roles that actorRole is permitted to assign or revoke under vertical hierarchy. */
export function assignableRolesForActor(actorRole: Role): Role[] {
  if (actorRole === "ADMIN") {
    return [...ALL_ROLES];
  }
  if (actorRole === "MANAGEMENT") {
    return ["FACULTY", "GUEST_INSTRUCTOR", "STUDENT"];
  }
  return [];
}

/** Returns true when actorRole may mutate targetRoles (MANAGEMENT cannot touch elevated accounts). */
export function canMutatePerson(
  actorRole: Role,
  targetRoles: readonly Role[],
): boolean {
  if (actorRole === "ADMIN") {
    return true;
  }
  if (actorRole === "MANAGEMENT") {
    return !targetRoles.some((role) => ELEVATED_ROLES.has(role));
  }
  return false;
}

/** Returns true when role requires a student enrollment_number affiliation. */
export function requiresEnrollmentNumber(roles: readonly Role[]): boolean {
  return roles.includes("STUDENT");
}

/** Returns true when any role requires an employee_id affiliation. */
export function requiresEmployeeId(roles: readonly Role[]): boolean {
  return roles.includes("FACULTY") || roles.includes("GUEST_INSTRUCTOR");
}
