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

const WORKSPACE_SUMMARY = {
  hierarchy_configured: true,
  business_today: "2026-03-15",
  academic_group_count: 4,
  special_group_count: 1,
  session_count: 2,
  subject_count: 3,
  person_count: 10,
};

const COLLEGE_A_OPEN: AcademicGroup = {
  id: "aaaa1111-1111-1111-1111-111111111111",
  anchor_id: "ag-a1",
  slug: "eng-cse-2024-ag-a1",
  label: "Engineering / CSE / 2024",
  canonical_key: "engineering|cse|2024",
  tiers: { college: "Engineering", branch: "CSE", batch: "2024" },
  effective_from: "2024-07-01",
  effective_to: null,
  closed_at: null,
  active_student_count: 0,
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
  closed_at: null,
  active_student_count: 0,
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
  closed_at: null,
  active_student_count: 0,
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
  closed_at: null,
  active_student_count: 0,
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
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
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

    // Defaults to Close now (immediate) with optional effective_to blank
    expect(screen.getByRole("radio", { name: /Close now/i })).toBeChecked();
    expect(
      screen.getByText(
        "2 OPEN groups will close immediately. 1 already CLOSED group will be skipped.",
      ),
    ).toBeInTheDocument();

    // Cancel must not trigger API call
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(bulkCloseCalls).toBe(0);

    // Reopen, switch to Schedule future close, and confirm
    fireEvent.click(screen.getByRole("button", { name: "Close terms" }));
    fireEvent.click(
      screen.getByRole("radio", { name: /Schedule future close/i }),
    );
    const dateInput = screen.getByLabelText("Close date (effective_to)");
    fireEvent.change(dateInput, { target: { value: "2026-06-01" } });

    expect(
      screen.getByText(
        "2 OPEN groups will close on 2026-06-01. 1 already CLOSED group will be skipped.",
      ),
    ).toBeInTheDocument();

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
      close_now: false,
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

    let mapBody: Record<string, unknown> | null = null;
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
        url.pathname === "/api/v1/academic-groups/bulk-map-subjects" &&
        req.method === "POST"
      ) {
        mapCsrf = req.headers.get("X-CSRF-Token");
        mapBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return jsonResponse({
          newly_mapped_count: 4,
          total_pairs: 4,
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
      expect(mapBody).toEqual({
        subject_ids: ["sub-1", "sub-2"],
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
        url.pathname === "/api/v1/academic-groups/bulk-map-subjects" &&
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
    expect(csrfByPath["/api/v1/academic-groups/bulk-map-subjects"]).toBe(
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

  it("hydrates ID-only sessionStorage entries via /academic-groups/resolve, prunes missing_ids, and ignores non-string entries", async () => {
    window.sessionStorage.setItem(
      SELECTION_BASKET_STORAGE_KEY,
      JSON.stringify([COLLEGE_A_OPEN, COLLEGE_A_OPEN.id, COLLEGE_B_OPEN.id]),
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
              closed_at: "2026-01-01T00:00:00Z",
              effective_to: "2026-01-01",
              active_student_count: 4,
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

  it("supports promote-cohorts with auto-suggested TERM map, auto-create gate, lazy roster exclusion, and Stage new target cohorts CTA", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-promote-1",
    );

    const sourceCohort: AcademicGroup = {
      id: "11111111-1111-1111-1111-111111111111",
      anchor_id: "ag-s1",
      slug: "eng-cse-2026-s1-ag-s1",
      label: "Engineering / CSE / 2026 / S1",
      canonical_key: "batch:2026|branch:cse|college:engineering|semester:s1",
      tiers: {
        college: "Engineering",
        branch: "CSE",
        batch: "2026",
        semester: "S1",
      },
      effective_from: "2026-07-01",
      effective_to: null,
      closed_at: null,
      active_student_count: 0,
      lifecycle_state: "OPEN",
      created_at: "2026-07-01T00:00:00Z",
      updated_at: "2026-07-01T00:00:00Z",
    };

    const targetCohort: AcademicGroup = {
      id: "22222222-2222-2222-2222-222222222222",
      anchor_id: "ag-s2",
      slug: "eng-cse-2026-s2-ag-s2",
      label: "Engineering / CSE / 2026 / S2",
      canonical_key: "batch:2026|branch:cse|college:engineering|semester:s2",
      tiers: {
        college: "Engineering",
        branch: "CSE",
        batch: "2026",
        semester: "S2",
      },
      effective_from: "2027-01-01",
      effective_to: null,
      closed_at: null,
      active_student_count: 0,
      lifecycle_state: "OPEN",
      created_at: "2027-01-01T00:00:00Z",
      updated_at: "2027-01-01T00:00:00Z",
    };

    const previewBodies: Array<Record<string, unknown>> = [];
    let executeBody: Record<string, unknown> | null = null;
    let studentSearchQuery: string | null = null;
    let studentSearchRole: string | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname === "/api/v1/academic-hierarchy" &&
        req.method === "GET"
      ) {
        return jsonResponse({
          locked: false,
          levels: [
            {
              key: "college",
              label: "College",
              position: 1,
              is_required: true,
              tier_role: "STRUCTURAL",
              in_use_count: 1,
            },
            {
              key: "branch",
              label: "Branch",
              position: 2,
              is_required: false,
              tier_role: "STRUCTURAL",
              in_use_count: 1,
            },
            {
              key: "batch",
              label: "Batch",
              position: 3,
              is_required: true,
              tier_role: "INTAKE",
              in_use_count: 1,
            },
            {
              key: "semester",
              label: "Semester",
              position: 4,
              is_required: false,
              tier_role: "TERM",
              in_use_count: 1,
            },
          ],
        });
      }
      if (
        url.pathname ===
          `/api/v1/academic-groups/${sourceCohort.slug}/roster` &&
        req.method === "GET"
      ) {
        return jsonResponse({
          academic_group: sourceCohort,
          members: [
            {
              membership_id: "mem-1",
              student_id: "stu-1",
              name: "Asha Rao",
              email: "asha@inst.edu",
              enrollment_number: "ENR-001",
              started_at: "2026-07-01T00:00:00Z",
              ended_at: null,
              is_active: true,
            },
            {
              membership_id: "mem-2",
              student_id: "stu-2",
              name: "Vikram Sen",
              email: "vikram@inst.edu",
              enrollment_number: "ENR-002",
              started_at: "2026-07-01T00:00:00Z",
              ended_at: null,
              is_active: true,
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/people" && req.method === "GET") {
        studentSearchQuery = url.searchParams.get("q");
        studentSearchRole = url.searchParams.get("role");
        return jsonResponse({
          items: [
            {
              id: "stu-3",
              name: "Detained Student",
              email: "detained@inst.edu",
              phone: null,
              account_status: "ACTIVE",
              roles: ["STUDENT"],
              enrollment_number: "ENR-003",
              employee_id: null,
              created_at: "2026-07-01T00:00:00Z",
            },
          ],
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-promote/preview" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        previewBodies.push(body);
        const excluded =
          (body.excluded_student_ids as string[] | undefined) ?? [];
        return jsonResponse({
          cohorts: [
            {
              source_group: sourceCohort,
              target_canonical_key: targetCohort.canonical_key,
              target_label: targetCohort.label,
              target_status: "WILL_CREATE",
              active_student_count: 2,
              eligible_count: Math.max(0, 2 - excluded.length),
              excluded_count: excluded.length,
              error_code: null,
            },
          ],
          auto_create_groups: [
            {
              canonical_key: targetCohort.canonical_key,
              label: targetCohort.label,
              tiers: targetCohort.tiers,
              effective_from: "2027-01-01",
              effective_to: null,
              row_count: 2,
            },
          ],
          ineligible_students: [],
          totals: {
            cohorts: 1,
            eligible: Math.max(0, 2 - excluded.length),
            excluded: excluded.length,
            ineligible: 0,
          },
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-promote" &&
        req.method === "POST"
      ) {
        executeBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return jsonResponse({
          promoted_count: 1,
          excluded_count: 2,
          failed_count: 0,
          closed_source_count: 1,
          created_groups: [targetCohort],
          target_groups: [targetCohort],
          failures: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const onStageTargetGroups = vi.fn();

    renderWithQuery(
      <SelectionBasket
        items={[sourceCohort]}
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={async () => {}}
        onStageTargetGroups={onStageTargetGroups}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Promote cohorts" }));
    const dialog = screen.getByRole("dialog");

    // Auto-suggested S1 -> S2 mapping in tier_value_map
    const s1TargetInput = await within(dialog).findByLabelText(
      "Target value for S1",
    );
    expect(s1TargetInput).toHaveValue("S2");

    // Preview loads with WILL_CREATE and blocks execute until confirm_auto_create_groups is checked
    await waitFor(() => {
      expect(within(dialog).getByText("WILL_CREATE")).toBeInTheDocument();
    });
    const executeBtn = within(dialog).getByRole("button", {
      name: /Promote/i,
    });
    expect(executeBtn).toBeDisabled();

    // Lazy cohort roster expand and exclude Asha Rao
    fireEvent.click(
      await within(dialog).findByRole("button", { name: /Expand roster/i }),
    );
    const ashaCheckbox = await within(dialog).findByLabelText(/Asha Rao/i);
    fireEvent.click(ashaCheckbox);

    // Search ?role=STUDENT&q=detained to exclude another student
    const studentSearch = within(dialog).getByLabelText(
      "Search students to exclude",
    );
    fireEvent.change(studentSearch, { target: { value: "detained" } });
    const detainedBtn = await within(dialog).findByRole("button", {
      name: /Exclude Detained Student/i,
    });
    expect(studentSearchRole).toBe("STUDENT");
    expect(studentSearchQuery).toBe("detained");
    fireEvent.click(detainedBtn);

    // Check close_source_groups and confirm_auto_create_groups
    fireEvent.click(
      within(dialog).getByLabelText(/Close source cohorts after promotion/i),
    );
    fireEvent.click(
      within(dialog).getByLabelText(
        /Confirm auto-creating 1 missing target group/i,
      ),
    );

    await waitFor(() => {
      expect(executeBtn).toBeEnabled();
    });

    fireEvent.click(executeBtn);

    await waitFor(() => {
      expect(executeBody).not.toBeNull();
    });
    expect(executeBody).toMatchObject({
      source_group_ids: [sourceCohort.id],
      tier_value_map: { tier_key: "semester", mapping: { S1: "S2" } },
      excluded_student_ids: ["stu-1", "stu-3"],
      close_source_groups: true,
      confirm_auto_create_groups: true,
    });

    const stageBtn = await within(dialog).findByRole("button", {
      name: "Stage new target cohorts in basket",
    });
    fireEvent.click(stageBtn);
    expect(onStageTargetGroups).toHaveBeenCalledWith([targetCohort]);
  });

  it("blocks promote-cohorts execute on TARGET_MAPPING_MISSING or INVALID_DATE_RANGE", async () => {
    const previewBodies: Array<Record<string, unknown>> = [];
    const customTermGroup: AcademicGroup = {
      ...COLLEGE_A_OPEN,
      tiers: { ...COLLEGE_A_OPEN.tiers, semester: "Spring" },
    };
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname === "/api/v1/academic-hierarchy" &&
        req.method === "GET"
      ) {
        return jsonResponse({
          locked: false,
          levels: [
            {
              key: "semester",
              label: "Semester",
              position: 1,
              is_required: false,
              tier_role: "TERM",
              in_use_count: 1,
            },
          ],
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-promote/preview" &&
        req.method === "POST"
      ) {
        previewBodies.push(
          JSON.parse(await req.clone().text()) as Record<string, unknown>,
        );
        return jsonResponse({
          cohorts: [
            {
              source_group: customTermGroup,
              target_canonical_key: customTermGroup.canonical_key,
              target_label: customTermGroup.label,
              target_status: "INVALID",
              active_student_count: 10,
              eligible_count: 0,
              excluded_count: 0,
              error_code: "TARGET_MAPPING_MISSING",
            },
          ],
          auto_create_groups: [],
          ineligible_students: [],
          totals: { cohorts: 1, eligible: 0, excluded: 0, ineligible: 0 },
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderWithQuery(
      <SummaryGateModal
        mode="promote-cohorts"
        items={[customTermGroup]}
        onClose={() => {}}
        onSuccess={async () => {}}
      />,
    );

    const dialog = screen.getByRole("dialog");
    await waitFor(() => {
      expect(
        within(dialog).getByText("TARGET_MAPPING_MISSING"),
      ).toBeInTheDocument();
    });
    expect(previewBodies[0]?.tier_value_map).toEqual({
      tier_key: "semester",
      mapping: {},
    });
    expect(
      within(dialog).getByRole("button", { name: /Promote/i }),
    ).toBeDisabled();
  });

  it("supports conclude-cohorts flow with partial failure rendering and preserves excluded students", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-conclude-1",
    );

    let concludeBody: Record<string, unknown> | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname ===
          `/api/v1/academic-groups/${COLLEGE_A_OPEN.slug}/roster` &&
        req.method === "GET"
      ) {
        return jsonResponse({
          academic_group: COLLEGE_A_OPEN,
          members: [
            {
              membership_id: "mem-1",
              student_id: "stu-1",
              name: "Detained One",
              email: "d1@inst.edu",
              enrollment_number: "ENR-101",
              started_at: "2024-07-01T00:00:00Z",
              ended_at: null,
              is_active: true,
            },
          ],
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-conclude/preview" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        const excluded =
          (body.excluded_student_ids as string[] | undefined) ?? [];
        return jsonResponse({
          cohorts: [
            {
              source_group: COLLEGE_A_OPEN,
              active_student_count: 5,
              eligible_count: 5 - excluded.length,
              excluded_count: excluded.length,
              error_code: null,
            },
          ],
          ineligible_students: [],
          totals: {
            cohorts: 1,
            eligible: 5 - excluded.length,
            excluded: excluded.length,
            ineligible: 0,
          },
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-conclude" &&
        req.method === "POST"
      ) {
        concludeBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return jsonResponse({
          concluded_count: 3,
          excluded_count: 1,
          failed_count: 1,
          closed_source_count: 0,
          failures: [
            {
              student_id: "stu-9",
              enrollment_number: "ENR-999",
              error_code: "INVALID_DATE_RANGE",
              error_message: "effective_at precedes started_at",
            },
          ],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderWithQuery(
      <SelectionBasket
        items={[COLLEGE_A_OPEN]}
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={async () => {}}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Conclude cohorts" }));
    const dialog = screen.getByRole("dialog");

    fireEvent.click(
      await within(dialog).findByRole("button", { name: /Expand roster/i }),
    );
    const detainedCheckbox =
      await within(dialog).findByLabelText(/Detained One/i);
    fireEvent.click(detainedCheckbox);

    const executeBtn = within(dialog).getByRole("button", {
      name: /Conclude/i,
    });
    await waitFor(() => {
      expect(executeBtn).toBeEnabled();
    });
    fireEvent.click(executeBtn);

    await waitFor(() => {
      expect(concludeBody).toMatchObject({
        source_group_ids: [COLLEGE_A_OPEN.id],
        excluded_student_ids: ["stu-1"],
      });
    });

    expect(await within(dialog).findByText("ENR-999")).toBeInTheDocument();
    expect(
      within(dialog).getByText(/effective_at precedes started_at/),
    ).toBeInTheDocument();
    // Excluded student chip remains preserved
    expect(within(dialog).getByText(/Detained One/i)).toBeInTheDocument();
  });

  it("exports combined roster CSV from SelectionBasket", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-export-1",
    );

    let exportBody: Record<string, unknown> | null = null;
    const createObjectUrlMock = vi
      .spyOn(URL, "createObjectURL")
      .mockReturnValue("blob:combined-roster");
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname === "/api/v1/academic-groups/roster-export.csv" &&
        req.method === "POST"
      ) {
        exportBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return new Response("enrollment_number,email,name\nENR-1,a@b.edu,A", {
          status: 200,
          headers: {
            "Content-Type": "text/csv; charset=utf-8",
            "Content-Disposition": 'attachment; filename="combined_roster.csv"',
          },
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderWithQuery(
      <SelectionBasket
        items={[COLLEGE_A_OPEN, COLLEGE_B_OPEN]}
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={async () => {}}
      />,
    );

    fireEvent.click(
      screen.getByRole("button", { name: "Export combined roster CSV" }),
    );

    await waitFor(() => {
      expect(exportBody).toEqual({
        academic_group_ids: [COLLEGE_A_OPEN.id, COLLEGE_B_OPEN.id],
      });
    });
    expect(createObjectUrlMock).toHaveBeenCalled();
    vi.unstubAllGlobals();
  });

  it("syncs useSelectionBasketStore live when Stage new target cohorts in basket is clicked without onStageTargetGroups", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-sync-1",
    );

    const sourceCohort: AcademicGroup = {
      id: "33333333-3333-3333-3333-333333333333",
      anchor_id: "ag-old",
      slug: "eng-cse-2026-s1-ag-old",
      label: "Engineering / CSE / 2026 / S1",
      canonical_key: "batch:2026|branch:cse|college:engineering|semester:s1",
      tiers: {
        college: "Engineering",
        branch: "CSE",
        batch: "2026",
        semester: "S1",
      },
      effective_from: "2026-07-01",
      effective_to: null,
      closed_at: null,
      active_student_count: 0,
      lifecycle_state: "OPEN",
      created_at: "2026-07-01T00:00:00Z",
      updated_at: "2026-07-01T00:00:00Z",
    };

    const targetCohort: AcademicGroup = {
      id: "44444444-4444-4444-4444-444444444444",
      anchor_id: "ag-new",
      slug: "eng-cse-2026-s2-ag-new",
      label: "Engineering / CSE / 2026 / S2",
      canonical_key: "batch:2026|branch:cse|college:engineering|semester:s2",
      tiers: {
        college: "Engineering",
        branch: "CSE",
        batch: "2026",
        semester: "S2",
      },
      effective_from: "2027-01-01",
      effective_to: null,
      closed_at: null,
      active_student_count: 0,
      lifecycle_state: "OPEN",
      created_at: "2027-01-01T00:00:00Z",
      updated_at: "2027-01-01T00:00:00Z",
    };

    window.sessionStorage.setItem(
      SELECTION_BASKET_STORAGE_KEY,
      JSON.stringify([sourceCohort.id]),
    );

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (
        url.pathname === "/api/v1/academic-groups/resolve" &&
        req.method === "POST"
      ) {
        return jsonResponse({
          items: [sourceCohort],
          missing_ids: [],
        });
      }
      if (
        url.pathname === "/api/v1/academic-hierarchy" &&
        req.method === "GET"
      ) {
        return jsonResponse({
          locked: false,
          levels: [
            {
              key: "semester",
              label: "Semester",
              position: 1,
              is_required: false,
              tier_role: "TERM",
              in_use_count: 1,
            },
          ],
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-promote/preview" &&
        req.method === "POST"
      ) {
        return jsonResponse({
          cohorts: [
            {
              source_group: sourceCohort,
              target_canonical_key: targetCohort.canonical_key,
              target_label: targetCohort.label,
              target_status: "EXISTING",
              active_student_count: 5,
              eligible_count: 5,
              excluded_count: 0,
              error_code: null,
            },
          ],
          auto_create_groups: [],
          ineligible_students: [],
          totals: { cohorts: 1, eligible: 5, excluded: 0, ineligible: 0 },
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-promote" &&
        req.method === "POST"
      ) {
        return jsonResponse({
          promoted_count: 5,
          excluded_count: 0,
          failed_count: 0,
          closed_source_count: 0,
          created_groups: [],
          target_groups: [targetCohort],
          failures: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderWithQuery(<StoreHarness />);

    const rail = screen.getByRole("complementary", {
      name: "Selection basket",
    });
    await waitFor(() => {
      expect(rail).toHaveTextContent("2026 / S1");
    });

    fireEvent.click(screen.getByRole("button", { name: "Promote cohorts" }));
    const dialog = screen.getByRole("dialog");

    const executeBtn = await within(dialog).findByRole("button", {
      name: "Promote 1 cohort",
    });
    await waitFor(() => {
      expect(executeBtn).toBeEnabled();
    });
    fireEvent.click(executeBtn);

    const stageBtn = await within(dialog).findByRole("button", {
      name: "Stage new target cohorts in basket",
    });
    fireEvent.click(stageBtn);

    await waitFor(() => {
      expect(rail).toHaveTextContent("2026 / S2");
    });
    expect(rail).not.toHaveTextContent("2026 / S1");
    expect(
      JSON.parse(
        window.sessionStorage.getItem(SELECTION_BASKET_STORAGE_KEY) ?? "[]",
      ),
    ).toEqual([targetCohort.id]);
  });

  it("supports close_now blank submission, rejects contradicting dates, warns on active students, and updates applyBulkClose/syncFresh", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-close-now",
    );

    const openWithStudents: AcademicGroup = {
      ...COLLEGE_A_OPEN,
      active_student_count: 7,
    };

    const closeBodies: Array<Record<string, unknown>> = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-close" &&
        req.method === "POST"
      ) {
        closeBodies.push(
          JSON.parse(await req.clone().text()) as Record<string, unknown>,
        );
        return jsonResponse({ updated_count: 1, skipped_ids: [] });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const onSuccess = vi.fn(async () => {});

    renderWithQuery(
      <SummaryGateModal
        mode="close-terms"
        items={[openWithStudents]}
        onClose={() => {}}
        onSuccess={onSuccess}
      />,
    );

    const dialog = screen.getByRole("dialog");
    expect(
      await within(dialog).findByText(/7 active students/i),
    ).toBeInTheDocument();

    // Rejects close_now: true paired with future effective_to > business_today (2026-03-15)
    fireEvent.change(
      within(dialog).getByLabelText("Close date (effective_to)"),
      { target: { value: "2026-06-01" } },
    );
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Close 1 open group" }),
    );
    expect(
      await within(dialog).findByText(
        /cannot be in the future when closing immediately/i,
      ),
    ).toBeInTheDocument();
    expect(closeBodies).toHaveLength(0);

    // Rejects close_now: false paired with non-future effective_to <= business_today
    fireEvent.click(
      within(dialog).getByRole("radio", { name: /Schedule future close/i }),
    );
    fireEvent.change(
      within(dialog).getByLabelText("Close date (effective_to)"),
      { target: { value: "2026-03-15" } },
    );
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Close 1 open group" }),
    );
    expect(
      await within(dialog).findByText(/must be after today/i),
    ).toBeInTheDocument();
    expect(closeBodies).toHaveLength(0);

    // Switch back to close_now: true with blank effective_to -> submits cleanly without effective_to
    fireEvent.click(within(dialog).getByRole("radio", { name: /Close now/i }));
    fireEvent.change(
      within(dialog).getByLabelText("Close date (effective_to)"),
      { target: { value: "" } },
    );
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Close 1 open group" }),
    );

    await waitFor(() => {
      expect(closeBodies).toHaveLength(1);
    });
    expect(closeBodies[0]).toEqual({
      academic_group_ids: [openWithStudents.id],
      close_now: true,
    });
    expect(onSuccess).toHaveBeenCalledWith({
      mode: "close-terms",
      closedIds: [openWithStudents.id],
      closeNow: true,
      effectiveTo: undefined,
    });

    // Store unit checks: syncFresh detects closed_at/effective_from/active_student_count; applyBulkClose sets CLOSED without overwriting effective_to
    const store = createSelectionBasketStore([openWithStudents]);
    store.syncFresh([
      {
        ...openWithStudents,
        effective_from: "2024-08-01",
        closed_at: "2026-03-15T10:00:00Z",
        active_student_count: 9,
      },
    ]);
    expect(store.getItems()[0]).toMatchObject({
      effective_from: "2024-08-01",
      closed_at: "2026-03-15T10:00:00Z",
      active_student_count: 9,
    });
    store.applyBulkClose([openWithStudents.id], { closeNow: true });
    expect(store.getItems()[0].lifecycle_state).toBe("CLOSED");
    expect(store.getItems()[0].effective_to).toBeNull();
  });

  it("renders 7-tier distinguishing upper tiers, Term / Division, and INTAKE pill in SelectionBasket and SummaryGateModal without truncation, and permits CLOSED source promote", async () => {
    const sevenTierA: AcademicGroup = {
      id: "77771111-1111-1111-1111-111111111111",
      anchor_id: "ag-7a",
      slug: "eng-btech-cse-aiml-2024-s5-div-a",
      label: "Engineering / B.Tech / CSE / AI & ML / 2024 / S5 / Div A",
      canonical_key: "7tier|a",
      tiers: {
        college: "Engineering",
        degree: "B.Tech",
        branch: "CSE",
        specialization: "AI & ML",
        batch: "2024",
        semester: "S5",
        division: "Div A",
      },
      effective_from: "2026-01-01",
      effective_to: "2026-03-01",
      closed_at: "2026-03-01T00:00:00Z",
      active_student_count: 3,
      lifecycle_state: "CLOSED",
      created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-03-01T00:00:00Z",
    };
    const sevenTierB: AcademicGroup = {
      ...sevenTierA,
      id: "77772222-2222-2222-2222-222222222222",
      anchor_id: "ag-7b",
      slug: "eng-btech-cse-ds-2024-s5-div-a",
      label: "Engineering / B.Tech / CSE / Data Science / 2024 / S5 / Div A",
      canonical_key: "7tier|b",
      tiers: {
        ...sevenTierA.tiers,
        specialization: "Data Science",
      },
    };

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/academic-groups/resolve") {
        return jsonResponse({
          items: [sevenTierA, sevenTierB],
          missing_ids: [],
        });
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse({
          locked: true,
          levels: [
            {
              key: "semester",
              label: "Semester",
              position: 6,
              is_required: false,
              tier_role: "TERM",
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups/bulk-promote/preview") {
        return jsonResponse({
          cohorts: [
            {
              source_group: sevenTierA,
              target_canonical_key: "7tier|a|s6",
              target_label:
                "Engineering / B.Tech / CSE / AI & ML / 2024 / S6 / Div A",
              target_status: "EXISTING",
              active_student_count: 3,
              eligible_count: 3,
              excluded_count: 0,
              error_code: null,
            },
          ],
          auto_create_groups: [],
          ineligible_students: [],
          totals: { cohorts: 1, eligible: 3, excluded: 0, ineligible: 0 },
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderWithQuery(
      <SelectionBasket
        items={[sevenTierA, sevenTierB]}
        intakeTierKey="batch"
        onRemoveItem={() => {}}
        onClearBasket={() => {}}
        onBulkComplete={async () => {}}
      />,
    );

    const rail = screen.getByRole("complementary", {
      name: "Selection basket",
    });
    expect(rail).toHaveTextContent("CSE · AI & ML");
    expect(rail).toHaveTextContent("CSE · Data Science");
    expect(rail).toHaveTextContent("S5 / Div A");
    expect(rail).toHaveTextContent("2024");

    // Promote cohorts permits CLOSED source cohort without blocking
    fireEvent.click(screen.getByRole("button", { name: "Promote cohorts" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/CSE · AI & ML/)).toBeInTheDocument();
    expect(within(dialog).getByText(/CSE · Data Science/)).toBeInTheDocument();
    expect(
      within(dialog).getAllByText("S5 / Div A").length,
    ).toBeGreaterThanOrEqual(2);
    const promoteBtn = within(dialog).getByRole("button", {
      name: "Promote 2 cohorts",
    });
    await waitFor(() => {
      expect(promoteBtn).toBeEnabled();
    });
  });
});
