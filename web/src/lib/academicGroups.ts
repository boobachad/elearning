import {
  type AcademicGroup,
  apiClient,
  type GroupLifecycleFilter,
  toApiRequestError,
} from "../api/client";

export const ACADEMIC_GROUPS_PAGE_SIZE = 200;
const ACADEMIC_GROUPS_BATCH_LIMIT = 500;

export interface FetchAcademicGroupsFilter {
  tier?: string[];
  lifecycle?: GroupLifecycleFilter;
  q?: string;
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
          tier: filter.tier && filter.tier.length > 0 ? filter.tier : undefined,
          lifecycle:
            filter.lifecycle && filter.lifecycle !== "ALL"
              ? filter.lifecycle
              : undefined,
          q: filter.q || undefined,
          limit: ACADEMIC_GROUPS_BATCH_LIMIT,
          offset: offset > 0 ? offset : undefined,
        },
      },
      signal,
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
