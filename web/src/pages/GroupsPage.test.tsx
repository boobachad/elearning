import "@testing-library/jest-dom/vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppShell } from "../App";
import type {
  AcademicGroup,
  AcademicGroupDetail,
  AcademicHierarchyResponse,
  CurrentPersonResponse,
  RosterMember,
  SpecialGroup,
  SpecialGroupDetail,
  Subject,
} from "../api/client";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function makeAdmin(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "admin-1",
    name: "Admin Rao",
    email: "rao@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["ADMIN"],
    active_role: "ADMIN",
    has_password: true,
    google_linked: true,
    enrollment_number: null,
    employee_id: "EMP-1",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 0,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
    ...overrides,
  };
}

const HIERARCHY: AcademicHierarchyResponse = {
  locked: true,
  levels: [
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
      key: "batch",
      label: "Batch",
      is_required: true,
      created_at: "2026-01-01T00:00:00Z",
    },
  ],
};

const GROUP_1: AcademicGroup = {
  id: "grp-1",
  anchor_id: "ag-1",
  slug: "eng-2024-ag-1",
  label: "Engineering / 2024",
  canonical_key: "engineering|2024",
  tiers: { college: "Engineering", batch: "2024" },
  effective_from: "2024-07-01",
  effective_to: null,
  lifecycle_state: "OPEN",
  created_at: "2024-07-01T00:00:00Z",
  updated_at: "2024-07-01T00:00:00Z",
};

const GROUP_2: AcademicGroup = {
  id: "grp-2",
  anchor_id: "ag-2",
  slug: "eng-2025-ag-2",
  label: "Engineering / 2025",
  canonical_key: "engineering|2025",
  tiers: { college: "Engineering", batch: "2025" },
  effective_from: "2025-07-01",
  effective_to: null,
  lifecycle_state: "OPEN",
  created_at: "2025-07-01T00:00:00Z",
  updated_at: "2025-07-01T00:00:00Z",
};

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("Slice 2 Pages: GroupsPage, GroupDetailPage, SubjectsPage, SpecialGroupsPage", () => {
  it("loads /groups with locked hierarchy notice, add-all-matching basket flow, and cross-filter persistence", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-1",
    );

    const groups = [GROUP_1, GROUP_2];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse(HIERARCHY);
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({
          levels: [
            {
              key: "college",
              label: "College",
              position: 1,
              is_required: true,
              has_none: false,
              values: ["Engineering"],
            },
            {
              key: "batch",
              label: "Batch",
              position: 2,
              is_required: true,
              has_none: false,
              values: ["2024", "2025"],
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        const tierParams = url.searchParams.getAll("tier");
        const batchFilter = tierParams
          .find((t) => t.startsWith("batch:"))
          ?.split(":")[1];
        const filtered = batchFilter
          ? groups.filter((g) => g.tiers.batch === batchFilter)
          : groups;
        return jsonResponse({ items: filtered });
      }
      if (
        url.pathname === "/api/v1/academic-groups/bulk-close" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text()) as {
          academic_group_ids: string[];
          effective_to: string;
        };
        groups.forEach((g, idx) => {
          if (body.academic_group_ids.includes(g.id)) {
            groups[idx] = {
              ...g,
              effective_to: body.effective_to,
              lifecycle_state: "CLOSED",
            };
          }
        });
        return jsonResponse({
          updated_count: body.academic_group_ids.length,
          skipped_ids: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Engineering / 2024" }),
      ).toBeInTheDocument();
    });

    // Open Configure hierarchy modal and verify locked structural indicator
    fireEvent.click(
      screen.getByRole("button", { name: "Configure hierarchy" }),
    );
    expect(
      screen.getByText(/Structural hierarchy is locked/i),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    // Filter to 2024 and add matching group to basket
    const batchCombo = screen.getByRole("combobox", { name: "Batch" });
    fireEvent.click(batchCombo);
    fireEvent.click(screen.getByRole("option", { name: "2024" }));

    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Engineering / 2024" }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("link", { name: "Engineering / 2025" }),
      ).not.toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: "Add all matching" }));
    expect(screen.getByText("In basket")).toBeInTheDocument();

    // Switch filter to 2025 -> 2024 stays in Selection basket!
    fireEvent.click(batchCombo);
    fireEvent.click(screen.getByRole("option", { name: "2025" }));

    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Engineering / 2025" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.getByRole("complementary", { name: "Selection basket" }),
    ).toHaveTextContent("Engineering / 2024");

    // Closing terms updates College/Batch 2024 in the basket from OPEN to CLOSED even while viewing 2025
    fireEvent.click(screen.getByRole("button", { name: "Close terms" }));
    fireEvent.change(screen.getByLabelText("Close date (effective_to)"), {
      target: { value: "2026-01-01" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Close 1 open group" }));

    await waitFor(() => {
      const basket = screen.getByRole("complementary", {
        name: "Selection basket",
      });
      expect(basket).toHaveTextContent("Engineering / 2024");
      expect(basket).toHaveTextContent("CLOSED");
    });
  });

  it("handles GroupDetailPage Roster Progression, Correction, and Conclude modal submissions", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-2",
    );

    const detail: AcademicGroupDetail = {
      ...GROUP_1,
      instructors: [
        {
          id: "inst-1",
          name: "Dr. Guest",
          email: "guest@inst.edu",
          employee_id: "EMP-9",
          allocated_at: "2024-07-02T00:00:00Z",
        },
      ],
      subjects: [
        {
          id: "sub-1",
          subject_code: "CS101",
          name: "Algorithms",
          mapped_at: "2024-07-02T00:00:00Z",
        },
      ],
    };

    const members: RosterMember[] = [
      {
        membership_id: "mem-1",
        student_id: "stu-1",
        name: "Maya Student",
        email: "maya@inst.edu",
        enrollment_number: "ENR-101",
        started_at: "2024-07-01T00:00:00Z",
        ended_at: null,
        is_active: true,
      },
    ];

    const placementCalls: Array<{
      path: string;
      body: unknown;
      csrfToken: string | null;
    }> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}/roster`) {
        return jsonResponse({ academic_group: GROUP_1, members });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [GROUP_1, GROUP_2] });
      }
      if (url.pathname === "/api/v1/people") {
        return jsonResponse({ items: [] });
      }
      if (
        url.pathname === "/api/v1/academic-groups/placements/transition" &&
        req.method === "POST"
      ) {
        placementCalls.push({
          path: url.pathname,
          body: JSON.parse(await req.clone().text()),
          csrfToken: req.headers.get("X-CSRF-Token"),
        });
        return jsonResponse({
          id: "mem-2",
          academic_group_id: GROUP_2.id,
          student_id: "stu-1",
          started_at: "2025-07-01T00:00:00Z",
          ended_at: null,
          created_at: "2025-07-01T00:00:00Z",
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/placements/correction" &&
        req.method === "POST"
      ) {
        placementCalls.push({
          path: url.pathname,
          body: JSON.parse(await req.clone().text()),
          csrfToken: req.headers.get("X-CSRF-Token"),
        });
        return jsonResponse({
          id: "mem-1",
          academic_group_id: GROUP_2.id,
          student_id: "stu-1",
          started_at: "2024-07-01T00:00:00Z",
          ended_at: null,
          created_at: "2024-07-01T00:00:00Z",
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/placements/conclude" &&
        req.method === "POST"
      ) {
        placementCalls.push({
          path: url.pathname,
          body: JSON.parse(await req.clone().text()),
          csrfToken: req.headers.get("X-CSRF-Token"),
        });
        return jsonResponse({
          id: "mem-1",
          academic_group_id: GROUP_1.id,
          student_id: "stu-1",
          started_at: "2024-07-01T00:00:00Z",
          ended_at: "2026-05-01T00:00:00Z",
          created_at: "2024-07-01T00:00:00Z",
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={[`/groups/${GROUP_1.slug}`]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Engineering / 2024" }),
      ).toBeInTheDocument();
    });

    expect(
      screen.getByText("No teaching sessions recorded for this cohort."),
    ).toBeInTheDocument();

    // Switch to Roster tab
    fireEvent.click(screen.getByRole("tab", { name: /Roster/i }));
    const rosterPanel = screen.getByRole("tabpanel", { name: /Roster/i });
    expect(within(rosterPanel).getByText("Maya Student")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Progression" }));
    const targetCombo = await screen.findByRole("combobox", {
      name: "Target academic group",
    });
    fireEvent.click(targetCombo);
    fireEvent.click(
      await screen.findByRole("option", { name: "Engineering / 2025" }),
    );
    fireEvent.change(screen.getByLabelText("Effective date and time"), {
      target: { value: "2025-07-01T09:00" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run progression" }));

    await waitFor(() => {
      expect(
        placementCalls.some(
          (c) => c.path === "/api/v1/academic-groups/placements/transition",
        ),
      ).toBe(true);
    });

    fireEvent.click(screen.getByRole("button", { name: "Correction" }));
    const corrCombo = await screen.findByRole("combobox", {
      name: "Target academic group",
    });
    fireEvent.click(corrCombo);
    fireEvent.click(
      await screen.findByRole("option", { name: "Engineering / 2025" }),
    );
    fireEvent.click(screen.getByRole("button", { name: "Apply correction" }));

    await waitFor(() => {
      expect(
        placementCalls.some(
          (c) => c.path === "/api/v1/academic-groups/placements/correction",
        ),
      ).toBe(true);
    });

    fireEvent.click(screen.getByRole("button", { name: "Conclude" }));
    fireEvent.change(screen.getByLabelText("Effective date and time"), {
      target: { value: "2026-05-01T17:00" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Conclude placement" }));

    await waitFor(() => {
      expect(
        placementCalls.some(
          (c) =>
            c.path === "/api/v1/academic-groups/placements/conclude" &&
            c.csrfToken === "csrf-2",
        ),
      ).toBe(true);
    });
    expect(placementCalls).toHaveLength(3);
    for (const call of placementCalls) {
      expect(call.csrfToken).toBe("csrf-2");
    }
  });

  it("surfaces SUBJECT_NAME_MISMATCH clearly on SubjectsPage and supports SpecialGroupsPage member/instructor actions", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-3",
    );

    const subjects: Subject[] = [
      {
        id: "sub-1",
        subject_code: "CS101",
        name: "Algorithms",
        academic_group_ids: ["grp-1"],
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ];

    const sg: SpecialGroup = {
      id: "sg-1",
      anchor_id: "sg-a1",
      slug: "honors-robotics-sg-a1",
      name: "Honors Robotics",
      description: "Lab track",
      effective_from: "2026-01-10",
      effective_to: null,
      lifecycle_state: "OPEN",
      created_at: "2026-01-10T00:00:00Z",
      updated_at: "2026-01-10T00:00:00Z",
    };

    const sgDetail: SpecialGroupDetail = {
      ...sg,
      members: [
        {
          person_id: "stu-1",
          name: "Maya Student",
          email: "maya@inst.edu",
          enrollment_number: "ENR-101",
          employee_id: null,
          joined_at: "2026-01-11T00:00:00Z",
        },
      ],
      instructors: [
        {
          id: "fac-1",
          name: "Prof. Nair",
          email: "nair@inst.edu",
          employee_id: "EMP-2",
          allocated_at: "2026-01-11T00:00:00Z",
        },
      ],
    };

    let memberRemoved = false;
    let instructorRevoked = false;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/subjects" && req.method === "GET") {
        return jsonResponse({ items: subjects });
      }
      if (url.pathname === "/api/v1/subjects" && req.method === "POST") {
        return jsonResponse(
          {
            code: "SUBJECT_NAME_MISMATCH",
            message:
              'Subject code "CS101" already exists with title "Algorithms"',
          },
          409,
        );
      }
      if (url.pathname === "/api/v1/special-groups" && req.method === "GET") {
        return jsonResponse({ items: [sg] });
      }
      if (
        url.pathname === `/api/v1/special-groups/${sg.slug}` &&
        req.method === "GET"
      ) {
        return jsonResponse({
          ...sgDetail,
          members: memberRemoved ? [] : sgDetail.members,
          instructors: instructorRevoked ? [] : sgDetail.instructors,
        });
      }
      if (
        url.pathname === `/api/v1/special-groups/${sg.slug}/members/stu-1` &&
        req.method === "DELETE"
      ) {
        memberRemoved = true;
        return jsonResponse({ status: "ok" });
      }
      if (
        url.pathname ===
          `/api/v1/special-groups/${sg.slug}/instructors/fac-1` &&
        req.method === "DELETE"
      ) {
        instructorRevoked = true;
        return jsonResponse({ status: "ok" });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={["/subjects"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText("CS101")).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: "Create subject" }));
    fireEvent.change(screen.getByLabelText("Subject code"), {
      target: { value: "CS101" },
    });
    fireEvent.change(screen.getByLabelText("Subject title"), {
      target: { value: "Wrong Title" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save subject" }));

    await waitFor(() => {
      expect(
        screen.getByText(/SUBJECT_NAME_MISMATCH|already exists with title/i),
      ).toBeInTheDocument();
    });

    unmount();

    render(
      <MemoryRouter initialEntries={[`/special-groups/${sg.slug}`]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Honors Robotics" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "Remove Maya Student" }),
    );
    await waitFor(() => {
      expect(memberRemoved).toBe(true);
    });

    fireEvent.click(screen.getByRole("button", { name: "Revoke Prof. Nair" }));
    await waitFor(() => {
      expect(instructorRevoked).toBe(true);
    });
  });

  it("validates missing target group in PlacementDialog, keeps dialog open on 409 error, and sends X-CSRF-Token", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-placement-err",
    );

    const detail: AcademicGroupDetail = {
      ...GROUP_1,
      instructors: [],
      subjects: [],
    };
    const members: RosterMember[] = [
      {
        membership_id: "mem-1",
        student_id: "stu-1",
        name: "Maya Student",
        email: "maya@inst.edu",
        enrollment_number: "ENR-101",
        started_at: "2024-07-01T00:00:00Z",
        ended_at: null,
        is_active: true,
      },
    ];

    const placementCsrfHeaders: Array<{ path: string; csrf: string | null }> =
      [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}/roster`) {
        return jsonResponse({ academic_group: GROUP_1, members });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [GROUP_1, GROUP_2] });
      }
      if (
        url.pathname.startsWith("/api/v1/academic-groups/placements") &&
        req.method === "POST"
      ) {
        placementCsrfHeaders.push({
          path: url.pathname,
          csrf: req.headers.get("X-CSRF-Token"),
        });
        return jsonResponse(
          {
            code: "PLACEMENT_OVERLAP",
            message: "Overlapping active placement interval for student.",
          },
          409,
        );
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={[`/groups/${GROUP_1.slug}`]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Engineering / 2024" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("tab", { name: /Roster/i }));

    // Progression without selecting target group -> inline validation inside open dialog
    fireEvent.click(screen.getByRole("button", { name: "Progression" }));
    let dialog = screen.getByRole("dialog");
    expect(dialog).toHaveAttribute("open");
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Run progression" }),
    );
    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Select a target OPEN academic group.",
    );
    expect(dialog).toHaveAttribute("open");
    expect(placementCsrfHeaders).toHaveLength(0);
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));

    // Correction without selecting target group -> inline validation inside open dialog
    fireEvent.click(screen.getByRole("button", { name: "Correction" }));
    dialog = screen.getByRole("dialog");
    expect(dialog).toHaveAttribute("open");
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Apply correction" }),
    );
    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Select a target OPEN academic group.",
    );
    expect(dialog).toHaveAttribute("open");
    expect(placementCsrfHeaders).toHaveLength(0);
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));

    // Progression with target group -> 409 API conflict renders inline inside open dialog
    fireEvent.click(screen.getByRole("button", { name: "Progression" }));
    dialog = screen.getByRole("dialog");
    const targetCombo = await within(dialog).findByRole("combobox", {
      name: "Target academic group",
    });
    fireEvent.click(targetCombo);
    fireEvent.click(
      await within(dialog).findByRole("option", {
        name: "Engineering / 2025",
      }),
    );
    fireEvent.change(within(dialog).getByLabelText("Effective date and time"), {
      target: { value: "2025-07-01T09:00" },
    });
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Run progression" }),
    );

    await waitFor(() => {
      expect(within(dialog).getByRole("alert")).toHaveTextContent(
        "Overlapping active placement interval for student.",
      );
    });
    expect(dialog).toHaveAttribute("open");
    expect(placementCsrfHeaders).toEqual([
      {
        path: "/api/v1/academic-groups/placements/transition",
        csrf: "csrf-placement-err",
      },
    ]);
  });

  it("omits management controls for STUDENT and GUEST_INSTRUCTOR and renders 403 AlertBanner on denied group", async () => {
    const studentUser = makeAdmin({
      id: "stu-1",
      name: "Maya Student",
      email: "maya@inst.edu",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      enrollment_number: "ENR-101",
      employee_id: null,
    });
    const guestUser = makeAdmin({
      id: "inst-1",
      name: "Dr. Guest",
      email: "guest@inst.edu",
      roles: ["GUEST_INSTRUCTOR"],
      active_role: "GUEST_INSTRUCTOR",
      employee_id: "EMP-9",
    });

    const detail: AcademicGroupDetail = {
      ...GROUP_1,
      instructors: [
        {
          id: "inst-1",
          name: "Dr. Guest",
          email: "guest@inst.edu",
          employee_id: "EMP-9",
          allocated_at: "2024-07-02T00:00:00Z",
        },
      ],
      subjects: [
        {
          id: "sub-1",
          subject_code: "CS101",
          name: "Algorithms",
          mapped_at: "2024-07-02T00:00:00Z",
        },
      ],
    };

    const members: RosterMember[] = [
      {
        membership_id: "mem-1",
        student_id: "stu-1",
        name: "Maya Student",
        email: "maya@inst.edu",
        enrollment_number: "ENR-101",
        started_at: "2024-07-01T00:00:00Z",
        ended_at: null,
        is_active: true,
      },
    ];

    const subjects: Subject[] = [
      {
        id: "sub-1",
        subject_code: "CS101",
        name: "Algorithms",
        academic_group_ids: ["grp-1"],
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ];

    const sg: SpecialGroup = {
      id: "sg-1",
      anchor_id: "sg-a1",
      slug: "honors-robotics-sg-a1",
      name: "Honors Robotics",
      description: "Lab track",
      effective_from: "2026-01-10",
      effective_to: null,
      lifecycle_state: "OPEN",
      created_at: "2026-01-10T00:00:00Z",
      updated_at: "2026-01-10T00:00:00Z",
    };

    const sgDetail: SpecialGroupDetail = {
      ...sg,
      members: [
        {
          person_id: "stu-1",
          name: "Maya Student",
          email: "maya@inst.edu",
          enrollment_number: "ENR-101",
          employee_id: null,
          joined_at: "2026-01-11T00:00:00Z",
        },
      ],
      instructors: [
        {
          id: "inst-1",
          name: "Dr. Guest",
          email: "guest@inst.edu",
          employee_id: "EMP-9",
          allocated_at: "2026-01-11T00:00:00Z",
        },
      ],
    };

    let currentPerson = studentUser;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(currentPerson);
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse(HIERARCHY);
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({
          levels: [
            {
              key: "college",
              label: "College",
              position: 1,
              is_required: true,
              has_none: false,
              values: ["Engineering"],
            },
            {
              key: "batch",
              label: "Batch",
              position: 2,
              is_required: true,
              has_none: false,
              values: ["2024"],
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [GROUP_1] });
      }
      if (url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}/roster`) {
        return jsonResponse({ academic_group: GROUP_1, members });
      }
      if (url.pathname === "/api/v1/academic-groups/restricted-ag-9") {
        return jsonResponse(
          {
            code: "FORBIDDEN",
            message: "You do not have access to this academic group.",
          },
          403,
        );
      }
      if (url.pathname === "/api/v1/subjects") {
        return jsonResponse({ items: subjects });
      }
      if (url.pathname === "/api/v1/special-groups") {
        return jsonResponse({ items: [sg] });
      }
      if (url.pathname === `/api/v1/special-groups/${sg.slug}`) {
        return jsonResponse(sgDetail);
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    // /groups as STUDENT
    const groupsView = render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Engineering / 2024" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("complementary", { name: "Selection basket" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Configure hierarchy" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Create group" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Add all matching" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Add .* to basket/i }),
    ).not.toBeInTheDocument();
    groupsView.unmount();

    // /groups/{slug} as STUDENT
    const detailView = render(
      <MemoryRouter initialEntries={[`/groups/${GROUP_1.slug}`]}>
        <AppShell />
      </MemoryRouter>,
    );
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Engineering / 2024" }),
      ).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("tab", { name: /Roster/i }));
    const rosterPanel = screen.getByRole("tabpanel", { name: /Roster/i });
    expect(within(rosterPanel).getByText("Maya Student")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Place student" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Progression" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Correction" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Conclude" }),
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("tab", { name: /Instructors/i }));
    expect(screen.getByText("Dr. Guest")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Assign guest instructor" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Revoke/i }),
    ).not.toBeInTheDocument();
    detailView.unmount();

    // /subjects as STUDENT
    const subjectsView = render(
      <MemoryRouter initialEntries={["/subjects"]}>
        <AppShell />
      </MemoryRouter>,
    );
    await waitFor(() => {
      expect(screen.getByText("CS101")).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("button", { name: "Create subject" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Edit/i }),
    ).not.toBeInTheDocument();
    subjectsView.unmount();

    // /special-groups and /special-groups/{slug} as GUEST_INSTRUCTOR
    currentPerson = guestUser;
    const sgListView = render(
      <MemoryRouter initialEntries={["/special-groups"]}>
        <AppShell />
      </MemoryRouter>,
    );
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Honors Robotics" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("button", { name: "Create special group" }),
    ).not.toBeInTheDocument();
    sgListView.unmount();

    const sgDetailView = render(
      <MemoryRouter initialEntries={[`/special-groups/${sg.slug}`]}>
        <AppShell />
      </MemoryRouter>,
    );
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Honors Robotics" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("button", { name: "Close group" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Add members" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Assign instructor" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Remove /i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Revoke/i }),
    ).not.toBeInTheDocument();
    sgDetailView.unmount();

    // 403 on GET /api/v1/academic-groups/{slug} renders error AlertBanner
    currentPerson = studentUser;
    render(
      <MemoryRouter initialEntries={["/groups/restricted-ag-9"]}>
        <AppShell />
      </MemoryRouter>,
    );
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Academic group unavailable");
    expect(alert).toHaveTextContent(
      "You do not have access to this academic group.",
    );
    expect(
      screen.getByRole("link", { name: "Back to Academic Groups" }),
    ).toHaveAttribute("href", "/groups");
  });

  it("navigates from GroupDetailPage to GroupSubjectPage with TopBar breadcrumbs", async () => {
    const detail: AcademicGroupDetail = {
      ...GROUP_1,
      instructors: [
        {
          id: "inst-1",
          name: "Dr. Guest",
          email: "guest@inst.edu",
          employee_id: "EMP-9",
          allocated_at: "2024-07-02T00:00:00Z",
        },
      ],
      subjects: [
        {
          id: "sub-1",
          subject_code: "CS101",
          name: "Algorithms",
          mapped_at: "2024-07-02T00:00:00Z",
        },
      ],
    };

    const subjects: Subject[] = [
      {
        id: "sub-1",
        subject_code: "CS101",
        name: "Algorithms",
        academic_group_ids: [GROUP_1.id],
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}/roster`) {
        return jsonResponse({ academic_group: GROUP_1, members: [] });
      }
      if (url.pathname === "/api/v1/subjects") {
        return jsonResponse({ items: subjects });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={[`/groups/${GROUP_1.slug}`]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Engineering / 2024" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("tab", { name: /Subjects/i }));
    fireEvent.click(screen.getByRole("link", { name: "CS101" }));

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Algorithms" }),
      ).toBeInTheDocument();
    });
    expect(screen.getByText("Engineering / 2024")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Back to Engineering / 2024" }),
    ).toHaveAttribute("href", `/groups/${GROUP_1.slug}`);

    const breadcrumbNav = screen.getByRole("navigation", {
      name: "Breadcrumb",
    });
    expect(
      within(breadcrumbNav).getByRole("link", { name: "Home" }),
    ).toHaveAttribute("href", "/");
    expect(
      within(breadcrumbNav).getByRole("link", { name: "Academic Groups" }),
    ).toHaveAttribute("href", "/groups");
    expect(
      within(breadcrumbNav).getByRole("link", { name: "Group" }),
    ).toHaveAttribute("href", `/groups/${GROUP_1.slug}`);
    expect(within(breadcrumbNav).getByText("CS101")).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("sends tier=<key>:__none__ on optional (None) selection and clears incompatible lower tiers on upper-tier change", async () => {
    const threeLevelHierarchy: AcademicHierarchyResponse = {
      locked: true,
      levels: [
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
          key: "specialization",
          label: "Specialization",
          is_required: false,
          created_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "lvl-3",
          position: 3,
          key: "batch",
          label: "Batch",
          is_required: true,
          created_at: "2026-01-01T00:00:00Z",
        },
      ],
    };

    const groupNoSpec: AcademicGroup = {
      ...GROUP_2,
      tiers: { college: "Engineering", batch: "2025" },
    };
    const groupArts: AcademicGroup = {
      id: "grp-3",
      anchor_id: "ag-3",
      slug: "arts-modern-2024-ag-3",
      label: "Arts / Modern / 2024",
      canonical_key: "arts|modern|2024",
      tiers: { college: "Arts", specialization: "Modern", batch: "2024" },
      effective_from: "2024-07-01",
      effective_to: null,
      lifecycle_state: "OPEN",
      created_at: "2024-07-01T00:00:00Z",
      updated_at: "2024-07-01T00:00:00Z",
    };

    const recordedGroupTierQueries: string[][] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse(threeLevelHierarchy);
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        const tierParams = url.searchParams.getAll("tier");
        const isArts = tierParams.includes("college:Arts");
        return jsonResponse({
          levels: [
            {
              key: "college",
              label: "College",
              position: 1,
              is_required: true,
              has_none: false,
              values: ["Engineering", "Arts"],
            },
            {
              key: "specialization",
              label: "Specialization",
              position: 2,
              is_required: false,
              has_none: !isArts,
              values: isArts ? ["Modern"] : ["AI", "Systems"],
            },
            {
              key: "batch",
              label: "Batch",
              position: 3,
              is_required: true,
              has_none: false,
              values: isArts ? ["2024"] : ["2024", "2025"],
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        const tierParams = url.searchParams.getAll("tier");
        recordedGroupTierQueries.push(tierParams);
        if (tierParams.includes("college:Arts")) {
          return jsonResponse({ items: [groupArts] });
        }
        return jsonResponse({ items: [groupNoSpec] });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const specCombo = await screen.findByRole("combobox", {
      name: "Specialization",
    });
    fireEvent.click(specCombo);
    fireEvent.click(screen.getByRole("option", { name: "(None)" }));

    await waitFor(() => {
      expect(
        recordedGroupTierQueries.some((q) =>
          q.includes("specialization:__none__"),
        ),
      ).toBe(true);
    });

    const batchCombo = screen.getByRole("combobox", { name: "Batch" });
    fireEvent.click(batchCombo);
    fireEvent.click(screen.getByRole("option", { name: "2025" }));

    await waitFor(() => {
      expect(
        recordedGroupTierQueries.some(
          (q) =>
            q.includes("specialization:__none__") && q.includes("batch:2025"),
        ),
      ).toBe(true);
    });

    // Switching upper tier to Arts makes specialization:__none__ (has_none=false) and batch:2025 incompatible
    const collegeCombo = screen.getByRole("combobox", { name: "College" });
    fireEvent.click(collegeCombo);
    fireEvent.click(screen.getByRole("option", { name: "Arts" }));

    await waitFor(() => {
      expect(
        screen.getByText("Cleared incompatible filter: Specialization, Batch."),
      ).toBeInTheDocument();
    });

    expect(specCombo).toHaveValue("");
    expect(batchCombo).toHaveValue("");
    await waitFor(() => {
      expect(
        recordedGroupTierQueries.some(
          (q) =>
            q.length === 1 &&
            q[0] === "college:Arts" &&
            !q.includes("specialization:__none__") &&
            !q.includes("batch:2025"),
        ),
      ).toBe(true);
    });
  });

  it("virtualizes large group lists with density toggle, Shift+Click range selection, and Reset filters recovery", async () => {
    const manyGroups: AcademicGroup[] = Array.from({ length: 120 }, (_, i) => ({
      id: `grp-${i}`,
      anchor_id: `ag-${i}`,
      slug: `eng-2024-ag-${i}`,
      label: `Engineering / Batch ${i}`,
      canonical_key: `engineering|${i}`,
      tiers: { college: "Engineering", batch: String(i) },
      effective_from: "2024-07-01",
      effective_to: null,
      lifecycle_state: "OPEN",
      created_at: "2024-07-01T00:00:00Z",
      updated_at: "2024-07-01T00:00:00Z",
    }));

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse(HIERARCHY);
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        const q = url.searchParams.get("q") ?? "";
        const filtered = q
          ? manyGroups.filter((g) =>
              g.label.toLowerCase().includes(q.toLowerCase()),
            )
          : manyGroups;
        return jsonResponse({ items: filtered });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText("120 groups")).toBeInTheDocument();
    });

    // Virtualized table renders far fewer than 120 rows in DOM
    const renderedRows = screen.getAllByRole("row");
    expect(renderedRows.length).toBeLessThan(40);

    // Density toggle switches between Comfortable (44px) and Compact (36px)
    const compactBtn = screen.getByRole("button", { name: /Compact/i });
    fireEvent.click(compactBtn);
    expect(compactBtn).toHaveAttribute("aria-pressed", "true");

    // Shift+Click range selection on first 3 checkboxes
    const firstBox = screen.getByRole("checkbox", {
      name: "Select Engineering / Batch 0",
    });
    const thirdBox = screen.getByRole("checkbox", {
      name: "Select Engineering / Batch 2",
    });
    fireEvent.click(firstBox);
    fireEvent.click(thirdBox, { shiftKey: true });

    const basket = screen.getByRole("complementary", {
      name: "Selection basket",
    });
    expect(basket).toHaveTextContent("Engineering / Batch 0");
    expect(basket).toHaveTextContent("Engineering / Batch 1");
    expect(basket).toHaveTextContent("Engineering / Batch 2");

    // Zero-result search offers one-click Reset filters
    const searchInput = screen.getByLabelText("Search groups");
    fireEvent.change(searchInput, { target: { value: "nonexistent-cohort" } });
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Reset filters" }),
      ).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("button", { name: "Reset filters" }));
    await waitFor(() => {
      expect(screen.getByText("120 groups")).toBeInTheDocument();
    });
  });
});
