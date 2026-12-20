import {
  type AcademicGroup,
  apiClient,
  type GroupLifecycleFilter,
  toApiRequestError,
} from "../api/client";

export const NONE_TIER_VALUE = "__none__";
export const NONE_SUB_BATCH_VALUE = "__none__";
export const ACADEMIC_GROUPS_PAGE_SIZE = 200;
const ACADEMIC_GROUPS_BATCH_LIMIT = 500;

export interface FetchAcademicGroupsFilter {
  tier?: string[];
  lifecycle?: GroupLifecycleFilter;
  has_active_students?: boolean;
  q?: string;
}

export interface FormattedBasketLabel {
  leafLabel: string;
  upperPrefix: string;
  intakeValue: string | null;
}

/** Formats an AcademicGroup label into leaf tiers, distinguishing upper tiers, and intake pill value. */
export function formatBasketGroupLabel(
  group: AcademicGroup,
  intakeTierKey?: string,
): FormattedBasketLabel {
  const tiers = group.tiers ?? {};
  const rawIntake = intakeTierKey
    ? tiers[intakeTierKey]
    : (tiers.intake ??
      tiers.batch ??
      tiers.intake_year ??
      tiers.admission_year ??
      null);
  const intakeValue =
    typeof rawIntake === "string" && rawIntake.trim().length > 0
      ? rawIntake.trim()
      : null;

  const segments = group.label
    .split(" / ")
    .map((s) => s.trim())
    .filter(Boolean);
  let leafLabel = group.label;
  let upperPrefix = "";
  if (segments.length >= 5) {
    leafLabel = segments.slice(-2).join(" / ");
    const upperSegments = segments.slice(0, -2);
    const filteredUpper = intakeValue
      ? upperSegments.filter((seg, idx) => {
          if (seg !== intakeValue) {
            return true;
          }
          return upperSegments.indexOf(intakeValue) !== idx;
        })
      : upperSegments;
    upperPrefix = (
      filteredUpper.length > 0 ? filteredUpper : upperSegments
    ).join(" · ");
  } else if (segments.length >= 3) {
    leafLabel = segments.slice(-2).join(" / ");
    upperPrefix = segments.slice(0, -2).join(" / ");
  } else if (segments.length === 2) {
    const [first, second] = segments;
    if (first !== undefined && second !== undefined) {
      leafLabel = second;
      upperPrefix = first;
    }
  }

  return { leafLabel, upperPrefix, intakeValue };
}

/**
 * Fetches every page of matching AcademicGroups (`limit=500` per request) so
 * pickers and multi-page Selection Basket actions never truncate past 200/500.
 */
export async function fetchAllAcademicGroups(
  filter: FetchAcademicGroupsFilter,
  errorMessage: string,
  signal?: AbortSignal,
): Promise<AcademicGroup[]> {
  const byId = new Map<string, AcademicGroup>();
  let offset = 0;
  let fetchedCount = 0;

  while (true) {
    const res = await apiClient.GET("/api/v1/academic-groups", {
      params: {
        query: {
          ...(filter.tier && filter.tier.length > 0
            ? { tier: filter.tier }
            : {}),
          ...(filter.lifecycle && filter.lifecycle !== "ALL"
            ? { lifecycle: filter.lifecycle }
            : {}),
          ...(filter.has_active_students !== undefined
            ? { has_active_students: filter.has_active_students }
            : {}),
          ...(filter.q ? { q: filter.q } : {}),
          limit: ACADEMIC_GROUPS_BATCH_LIMIT,
          ...(offset > 0 ? { offset } : {}),
        },
      },
      ...(signal !== undefined ? { signal } : {}),
    });
    if (res.error || !res.data) {
      throw toApiRequestError(res.response.status, res.error, errorMessage);
    }

    const batch = res.data.items;
    for (const item of batch) {
      byId.set(item.id, item);
    }
    fetchedCount += batch.length;

    const totalCount = res.data.total_count ?? batch.length;
    if (
      batch.length === 0 ||
      fetchedCount >= totalCount ||
      byId.size >= totalCount
    ) {
      break;
    }
    offset += batch.length;
  }

  return Array.from(byId.values());
}
