import type { Role } from "../api/client";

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
