import "@testing-library/jest-dom/vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  type AcademicHierarchyLevel,
  type GroupLifecycleFilter,
  NONE_TIER_VALUE,
  type TierLevelOptions,
} from "../api/client";
import {
  PrefixFilterBar,
  reconcileCompatibleTiers,
  type TierSelectionMap,
} from "./PrefixFilterBar";

const LEVELS: AcademicHierarchyLevel[] = [
  {
    id: "lvl-1",
    position: 1,
    key: "college",
    label: "College",
    is_required: true,
    created_at: "2026-01-01T00:00:00Z",
  },
  {
    id: "lvl-2",
    position: 2,
    key: "branch",
    label: "Branch",
    is_required: true,
    created_at: "2026-01-01T00:00:00Z",
  },
  {
    id: "lvl-3",
    position: 3,
    key: "specialization",
    label: "Specialization",
    is_required: false,
    created_at: "2026-01-01T00:00:00Z",
  },
  {
    id: "lvl-4",
    position: 4,
    key: "batch",
    label: "Batch",
    is_required: true,
    created_at: "2026-01-01T00:00:00Z",
  },
];

const OPTIONS_ENGINEERING: TierLevelOptions[] = [
  {
    key: "college",
    label: "College",
    position: 1,
    is_required: true,
    has_none: false,
    values: ["Engineering", "Arts"],
  },
  {
    key: "branch",
    label: "Branch",
    position: 2,
    is_required: true,
    has_none: false,
    values: ["CSE", "ECE"],
  },
  {
    key: "specialization",
    label: "Specialization",
    position: 3,
    is_required: false,
    has_none: true,
    values: ["AI", "Systems"],
  },
  {
    key: "batch",
    label: "Batch",
    position: 4,
    is_required: true,
    has_none: false,
    values: ["2024", "2025"],
  },
];

const OPTIONS_ARTS: TierLevelOptions[] = [
  {
    key: "college",
    label: "College",
    position: 1,
    is_required: true,
    has_none: false,
    values: ["Engineering", "Arts"],
  },
  {
    key: "branch",
    label: "Branch",
    position: 2,
    is_required: true,
    has_none: false,
    values: ["History", "Literature"],
  },
  {
    key: "specialization",
    label: "Specialization",
    position: 3,
    is_required: false,
    has_none: true,
    values: ["Modern"],
  },
  {
    key: "batch",
    label: "Batch",
    position: 4,
    is_required: true,
    has_none: false,
    values: ["2024"],
  },
];

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function FilterBarHarness() {
  const [selectedTiers, setSelectedTiers] = useState<TierSelectionMap>({});
  const [lifecycle, setLifecycle] = useState<GroupLifecycleFilter>("ALL");
  const [searchQuery, setSearchQuery] = useState("");
  return (
    <PrefixFilterBar
      levels={LEVELS}
      tierOptions={OPTIONS_ENGINEERING}
      selectedTiers={selectedTiers}
      onTierChange={(next) => setSelectedTiers(next)}
      lifecycle={lifecycle}
      onLifecycleChange={setLifecycle}
      searchQuery={searchQuery}
      onSearchQueryChange={setSearchQuery}
      totalResults={2}
    />
  );
}

function FiveLevelHarness({
  levels,
  tierOptions,
}: {
  levels: AcademicHierarchyLevel[];
  tierOptions: TierLevelOptions[];
}) {
  const [selectedTiers, setSelectedTiers] = useState<TierSelectionMap>({});
  const [lifecycle, setLifecycle] = useState<GroupLifecycleFilter>("OPEN");
  const [searchQuery, setSearchQuery] = useState("");
  return (
    <PrefixFilterBar
      levels={levels}
      tierOptions={tierOptions}
      selectedTiers={selectedTiers}
      onTierChange={(next) => setSelectedTiers(next)}
      lifecycle={lifecycle}
      onLifecycleChange={setLifecycle}
      searchQuery={searchQuery}
      onSearchQueryChange={setSearchQuery}
      totalResults={2}
    />
  );
}

describe("PrefixFilterBar & Combobox", () => {
  it("supports keyboard ArrowDown/Enter selection, optional (None) vs Any, and dismissible filter chips", () => {
    render(<FilterBarHarness />);

    const branchInput = screen.getByRole("combobox", { name: "Branch" });
    fireEvent.focus(branchInput);
    fireEvent.keyDown(branchInput, { key: "ArrowDown" }); // Any
    fireEvent.keyDown(branchInput, { key: "ArrowDown" }); // CSE
    fireEvent.keyDown(branchInput, { key: "Enter" });

    expect(branchInput).toHaveValue("CSE");
    expect(screen.getByText("Branch: CSE")).toBeInTheDocument();

    const specInput = screen.getByRole("combobox", { name: "Specialization" });
    fireEvent.click(specInput);
    fireEvent.click(screen.getByRole("option", { name: "(None)" }));

    expect(specInput).toHaveValue("(None)");
    expect(screen.getByText("Specialization: (None)")).toBeInTheDocument();

    // Dismiss Branch chip while keeping Specialization: (None)
    fireEvent.click(screen.getByRole("button", { name: "Remove Branch: CSE" }));
    expect(screen.queryByText("Branch: CSE")).not.toBeInTheDocument();
    expect(branchInput).toHaveValue("");
    expect(screen.getByText("Specialization: (None)")).toBeInTheDocument();

    // Selecting Any resets optional tier back to unset
    fireEvent.click(specInput);
    fireEvent.click(screen.getByRole("option", { name: "Any" }));
    expect(
      screen.queryByText("Specialization: (None)"),
    ).not.toBeInTheDocument();
    expect(specInput).toHaveValue("");
  });

  it("preserves compatible lower-tier selections and clears incompatible ones on upper-tier change", () => {
    const { nextTiers, clearedLabels } = reconcileCompatibleTiers(
      LEVELS,
      OPTIONS_ARTS,
      {
        college: "Arts",
        branch: "CSE",
        specialization: NONE_TIER_VALUE,
        batch: "2024",
      },
      1,
    );

    expect(nextTiers).toEqual({
      college: "Arts",
      specialization: NONE_TIER_VALUE,
      batch: "2024",
    });
    expect(clearedLabels).toEqual(["Branch"]);
  });

  it("offers one-click tier relax and Clear all filters on zero results", () => {
    const onTierChange = vi.fn();
    const onLifecycleChange = vi.fn();
    const onSearchQueryChange = vi.fn();

    render(
      <PrefixFilterBar
        levels={LEVELS}
        tierOptions={OPTIONS_ENGINEERING}
        selectedTiers={{
          college: "Engineering",
          branch: "CSE",
          batch: "2024",
        }}
        onTierChange={onTierChange}
        lifecycle="CLOSED"
        onLifecycleChange={onLifecycleChange}
        searchQuery="evening"
        onSearchQueryChange={onSearchQueryChange}
        totalResults={0}
      />,
    );

    expect(
      screen.getByText("No academic groups match the current filters."),
    ).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", { name: "Remove Batch filter" }),
    );
    expect(onTierChange).toHaveBeenCalledWith(
      { college: "Engineering", branch: "CSE" },
      "batch",
    );

    fireEvent.click(screen.getByRole("button", { name: "Clear all filters" }));
    expect(onTierChange).toHaveBeenCalledWith({});
    expect(onLifecycleChange).toHaveBeenCalledWith("ALL");
    expect(onSearchQueryChange).toHaveBeenCalledWith("");
  });

  it("renders top 4 tiers inline on desktop and places level >= 5 tiers in All tiers (N) dialog with Clear filters and Escape dismissal", () => {
    const fiveLevels: AcademicHierarchyLevel[] = [
      ...LEVELS,
      {
        id: "lvl-5",
        position: 5,
        key: "division",
        label: "Division",
        is_required: false,
        created_at: "2026-01-01T00:00:00Z",
      },
    ];
    const fiveOptions: TierLevelOptions[] = [
      ...OPTIONS_ENGINEERING,
      {
        key: "division",
        label: "Division",
        position: 5,
        is_required: false,
        has_none: true,
        values: ["A", "B"],
      },
    ];

    render(<FiveLevelHarness levels={fiveLevels} tierOptions={fiveOptions} />);

    expect(
      screen.getByRole("combobox", { name: "College" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "Branch" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "Specialization" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Batch" })).toBeInTheDocument();
    expect(
      screen.queryByRole("combobox", { name: "Division" }),
    ).not.toBeInTheDocument();

    expect(
      screen.getByRole("button", { name: /Filters \(/i }),
    ).toBeInTheDocument();

    const allTiersBtn = screen.getByRole("button", {
      name: /All tiers \(5\)/i,
    });
    fireEvent.click(allTiersBtn);

    const dialog = screen.getByRole("dialog", { name: /All tiers/i });
    const divisionCombo = within(dialog).getByRole("combobox", {
      name: "Division",
    });
    fireEvent.click(divisionCombo);
    fireEvent.click(within(dialog).getByRole("option", { name: "A" }));

    expect(screen.getByText("Division: A")).toBeInTheDocument();
    expect(allTiersBtn).toHaveTextContent("1");

    fireEvent.click(
      within(dialog).getByRole("button", { name: "Clear filters" }),
    );
    expect(screen.queryByText("Division: A")).not.toBeInTheDocument();

    fireEvent.keyDown(dialog, { key: "Escape" });
    fireEvent(dialog, new Event("cancel", { cancelable: true }));
    expect(
      screen.queryByRole("dialog", { name: /All tiers/i }),
    ).not.toBeInTheDocument();
  });

  it("renders live facet counts in ComboboxOption.hint and auto-collapses empty optional tiers in ragged slices", () => {
    const raggedOptions: TierLevelOptions[] = [
      {
        key: "college",
        label: "College",
        position: 1,
        is_required: true,
        has_none: false,
        none_count: 0,
        values: ["BCA"],
        value_counts: { BCA: 6 },
      },
      {
        key: "branch",
        label: "Branch",
        position: 2,
        is_required: true,
        has_none: false,
        none_count: 0,
        values: ["CS"],
        value_counts: { CS: 6 },
      },
      {
        key: "specialization",
        label: "Specialization",
        position: 3,
        is_required: false,
        has_none: false,
        none_count: 0,
        values: [],
        value_counts: {},
      },
      {
        key: "batch",
        label: "Batch",
        position: 4,
        is_required: true,
        has_none: false,
        none_count: 0,
        values: ["2025"],
        value_counts: { "2025": 6 },
      },
    ];

    render(
      <PrefixFilterBar
        levels={LEVELS}
        tierOptions={raggedOptions}
        selectedTiers={{ college: "BCA" }}
        onTierChange={vi.fn()}
        lifecycle="OPEN"
        onLifecycleChange={vi.fn()}
        searchQuery=""
        onSearchQueryChange={vi.fn()}
        totalResults={6}
      />,
    );

    const collegeInput = screen.getByRole("combobox", { name: "College" });
    fireEvent.click(collegeInput);
    const bcaOption = screen.getByRole("option", { name: "BCA" });
    expect(bcaOption).toHaveTextContent("6");

    expect(
      screen.queryByRole("combobox", { name: "Specialization" }),
    ).not.toBeInTheDocument();
    const toggleBtn = screen.getByRole("button", {
      name: /Unused for this selection \(1\)/i,
    });
    fireEvent.click(toggleBtn);
    expect(
      screen.getByRole("combobox", { name: "Specialization" }),
    ).toBeInTheDocument();
  });

  it("collapses combobox grid for read-only roles with <= 8 unfiltered cohorts, never for management, and supports compact + action slot", () => {
    const { rerender } = render(
      <PrefixFilterBar
        levels={LEVELS}
        tierOptions={OPTIONS_ENGINEERING}
        selectedTiers={{}}
        onTierChange={vi.fn()}
        lifecycle="OPEN"
        onLifecycleChange={vi.fn()}
        searchQuery=""
        onSearchQueryChange={vi.fn()}
        totalResults={5}
        canManage={false}
        roleAdaptive={true}
        unfilteredTotalCount={5}
      />,
    );

    expect(
      screen.queryByRole("combobox", { name: "College" }),
    ).not.toBeInTheDocument();

    rerender(
      <PrefixFilterBar
        levels={LEVELS}
        tierOptions={OPTIONS_ENGINEERING}
        selectedTiers={{ college: "Engineering" }}
        onTierChange={vi.fn()}
        lifecycle="OPEN"
        onLifecycleChange={vi.fn()}
        searchQuery=""
        onSearchQueryChange={vi.fn()}
        totalResults={2}
        canManage={true}
        roleAdaptive={true}
        unfilteredTotalCount={2}
        actions={<button type="button">Import into this prefix</button>}
      />,
    );

    expect(
      screen.getByRole("combobox", { name: "College" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Import into this prefix" }),
    ).toBeEnabled();

    rerender(
      <PrefixFilterBar
        levels={LEVELS}
        tierOptions={OPTIONS_ENGINEERING}
        selectedTiers={{}}
        onTierChange={vi.fn()}
        lifecycle="OPEN"
        onLifecycleChange={vi.fn()}
        searchQuery=""
        onSearchQueryChange={vi.fn()}
        totalResults={2}
        compact={true}
        actions={<button type="button">Import into this prefix</button>}
      />,
    );

    expect(
      screen.getByRole("combobox", { name: "College" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Import into this prefix" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("group", { name: "Lifecycle" }),
    ).not.toBeInTheDocument();
  });
});
