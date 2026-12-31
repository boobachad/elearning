import { beforeEach, describe, expect, it } from "vitest";
import type { AcademicGroup } from "@/api/client";
import { useSelectionBasketStore } from "./useSelectionBasketStore";

function makeGroup(id: string, label: string): AcademicGroup {
  return {
    id,
    anchor_id: `ag-${id}`,
    slug: label.toLowerCase().replace(/\s+/g, "-"),
    label,
    canonical_key: `2026|CSE|${id}`,
    tiers: { year: "2026", branch: "CSE" },
    effective_from: "2026-01-01",
    effective_to: null,
    closed_at: null,
    lifecycle_state: "OPEN",
    active_student_count: 10,
    unassigned_student_count: 0,
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  };
}

describe("useSelectionBasketStore", () => {
  beforeEach(() => {
    sessionStorage.clear();
    useSelectionBasketStore.setState({ ownerPersonId: null, groupsById: {} });
  });

  it("clears staged groups when ownerPersonId switches (cross-account isolation)", () => {
    const g1 = makeGroup("g-1", "2026 CSE A");
    useSelectionBasketStore.getState().setOwner("p-1");
    useSelectionBasketStore.getState().toggleGroup(g1);
    expect(
      Object.keys(useSelectionBasketStore.getState().groupsById),
    ).toHaveLength(1);

    useSelectionBasketStore.getState().setOwner("p-2");
    expect(useSelectionBasketStore.getState().ownerPersonId).toBe("p-2");
    expect(useSelectionBasketStore.getState().groupsById).toEqual({});
  });
});
