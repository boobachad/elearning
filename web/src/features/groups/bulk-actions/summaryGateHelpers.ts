import type { RosterMember } from "@/api/client";

export type BulkActionMode =
  | "close-terms"
  | "map-subjects"
  | "assign-instructors"
  | "promote-cohorts"
  | "conclude-cohorts";

export interface ExcludedStudentChip {
  id: string;
  name: string;
  enrollment_number?: string | null;
}

export interface CohortRosterState {
  loading: boolean;
  error: string | null;
  members: RosterMember[];
}

export const TARGET_STATUS_BADGE_CLASSES: Record<
  "EXISTING" | "WILL_CREATE" | "INVALID",
  string
> = {
  EXISTING:
    "border-status-green-border bg-status-green-soft text-status-green-text",
  WILL_CREATE:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  INVALID: "border-status-red-border bg-status-red-soft text-status-red-text",
};

export function suggestNextTermValue(value: string): string {
  const trimmed = value.trim();
  const alphaNum = /^([A-Za-z_-]+?)(\d+)$/.exec(trimmed);
  if (alphaNum) {
    return `${alphaNum[1]}${Number(alphaNum[2]) + 1}`;
  }
  if (/^\d+$/.test(trimmed)) {
    return String(Number(trimmed) + 1);
  }
  return "";
}

export function formatCountNoun(
  count: number,
  singular: string,
  plural: string,
) {
  return `${count} ${count === 1 ? singular : plural}`;
}
