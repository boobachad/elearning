import "@testing-library/jest-dom/vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AcademicGroup, Subject } from "../api/client";
import {
  createSelectionBasketStore,
  SELECTION_BASKET_STORAGE_KEY,
  SelectionBasket,
  useSelectionBasketStore,
} from "./SelectionBasket";
import { SummaryGateModal } from "./SummaryGateModal";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const COLLEGE_A_OPEN: AcademicGroup = {
  id: "aaaa1111-1111-1111-1111-111111111111",
  anchor_id: "ag-a1",
  slug: "eng-cse-2024-ag-a1",
  label: "Engineering / CSE / 2024",
  canonical_key: "engineering|cse|2024",
  tiers: { college: "Engineering", branch: "CSE", batch: "2024" },
  effective_from: "2024-07-01",
  effective_to: null,
  lifecycle_state: "OPEN",
  created_at: "2024-07-01T00:00:00Z",
  updated_at: "2024-07-01T00:00:00Z",
};

const COLLEGE_A_CLOSED: AcademicGroup = {
  id: "aaaa2222-2222-2222-2222-222222222222",
  anchor_id: "ag-a2",
  slug: "eng-ece-2022-ag-a2",
  label: "Engineering / ECE / 2022",
  canonical_key: "engineering|ece|2022",
  tiers: { college: "Engineering", branch: "ECE", batch: "2022" },
  effective_from: "2022-07-01",
  effective_to: "2025-05-30",
  lifecycle_state: "CLOSED",
  created_at: "2022-07-01T00:00:00Z",
  updated_at: "2025-05-30T00:00:00Z",
};

const COLLEGE_A_NOT_STARTED: AcademicGroup = {
  id: "aaaa3333-3333-3333-3333-333333333333",
  anchor_id: "ag-a3",
  slug: "eng-mech-2027-ag-a3",
  label: "Engineering / Mech / 2027",
  canonical_key: "engineering|mech|2027",
  tiers: { college: "Engineering", branch: "Mech", batch: "2027" },
  effective_from: "2027-07-01",
  effective_to: null,
  lifecycle_state: "NOT_STARTED",
  created_at: "2026-07-01T00:00:00Z",
  updated_at: "2026-07-01T00:00:00Z",
};

const COLLEGE_B_OPEN: AcademicGroup = {
  id: "bbbb1111-1111-1111-1111-111111111111",
  anchor_id: "ag-b1",
  slug: "arts-hist-2025-ag-b1",
  label: "Arts / History / 2025",
  canonical_key: "arts|history|2025",
  tiers: { college: "Arts", branch: "History", batch: "2025" },
  effective_from: "2025-07-01",
  effective_to: null,
  lifecycle_state: "OPEN",
  created_at: "2025-07-01T00:00:00Z",
  updated_at: "2025-07-01T00:00:00Z",
};

function renderWithQuery(ui: React.ReactElement) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function StoreHarness() {
  const { store, items } = useSelectionBasketStore();
  return (
    <SelectionBasket
      items={items}
      onRemoveItem={(id) => store.remove(id)}
      onClearBasket={() => store.clear()}
      onBulkComplete={async () => {}}
    />
  );
}

function BasketPersistenceHarness() {
  const allGroups = [COLLEGE_A_OPEN, COLLEGE_B_OPEN];
  const [collegeFilter, setCollegeFilter] = useState<"Engineering" | "Arts">(
    "Engineering",
  );
  const [basketMap, setBasketMap] = useState<Map<string, AcademicGroup>>(
    () => new Map(),
  );

  const visible = allGroups.filter((g) => g.tiers.college === collegeFilter);

  const addGroup = (group: AcademicGroup) => {
    setBasketMap((prev) => {
      const next = new Map(prev);
      next.set(group.id, group);
      return next;
    });
  };

  const removeGroup = (groupId: string) => {
    setBasketMap((prev) => {
      const next = new Map(prev);
      next.delete(groupId);
      return next;
    });
  };

  return (
    <div>
      <button type="button" onClick={() => setCollegeFilter("Engineering")}>
        Filter College A
      </button>
      <button type="button" onClick={() => setCollegeFilter("Arts")}>
        Filter College B
      </button>

      {visible.map((g) => {
        const inBasket = basketMap.has(g.id);
        return (
          <div key={g.id}>
            <span>{g.label}</span>
            {inBasket ? (
              <span>In basket</span>
            ) : (
              <button type="button" onClick={() => addGroup(g)}>
                Add {g.anchor_id}
              </button>
            )}
          </div>
        );
      })}

      <SelectionBasket
        items={[...basketMap.values()]}
        onRemoveItem={removeGroup}
        onClearBasket={() => setBasketMap(new Map())}
        onBulkComplete={async () => {}}
      />
    </div>
  );
}

describe("SelectionBasket & SummaryGateModal", () => {
  it("persists staged groups across prefix switches and shows In basket indicator", () => {
    renderWithQuery(<BasketPersistenceHarness />);

    fireEvent.click(screen.getByRole("button", { name: "Add ag-a1" }));
    expect(screen.getByText("In basket")).toBeInTheDocument();

    // Switch query to College B: College A stays in basket with leaf-first two-line label!
    fireEvent.click(screen.getByRole("button", { name: "Filter College B" }));
    expect(screen.getByText("Arts / History / 2025")).toBeInTheDocument();
    const railAfterSwitch = screen.getByRole("complementary", {
      name: "Selection basket",
    });
    expect(railAfterSwitch).toHaveTextContent("CSE / 2024");
    expect(railAfterSwitch).toHaveTextContent("Engineering");
    expect(railAfterSwitch).toHaveTextContent("2024");

    // Add College B too
    fireEvent.click(screen.getByRole("button", { name: "Add ag-b1" }));
    const rail = screen.getByRole("complementary", {
      name: "Selection basket",
    });
    expect(rail).toHaveTextContent("CSE / 2024");
    expect(rail).toHaveTextContent("Engineering");
    expect(rail).toHaveTextContent("History / 2025");
    expect(rail).toHaveTextContent("Arts");
    expect(rail).toHaveTextContent("2025");
  });

  it("renders Summary Box gate with exact OPEN vs skipped counts and supports cancel vs confirm for bulk close", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-basket-1",
    );

    let bulkCloseCalls = 0;
    let capturedBody: Record<string, unknown> | null = null;
    let capturedCsrf: string | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname === "/api/v1/academic-groups/bulk-close" &&
        req.method === "POST"
      ) {
        bulkCloseCalls += 1;
        capturedCsrf = req.headers.get("X-CSRF-Token");
        capturedBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return jsonResponse({
          updated_count: 2,
          skipped_ids: [COLLEGE_A_CLOSED.id],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const onBulkComplete = vi.fn(async () => {});

    renderWithQuery(
      <SelectionBasket
        items={[COLLEGE_A_OPEN, COLLEGE_B_OPEN, COLLEGE_A_CLOSED]}
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={onBulkComplete}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Close terms" }));

    const dateInput = screen.getByLabelText("Close date (effective_to)");
    fireEvent.change(dateInput, { target: { value: "2026-06-01" } });

    expect(
      screen.getByText(
        "2 OPEN groups will close on 2026-06-01. 1 already CLOSED group will be skipped.",
      ),
    ).toBeInTheDocument();

    // Cancel must not trigger API call
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(bulkCloseCalls).toBe(0);

    // Reopen and confirm
    fireEvent.click(screen.getByRole("button", { name: "Close terms" }));
    fireEvent.change(screen.getByLabelText("Close date (effective_to)"), {
      target: { value: "2026-06-01" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Close 2 open groups" }),
    );

    await waitFor(() => {
      expect(bulkCloseCalls).toBe(1);
    });
    expect(capturedCsrf).toBe("csrf-basket-1");
    expect(capturedBody).toEqual({
      academic_group_ids: [
        COLLEGE_A_OPEN.id,
        COLLEGE_B_OPEN.id,
        COLLEGE_A_CLOSED.id,
      ],
      effective_to: "2026-06-01",
    });
    expect(onBulkComplete).toHaveBeenCalledTimes(1);
  });

  it("renders Summary Box gate for Map subjects and Assign guest instructors", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-basket-2",
    );

    const subjects: Subject[] = [
      {
        id: "sub-1",
        subject_code: "CS301",
        name: "Operating Systems",
        mapped_group_count: 0,
        academic_group_ids: [],
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
      {
        id: "sub-2",
        subject_code: "CS302",
        name: "Computer Networks",
        mapped_group_count: 0,
        academic_group_ids: [],
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ];

    const mapBodies: Record<string, Record<string, unknown>> = {};
    let mapCsrf: string | null = null;
    let assignBody: Record<string, unknown> | null = null;
    let assignCsrf: string | null = null;
    let capturedPeopleRole: string | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/subjects" && req.method === "GET") {
        return jsonResponse({ items: subjects });
      }
      if (
        (url.pathname === "/api/v1/subjects/sub-1/map-groups" ||
          url.pathname === "/api/v1/subjects/sub-2/map-groups") &&
        req.method === "POST"
      ) {
        mapCsrf = req.headers.get("X-CSRF-Token");
        mapBodies[url.pathname] = JSON.parse(
          await req.clone().text(),
        ) as Record<string, unknown>;
        return jsonResponse({
          subject_id: url.pathname.includes("sub-1") ? "sub-1" : "sub-2",
          mapped_count: 2,
          total_group_count: 2,
        });
      }
      if (url.pathname === "/api/v1/people" && req.method === "GET") {
        capturedPeopleRole = url.searchParams.get("role");
        return jsonResponse({
          items: [
            {
              id: "inst-1",
              name: "Dr. Guest Patel",
              email: "patel@inst.edu",
              phone: null,
              account_status: "ACTIVE",
              roles: ["GUEST_INSTRUCTOR"],
              enrollment_number: null,
              employee_id: "EMP-900",
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-assign-instructors" &&
        req.method === "POST"
      ) {
        assignCsrf = req.headers.get("X-CSRF-Token");
        assignBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return jsonResponse({ assigned_count: 2 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const onBulkComplete = vi.fn(async () => {});

    renderWithQuery(
      <SelectionBasket
        items={[COLLEGE_A_OPEN, COLLEGE_B_OPEN]}
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={onBulkComplete}
      />,
    );

    // Map subjects gate (multi-select)
    fireEvent.click(screen.getByRole("button", { name: "Map subjects" }));
    fireEvent.click(await screen.findByLabelText("CS301 — Operating Systems"));
    fireEvent.click(screen.getByLabelText("CS302 — Computer Networks"));
    expect(
      screen.getByText(
        "Map 2 subjects (CS301, CS302) to 2 selected academic groups. Existing mappings are kept idempotently.",
      ),
    ).toBeInTheDocument();
    fireEvent.click(
      screen.getByRole("button", { name: "Map 2 subjects to 2 groups" }),
    );

    await waitFor(() => {
      expect(mapBodies["/api/v1/subjects/sub-1/map-groups"]).toEqual({
        academic_group_ids: [COLLEGE_A_OPEN.id, COLLEGE_B_OPEN.id],
      });
      expect(mapBodies["/api/v1/subjects/sub-2/map-groups"]).toEqual({
        academic_group_ids: [COLLEGE_A_OPEN.id, COLLEGE_B_OPEN.id],
      });
    });
    expect(mapCsrf).toBe("csrf-basket-2");

    // Assign guest instructors gate (verifies ?role=GUEST_INSTRUCTOR pushdown)
    fireEvent.click(
      screen.getByRole("button", { name: "Assign guest instructors" }),
    );
    const guestCheckbox = await screen.findByLabelText(/Dr\. Guest Patel/i);
    expect(capturedPeopleRole).toBe("GUEST_INSTRUCTOR");
    fireEvent.click(guestCheckbox);
    expect(
      screen.getByText(
        "Assign 1 guest instructor to 2 selected academic groups.",
      ),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Assign to 2 groups" }));

    await waitFor(() => {
      expect(assignBody).toEqual({
        academic_group_ids: [COLLEGE_A_OPEN.id, COLLEGE_B_OPEN.id],
        instructor_ids: ["inst-1"],
      });
    });
    expect(assignCsrf).toBe("csrf-basket-2");
  });

  it("disables Close terms confirmation when only non-OPEN groups are staged and does not call bulk-close", async () => {
    let bulkCloseCalls = 0;
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname === "/api/v1/academic-groups/bulk-close" &&
        req.method === "POST"
      ) {
        bulkCloseCalls += 1;
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderWithQuery(
      <SelectionBasket
        items={[COLLEGE_A_CLOSED, COLLEGE_A_NOT_STARTED]}
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={async () => {}}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Close terms" }));

    const dialog = screen.getByRole("dialog");
    expect(dialog).toHaveAttribute("open");
    expect(
      within(dialog).getByText(/0 OPEN groups will close/i),
    ).toBeInTheDocument();
    expect(
      within(dialog).getByText(/1 already CLOSED group will be skipped/i),
    ).toBeInTheDocument();
    expect(
      within(dialog).getByText(/1 NOT_STARTED group will be skipped/i),
    ).toBeInTheDocument();

    const confirmButton = within(dialog).getByRole("button", {
      name: "Close 0 open groups",
    });
    expect(confirmButton).toBeDisabled();
    fireEvent.click(confirmButton);
    expect(bulkCloseCalls).toBe(0);
  });

  it("validates missing subject/instructor and keeps SummaryGateModal open with inline error on 400/403/409 API failures", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-basket-err",
    );

    const subjects: Subject[] = [
      {
        id: "sub-1",
        subject_code: "CS301",
        name: "Operating Systems",
        mapped_group_count: 0,
        academic_group_ids: [],
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ];

    const csrfByPath: Record<string, string | null> = {};

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/subjects" && req.method === "GET") {
        return jsonResponse({ items: subjects });
      }
      if (
        url.pathname === "/api/v1/subjects/sub-1/map-groups" &&
        req.method === "POST"
      ) {
        csrfByPath[url.pathname] = req.headers.get("X-CSRF-Token");
        return jsonResponse(
          {
            code: "CONFLICT",
            message: "Mapping conflict for closed term.",
          },
          409,
        );
      }
      if (url.pathname === "/api/v1/people" && req.method === "GET") {
        return jsonResponse({
          items: [
            {
              id: "inst-1",
              name: "Dr. Guest Patel",
              email: "patel@inst.edu",
              phone: null,
              account_status: "ACTIVE",
              roles: ["GUEST_INSTRUCTOR"],
              enrollment_number: null,
              employee_id: "EMP-900",
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-assign-instructors" &&
        req.method === "POST"
      ) {
        csrfByPath[url.pathname] = req.headers.get("X-CSRF-Token");
        return jsonResponse(
          {
            code: "FORBIDDEN",
            message: "Only management or admin may assign instructors.",
          },
          403,
        );
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-close" &&
        req.method === "POST"
      ) {
        csrfByPath[url.pathname] = req.headers.get("X-CSRF-Token");
        return jsonResponse(
          {
            code: "VALIDATION_ERROR",
            message: "effective_to cannot precede effective_from.",
          },
          400,
        );
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const onBulkComplete = vi.fn(async () => {});

    renderWithQuery(
      <SelectionBasket
        items={[COLLEGE_A_OPEN, COLLEGE_B_OPEN]}
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={onBulkComplete}
      />,
    );

    // Map subjects: missing subject validation + 409 API error
    fireEvent.click(screen.getByRole("button", { name: "Map subjects" }));
    let dialog = screen.getByRole("dialog");
    expect(dialog).toHaveAttribute("open");
    await within(dialog).findByLabelText("CS301 — Operating Systems");

    fireEvent.click(
      within(dialog).getByRole("button", { name: "Map subjects to 2 groups" }),
    );
    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Select at least one subject to map.",
    );
    expect(dialog).toHaveAttribute("open");

    fireEvent.click(within(dialog).getByLabelText("CS301 — Operating Systems"));
    fireEvent.click(
      within(dialog).getByRole("button", {
        name: "Map 1 subject to 2 groups",
      }),
    );

    await waitFor(() => {
      expect(within(dialog).getByRole("alert")).toHaveTextContent(
        "Mapping conflict for closed term.",
      );
    });
    expect(dialog).toHaveAttribute("open");
    expect(csrfByPath["/api/v1/subjects/sub-1/map-groups"]).toBe(
      "csrf-basket-err",
    );
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));

    // Assign guest instructors: missing instructor validation + 403 API error
    fireEvent.click(
      screen.getByRole("button", { name: "Assign guest instructors" }),
    );
    dialog = screen.getByRole("dialog");
    expect(dialog).toHaveAttribute("open");
    await within(dialog).findByLabelText(/Dr\. Guest Patel/i);

    fireEvent.click(
      within(dialog).getByRole("button", { name: "Assign to 2 groups" }),
    );
    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Select at least one guest instructor.",
    );
    expect(dialog).toHaveAttribute("open");

    fireEvent.click(within(dialog).getByLabelText(/Dr\. Guest Patel/i));
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Assign to 2 groups" }),
    );

    await waitFor(() => {
      expect(within(dialog).getByRole("alert")).toHaveTextContent(
        "Only management or admin may assign instructors.",
      );
    });
    expect(dialog).toHaveAttribute("open");
    expect(csrfByPath["/api/v1/academic-groups/bulk-assign-instructors"]).toBe(
      "csrf-basket-err",
    );
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));

    // Close terms: 400 API error stays inline inside open modal
    fireEvent.click(screen.getByRole("button", { name: "Close terms" }));
    dialog = screen.getByRole("dialog");
    expect(dialog).toHaveAttribute("open");
    fireEvent.change(
      within(dialog).getByLabelText("Close date (effective_to)"),
      { target: { value: "2024-01-01" } },
    );
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Close 2 open groups" }),
    );

    await waitFor(() => {
      expect(
        within(dialog).getByText("effective_to cannot precede effective_from."),
      ).toBeInTheDocument();
    });
    expect(dialog).toHaveAttribute("open");
    expect(csrfByPath["/api/v1/academic-groups/bulk-close"]).toBe(
      "csrf-basket-err",
    );
    expect(onBulkComplete).not.toHaveBeenCalled();
  });

  it("supports O(1) Set<string> membership, Shift+Click range selection, missing-anchor fallback, and sessionStorage persistence", () => {
    window.sessionStorage.removeItem(SELECTION_BASKET_STORAGE_KEY);
    const rows = [
      COLLEGE_A_OPEN,
      COLLEGE_A_CLOSED,
      COLLEGE_A_NOT_STARTED,
      COLLEGE_B_OPEN,
    ];
    const store = createSelectionBasketStore();

    // Single click sets anchor on row 0
    store.toggleRow(rows[0], rows, false);
    expect(store.isSelected(rows[0].id)).toBe(true);
    expect(store.isSelected(rows[2].id)).toBe(false);

    // Shift+Click on row 2 selects contiguous range 0..2
    store.toggleRow(rows[2], rows, true);
    expect(store.isSelected(rows[0].id)).toBe(true);
    expect(store.isSelected(rows[1].id)).toBe(true);
    expect(store.isSelected(rows[2].id)).toBe(true);
    expect(store.isSelected(rows[3].id)).toBe(false);

    // Persisted under newelearn_selection_basket as IDs only
    const raw = window.sessionStorage.getItem(SELECTION_BASKET_STORAGE_KEY);
    expect(raw).toBeTruthy();
    expect(JSON.parse(raw ?? "[]")).toEqual([
      rows[0].id,
      rows[1].id,
      rows[2].id,
    ]);

    // Filter changes so previous anchor (rows[2]) is no longer in visible rows -> Shift+Click degrades cleanly to single-row toggle
    const filteredRows = [COLLEGE_B_OPEN];
    store.toggleRow(COLLEGE_B_OPEN, filteredRows, true);
    expect(store.isSelected(COLLEGE_B_OPEN.id)).toBe(true);
    expect(store.getItems()).toHaveLength(4);
  });

  it("renders lifecycle summary strip, prefix grouping (> 8 items), and in-basket search (> 10 items)", () => {
    const manyItems: AcademicGroup[] = [
      ...Array.from({ length: 6 }, (_, idx) => ({
        ...COLLEGE_A_OPEN,
        id: `eng-open-${idx}`,
        anchor_id: `ag-e${idx}`,
        label: `Engineering / CSE / Sem ${idx + 1}`,
        lifecycle_state: (idx === 0
          ? "CLOSED"
          : "OPEN") as AcademicGroup["lifecycle_state"],
      })),
      ...Array.from({ length: 5 }, (_, idx) => ({
        ...COLLEGE_B_OPEN,
        id: `arts-open-${idx}`,
        anchor_id: `ag-a${idx}`,
        label: `Arts / History / Sem ${idx + 1}`,
        lifecycle_state: (idx === 0
          ? "NOT_STARTED"
          : "OPEN") as AcademicGroup["lifecycle_state"],
      })),
    ];

    renderWithQuery(
      <SelectionBasket
        items={manyItems}
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={async () => {}}
      />,
    );

    const rail = screen.getByRole("complementary", {
      name: "Selection basket",
    });

    // Lifecycle summary strip
    const summaryStrip = within(rail).getByLabelText("Lifecycle summary");
    expect(summaryStrip).toHaveTextContent("9 OPEN");
    expect(summaryStrip).toHaveTextContent("1 NOT_STARTED");
    expect(summaryStrip).toHaveTextContent("1 CLOSED");

    // Prefix grouping (> 8 items): 1 group header + 6 item upper prefixes = 7; Arts = 1 + 5 = 6
    expect(within(rail).getAllByText("Engineering")).toHaveLength(7);
    expect(within(rail).getAllByText("Arts")).toHaveLength(6);

    // In-basket search (> 10 items)
    const searchInput = within(rail).getByRole("searchbox", {
      name: "Filter staged cohorts",
    });
    fireEvent.change(searchInput, { target: { value: "ag-a2" } });
    expect(within(rail).getByText("History / Sem 3")).toBeInTheDocument();
    expect(within(rail).queryByText("CSE / Sem 1")).not.toBeInTheDocument();
  });

  it("migrates legacy full-object sessionStorage to IDs and hydrates fresh groups via /academic-groups/resolve", async () => {
    window.sessionStorage.setItem(
      SELECTION_BASKET_STORAGE_KEY,
      JSON.stringify([COLLEGE_A_OPEN, COLLEGE_B_OPEN]),
    );

    let resolveCalledWith: string[] | null = null;
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname === "/api/v1/academic-groups/resolve" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text()) as {
          academic_group_ids: string[];
        };
        resolveCalledWith = body.academic_group_ids;
        return jsonResponse({
          items: [
            {
              ...COLLEGE_A_OPEN,
              lifecycle_state: "CLOSED",
              effective_to: "2026-01-01",
            },
          ],
          missing_ids: [COLLEGE_B_OPEN.id],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderWithQuery(<StoreHarness />);

    await waitFor(() => {
      expect(resolveCalledWith).toEqual([COLLEGE_A_OPEN.id, COLLEGE_B_OPEN.id]);
    });

    // Migrated sessionStorage to IDs only and pruned missing_ids
    await waitFor(() => {
      expect(
        JSON.parse(
          window.sessionStorage.getItem(SELECTION_BASKET_STORAGE_KEY) ?? "[]",
        ),
      ).toEqual([COLLEGE_A_OPEN.id]);
    });

    const rail = screen.getByRole("complementary", {
      name: "Selection basket",
    });
    await waitFor(() => {
      expect(within(rail).getByText("CLOSED")).toBeInTheDocument();
    });
    expect(within(rail).queryByText("History / 2025")).not.toBeInTheDocument();
  });

  it("refreshes stale lifecycle state and prunes missing_ids before SummaryGateModal executes, and blocks empty submission", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname === "/api/v1/academic-groups/resolve" &&
        req.method === "POST"
      ) {
        return jsonResponse({
          items: [
            {
              ...COLLEGE_A_OPEN,
              lifecycle_state: "CLOSED",
              effective_to: "2026-02-01",
            },
          ],
          missing_ids: [COLLEGE_B_OPEN.id],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const onRemoveItem = vi.fn();

    renderWithQuery(
      <SelectionBasket
        items={[COLLEGE_A_OPEN, COLLEGE_B_OPEN]}
        onRemoveItem={onRemoveItem}
        onClearBasket={() => {}}
        onBulkComplete={async () => {}}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Close terms" }));
    const dialog = screen.getByRole("dialog");

    await waitFor(() => {
      expect(onRemoveItem).toHaveBeenCalledWith(COLLEGE_B_OPEN.id);
    });
    await waitFor(() => {
      expect(
        within(dialog).getByText(/0 OPEN groups will close/i),
      ).toBeInTheDocument();
    });
    expect(
      within(dialog).getByRole("button", { name: "Close 0 open groups" }),
    ).toBeDisabled();

    // Empty basket blocks SummaryGateModal submission directly
    cleanup();
    renderWithQuery(
      <SummaryGateModal
        mode="map-subjects"
        items={[]}
        onClose={() => {}}
        onSuccess={async () => {}}
      />,
    );
    const emptyDialog = screen.getByRole("dialog");
    expect(
      within(emptyDialog).getByRole("button", {
        name: "Map subjects to 0 groups",
      }),
    ).toBeDisabled();
  });
});
