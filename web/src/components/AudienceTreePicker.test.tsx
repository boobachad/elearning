import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import type {
  AcademicGroup,
  AcademicSubBatch,
  SessionAcademicAudienceInput,
  TeachingSessionSummary,
} from "@/api/client";
import {
  AudienceTreePicker,
  buildAudienceLiveConflicts,
} from "@/components/AudienceTreePicker";

function makeGroup(overrides: Partial<AcademicGroup> = {}): AcademicGroup {
  return {
    id: "grp-a",
    slug: "cs-2026-a",
    label: "CS 2026 · Section A",
    anchor_id: "AG-001",
    canonical_key: "btech|2026|a",
    lifecycle_state: "OPEN",
    closed_at: null,
    effective_from: "2026-01-01",
    effective_to: null,
    active_student_count: 40,
    unassigned_student_count: 0,
    tiers: { program: "BTech", year: "2026", section: "A" },
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

function makeSubBatch(
  overrides: Partial<AcademicSubBatch> = {},
): AcademicSubBatch {
  return {
    id: "sb-a1",
    academic_group_id: "grp-a",
    anchor_id: "SB-001",
    name: "Batch A1",
    active_student_count: 20,
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

function makeLiveSession(
  groups: TeachingSessionSummary["groups"],
  subjectCode = "CS101",
): TeachingSessionSummary {
  return {
    id: "sess-live-1",
    anchor_id: "TS-001",
    slug: "live-cs101",
    title: "Algorithms Live",
    group_type: "ACADEMIC",
    lifecycle_state: "LIVE",
    instructor_id: "inst-1",
    instructor_name: "Dr. Ada",
    subject_id: "subj-1",
    subject_code: subjectCode,
    subject_name: "Algorithms",
    started_at: "2026-12-21T09:00:00Z",
    ended_at: null,
    editable_until: null,
    groups,
    created_at: "2026-12-21T09:00:00Z",
    updated_at: "2026-12-21T09:00:00Z",
  };
}

function AudienceTreeHarness({
  groupA,
  subBatches,
  liveSession,
  onExpand,
}: {
  groupA: AcademicGroup;
  subBatches: readonly AcademicSubBatch[];
  liveSession?: TeachingSessionSummary | null;
  onExpand?: (group: AcademicGroup) => void;
}) {
  const [selected, setSelected] = useState<SessionAcademicAudienceInput[]>([]);
  const [searchQuery, setSearchQuery] = useState("");
  const visibleGroups = searchQuery.trim()
    ? [groupA].filter((g) =>
        g.label.toLowerCase().includes(searchQuery.trim().toLowerCase()),
      )
    : [groupA];
  return (
    <div>
      <AudienceTreePicker
        groups={visibleGroups}
        knownGroupsById={{ [groupA.id]: groupA }}
        subBatchesByGroup={{ [groupA.id]: subBatches }}
        loadingSubBatchesByGroup={{}}
        value={selected}
        onChange={setSelected}
        onExpandGroup={onExpand ?? (() => {})}
        searchQuery={searchQuery}
        onSearchQueryChange={setSearchQuery}
        liveSessions={liveSession ? [liveSession] : []}
      />
      <output data-testid="selected-json">{JSON.stringify(selected)}</output>
    </div>
  );
}

describe("AudienceTreePicker", () => {
  it("computes exact live-conflict algebra for whole cohort vs sub-batch live sessions", () => {
    const wholeLive = makeLiveSession(
      [
        {
          id: "grp-a",
          slug: "cs-a",
          anchor_id: "AG-001",
          name: "CS A",
          group_type: "ACADEMIC",
          sub_batch: null,
        },
      ],
      "CS101",
    );
    const partialLive = makeLiveSession(
      [
        {
          id: "grp-b",
          slug: "cs-b",
          anchor_id: "AG-002",
          name: "CS B",
          group_type: "ACADEMIC",
          sub_batch: { id: "sb-b1", name: "B1" },
        },
      ],
      "CS202",
    );

    const conflicts = buildAudienceLiveConflicts([wholeLive, partialLive]);
    expect(conflicts.wholeByGroup["grp-a"]).toBe("Live in CS101");
    expect(conflicts.bySubBatch["grp-a:sb-a1"]).toBe("Live in CS101");
    expect(conflicts.wholeByGroup["grp-b"]).toBe("Live in CS202");
    expect(conflicts.bySubBatch["grp-b:sb-b1"]).toBe("Live in CS202");
    expect(conflicts.bySubBatch["grp-b:sb-b2"]).toBeUndefined();
  });

  it("supports tri-state selection, keeps conflicting sub-batch aria-disabled while allowing sibling sub-batch, and surfaces unassigned warning", () => {
    const groupA = makeGroup({
      id: "grp-a",
      label: "CS 2026 · Section A",
      unassigned_student_count: 3,
    });
    const sbA1 = makeSubBatch({
      id: "sb-a1",
      academic_group_id: "grp-a",
      name: "Batch A1",
    });
    const sbA2 = makeSubBatch({
      id: "sb-a2",
      academic_group_id: "grp-a",
      name: "Batch A2",
    });

    const liveA1 = makeLiveSession(
      [
        {
          id: "grp-a",
          slug: "cs-2026-a",
          anchor_id: "AG-001",
          name: "CS 2026 · Section A",
          group_type: "ACADEMIC",
          sub_batch: { id: "sb-a1", name: "Batch A1" },
        },
      ],
      "CS101",
    );

    const onExpand = vi.fn();

    render(
      <AudienceTreeHarness
        groupA={groupA}
        subBatches={[sbA1, sbA2]}
        liveSession={liveA1}
        onExpand={onExpand}
      />,
    );

    // Unassigned student badge visible immediately on cohort row
    expect(screen.getByText(/Unassigned \(3\)/i)).toBeInTheDocument();

    // Whole cohort A is conflicted because A1 is live
    const parentCheckbox = screen.getByRole("checkbox", {
      name: /CS 2026 · Section A/i,
    });
    expect(parentCheckbox).toHaveAttribute("aria-disabled", "true");

    // Expand group A to see sub-batches
    fireEvent.click(
      screen.getByRole("button", { name: /Expand sub-batches for CS 2026/i }),
    );
    expect(onExpand).toHaveBeenCalledWith(groupA);

    const a1Checkbox = screen.getByRole("checkbox", { name: /Batch A1/i });
    const a2Checkbox = screen.getByRole("checkbox", { name: /Batch A2/i });

    expect(a1Checkbox).toHaveAttribute("aria-disabled", "true");
    expect(a2Checkbox).not.toHaveAttribute("aria-disabled", "true");

    // Clicking A1 does nothing; clicking A2 selects sub-batch A2
    fireEvent.click(a1Checkbox);
    expect(screen.getByTestId("selected-json")).toHaveTextContent("[]");

    fireEvent.click(a2Checkbox);
    expect(screen.getByTestId("selected-json")).toHaveTextContent(
      JSON.stringify([{ academic_group_id: "grp-a", sub_batch_id: "sb-a2" }]),
    );
    // Parent checkbox transitions to indeterminate (mixed) and top-of-panel unassigned warning appears
    expect(parentCheckbox).toHaveAttribute("aria-checked", "mixed");
    expect(screen.getByText(/3 unassigned students/i)).toBeInTheDocument();
  });

  it("preserves selection across search filtering and promotes sub-batches to Whole Class", () => {
    const groupA = makeGroup({
      id: "grp-a",
      label: "CS 2026 · Section A",
      unassigned_student_count: 0,
    });
    const sbA1 = makeSubBatch({
      id: "sb-a1",
      academic_group_id: "grp-a",
      name: "Batch A1",
    });
    const sbA2 = makeSubBatch({
      id: "sb-a2",
      academic_group_id: "grp-a",
      name: "Batch A2",
    });

    render(
      <AudienceTreeHarness
        groupA={groupA}
        subBatches={[sbA1, sbA2]}
        liveSession={null}
      />,
    );

    // Expand and select sub-batch A1
    fireEvent.click(
      screen.getByRole("button", { name: /Expand sub-batches for CS 2026/i }),
    );
    fireEvent.click(screen.getByRole("checkbox", { name: /Batch A1/i }));
    expect(screen.getByTestId("selected-json")).toHaveTextContent(
      JSON.stringify([{ academic_group_id: "grp-a", sub_batch_id: "sb-a1" }]),
    );

    // Search filtering with a non-matching query preserves the existing selection
    const searchInput = screen.getByLabelText(/Search open cohorts/i);
    fireEvent.change(searchInput, { target: { value: "NonExistent" } });
    expect(screen.getByTestId("selected-json")).toHaveTextContent(
      JSON.stringify([{ academic_group_id: "grp-a", sub_batch_id: "sb-a1" }]),
    );
    fireEvent.change(searchInput, { target: { value: "" } });

    // Clicking an indeterminate parent cohort checkbox clears sub-batches, then clicking again selects Whole Class
    const parentCheckbox = screen.getByRole("checkbox", {
      name: /CS 2026 · Section A/i,
    });
    expect(parentCheckbox).toHaveAttribute("aria-checked", "mixed");
    fireEvent.click(parentCheckbox);
    expect(screen.getByTestId("selected-json")).toHaveTextContent("[]");
    fireEvent.click(parentCheckbox);
    expect(screen.getByTestId("selected-json")).toHaveTextContent(
      JSON.stringify([{ academic_group_id: "grp-a", sub_batch_id: null }]),
    );
    expect(parentCheckbox).toHaveAttribute("aria-checked", "true");
  });

  it("renders fallbackGroupLabels for selected cohorts absent from filtered groups and marks conflicted labels not-allowed", () => {
    const groupA = makeGroup({
      id: "grp-a",
      label: "CS 2026 · Section A",
      unassigned_student_count: 0,
    });
    const wholeLive = makeLiveSession(
      [
        {
          id: "grp-a",
          slug: "cs-a",
          anchor_id: "AG-001",
          name: "CS A",
          group_type: "ACADEMIC",
          sub_batch: null,
        },
      ],
      "CS201",
    );

    render(
      <AudienceTreePicker
        groups={[groupA]}
        knownGroupsById={{}}
        fallbackGroupLabels={{ "grp-unmapped": "Legacy Unmapped Cohort" }}
        subBatchesByGroup={{}}
        loadingSubBatchesByGroup={{}}
        value={[{ academic_group_id: "grp-unmapped", sub_batch_id: null }]}
        onChange={() => {}}
        onExpandGroup={() => {}}
        searchQuery=""
        onSearchQueryChange={() => {}}
        liveSessions={[wholeLive]}
      />,
    );

    expect(screen.getByText("Legacy Unmapped Cohort")).toBeInTheDocument();
    expect(screen.queryByText("grp-unmapped")).not.toBeInTheDocument();
    const conflictLabel = screen
      .getByText("CS 2026 · Section A")
      .closest("label");
    expect(conflictLabel).toHaveClass("cursor-not-allowed");
  });
});
