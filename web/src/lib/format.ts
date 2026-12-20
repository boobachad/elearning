/** Formats a byte count into human-readable B / KB / MB units. */
export function formatBytes(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  const kb = bytes / 1024;
  if (kb < 1024) {
    return `${kb.toFixed(1)} KB`;
  }
  const mb = kb / 1024;
  return `${mb.toFixed(1)} MB`;
}

/** Formats an MiB ceiling cleanly without floating-point noise for exact megabyte limits. */
export function formatUploadLimit(bytes: number): string {
  const mib = bytes / (1024 * 1024);
  if (Number.isInteger(mib) && mib >= 1) {
    return `${mib} MB`;
  }
  return formatBytes(bytes);
}

const englishPluralRules = new Intl.PluralRules("en");

/** Returns the singular or plural noun form for a numeric count using Intl.PluralRules. */
export function pluralize(
  count: number,
  singular: string,
  plural = `${singular}s`,
): string {
  return englishPluralRules.select(count) === "one" ? singular : plural;
}

const ROLE_LABELS: Record<string, string> = {
  ADMIN: "Admin",
  FACULTY: "Faculty",
  GUEST_INSTRUCTOR: "Guest Instructor",
  STUDENT: "Student",
};

const LIFECYCLE_LABELS: Record<string, string> = {
  ALL: "All",
  LIVE: "Live",
  ENDED: "Ended",
  LOCKED: "Locked",
  NOT_STARTED: "Not Started",
  OPEN: "Open",
  CLOSED: "Closed",
};

const GROUP_TYPE_LABELS: Record<string, string> = {
  ALL: "All",
  ACADEMIC: "Academic",
  SPECIAL: "Special",
};

const ACCOUNT_STATUS_LABELS: Record<string, string> = {
  ALL: "All",
  ACTIVE: "Active",
  DEACTIVATED: "Deactivated",
};

const AUDIT_OUTCOME_LABELS: Record<string, string> = {
  ALL: "All",
  SUCCESS: "Success",
  FAILURE: "Failure",
};

/** Fallback Title Case formatter for UPPER_SNAKE_CASE enums. */
export function formatEnumLabel(value: string): string {
  return value
    .toLowerCase()
    .split("_")
    .filter(Boolean)
    .map((part) => `${part.charAt(0).toUpperCase()}${part.slice(1)}`)
    .join(" ");
}

export function formatRole(role: string): string {
  return ROLE_LABELS[role] ?? formatEnumLabel(role);
}

export function formatLifecycleState(state: string): string {
  return LIFECYCLE_LABELS[state] ?? formatEnumLabel(state);
}

export function formatGroupType(groupType: string): string {
  return GROUP_TYPE_LABELS[groupType] ?? formatEnumLabel(groupType);
}

export function formatAccountStatus(status: string): string {
  return ACCOUNT_STATUS_LABELS[status] ?? formatEnumLabel(status);
}

export function formatAuditOutcome(outcome: string): string {
  return AUDIT_OUTCOME_LABELS[outcome] ?? formatEnumLabel(outcome);
}
