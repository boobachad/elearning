import type { Role, SessionLifecycleState } from "../api/client";

export const MIN_PASSWORD_LENGTH = 12;

const ALL_ROLES: readonly Role[] = [
  "ADMIN",
  "MANAGEMENT",
  "FACULTY",
  "GUEST_INSTRUCTOR",
  "STUDENT",
];

const ELEVATED_ROLES: ReadonlySet<Role> = new Set(["ADMIN", "MANAGEMENT"]);

function assertNeverRole(role: never): never {
  throw new Error(`Unhandled role: ${String(role)}`);
}

/** Returns true when activeRole grants people governance access (/people). */
export function canManagePeople(activeRole: Role): boolean {
  return ELEVATED_ROLES.has(activeRole);
}

/** Returns true when activeRole grants academic hierarchy, group, subject, and placement management. */
export function canManageAcademic(activeRole: Role): boolean {
  return ELEVATED_ROLES.has(activeRole);
}

/** Returns true when activeRole can start a teaching session. */
export function canStartSession(activeRole: Role): boolean {
  switch (activeRole) {
    case "ADMIN":
    case "MANAGEMENT":
    case "FACULTY":
    case "GUEST_INSTRUCTOR":
      return true;
    case "STUDENT":
      return false;
    default:
      return assertNeverRole(activeRole);
  }
}

/** Returns true when activeRole can inspect all teaching sessions regardless of instructor. */
export function canInspectAllSessions(activeRole: Role): boolean {
  return ELEVATED_ROLES.has(activeRole);
}

/** Returns true when viewer may open and read session content (enforces No Peeping on peer instructor timelines). */
export function canViewSessionContent(
  activeRole: Role,
  instructorId: string,
  viewerId: string,
): boolean {
  switch (activeRole) {
    case "ADMIN":
    case "MANAGEMENT":
    case "STUDENT":
      return true;
    case "FACULTY":
    case "GUEST_INSTRUCTOR":
      return instructorId === viewerId;
    default:
      return assertNeverRole(activeRole);
  }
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
  switch (activeRole) {
    case "ADMIN":
    case "MANAGEMENT":
      return true;
    case "FACULTY":
    case "GUEST_INSTRUCTOR":
      return instructorId === viewerId;
    case "STUDENT":
      return false;
    default:
      return assertNeverRole(activeRole);
  }
}

/** Returns true when activeRole can browse the global Subjects directory (/subjects). */
export function canViewSubjects(activeRole: Role): boolean {
  switch (activeRole) {
    case "ADMIN":
    case "MANAGEMENT":
    case "FACULTY":
    case "STUDENT":
      return true;
    case "GUEST_INSTRUCTOR":
      return false;
    default:
      return assertNeverRole(activeRole);
  }
}

/** Returns true when activeRole can unlink Google SSO identities. */
export function canUnlinkGoogle(activeRole: Role): boolean {
  return activeRole === "ADMIN";
}

/** Returns true when activeRole grants read access to append-only audit logs (/audit-logs). */
export function canReadAuditLogs(activeRole: Role): boolean {
  return ELEVATED_ROLES.has(activeRole);
}

/** Returns roles that actorRole is permitted to assign or revoke under vertical hierarchy. */
export function assignableRolesForActor(actorRole: Role): Role[] {
  switch (actorRole) {
    case "ADMIN":
      return [...ALL_ROLES];
    case "MANAGEMENT":
      return ["FACULTY", "GUEST_INSTRUCTOR", "STUDENT"];
    case "FACULTY":
    case "GUEST_INSTRUCTOR":
    case "STUDENT":
      return [];
    default:
      return assertNeverRole(actorRole);
  }
}

/** Returns true when actorRole may mutate targetRoles (MANAGEMENT cannot touch elevated accounts). */
export function canMutatePerson(
  actorRole: Role,
  targetRoles: readonly Role[],
): boolean {
  switch (actorRole) {
    case "ADMIN":
      return true;
    case "MANAGEMENT":
      return !targetRoles.some((role) => ELEVATED_ROLES.has(role));
    case "FACULTY":
    case "GUEST_INSTRUCTOR":
    case "STUDENT":
      return false;
    default:
      return assertNeverRole(actorRole);
  }
}

/** Returns true when role requires a student enrollment_number affiliation. */
export function requiresEnrollmentNumber(roles: readonly Role[]): boolean {
  return roles.includes("STUDENT");
}

/** Returns true when any role requires an employee_id affiliation. */
export function requiresEmployeeId(roles: readonly Role[]): boolean {
  return roles.includes("FACULTY") || roles.includes("GUEST_INSTRUCTOR");
}
