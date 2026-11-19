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

  it("renders top 3 tiers inline and places level >= 4 tiers in All tiers (N) dialog with Clear filters and Escape dismissal", () => {
    render(<FilterBarHarness />);

    expect(
      screen.getByRole("combobox", { name: "College" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "Branch" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "Specialization" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("combobox", { name: "Batch" }),
    ).not.toBeInTheDocument();

    const allTiersBtn = screen.getByRole("button", {
      name: /All tiers \(4\)/i,
    });
    fireEvent.click(allTiersBtn);

    const dialog = screen.getByRole("dialog", { name: /All tiers/i });
    const batchCombo = within(dialog).getByRole("combobox", { name: "Batch" });
    fireEvent.click(batchCombo);
    fireEvent.click(within(dialog).getByRole("option", { name: "2024" }));

    expect(screen.getByText("Batch: 2024")).toBeInTheDocument();
    expect(allTiersBtn).toHaveTextContent("1");

    fireEvent.click(
      within(dialog).getByRole("button", { name: "Clear filters" }),
    );
    expect(screen.queryByText("Batch: 2024")).not.toBeInTheDocument();

    fireEvent.keyDown(dialog, { key: "Escape" });
    fireEvent(dialog, new Event("cancel", { cancelable: true }));
    expect(
      screen.queryByRole("dialog", { name: /All tiers/i }),
    ).not.toBeInTheDocument();
  });
});
