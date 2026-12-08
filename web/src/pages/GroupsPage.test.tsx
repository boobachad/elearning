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

const WORKSPACE_SUMMARY = {
  hierarchy_configured: true,
  business_today: "2026-03-15",
  academic_group_count: 2,
  special_group_count: 0,
  session_count: 0,
  subject_count: 0,
  person_count: 1,
};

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
  closed_at: null,
  active_student_count: 0,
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
  closed_at: null,
  active_student_count: 0,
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
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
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

    await waitFor(
      () => {
        expect(
          screen.getByRole("link", { name: "Engineering / 2024" }),
        ).toBeInTheDocument();
      },
      { timeout: 3000 },
    );

    // Open Configure hierarchy modal and verify additive evolution indicator
    fireEvent.click(
      screen.getByRole("button", { name: "Configure hierarchy" }),
    );
    expect(screen.getByText(/Academic groups exist\./i)).toBeInTheDocument();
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
    const basketRail = screen.getByRole("complementary", {
      name: "Selection basket",
    });
    expect(basketRail).toHaveTextContent("2024");
    expect(basketRail).toHaveTextContent("Engineering");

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
      expect(basket).toHaveTextContent("2024");
      expect(basket).toHaveTextContent("Engineering");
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
        mapped_group_count: 1,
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
      closed_at: null,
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
    const subjectRow = screen.getByText("CS101").closest("tr");
    expect(subjectRow).not.toBeNull();
    expect(
      within(subjectRow as HTMLElement).getByText("1"),
    ).toBeInTheDocument();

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
        mapped_group_count: 1,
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
      closed_at: null,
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
    await waitFor(
      () => {
        expect(
          screen.getByRole("link", { name: "Engineering / 2024" }),
        ).toBeInTheDocument();
      },
      { timeout: 3000 },
    );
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
    const subjectRow = screen.getByText("CS101").closest("tr");
    expect(subjectRow).not.toBeNull();
    expect(
      within(subjectRow as HTMLElement).getByText("1"),
    ).toBeInTheDocument();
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
        mapped_group_count: 1,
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
      closed_at: null,
      active_student_count: 0,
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
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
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
      expect(specCombo).toHaveValue("");
      expect(batchCombo).toHaveValue("");
    });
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
      closed_at: null,
      active_student_count: 0,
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
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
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
    expect(basket).toHaveTextContent("Batch 0");
    expect(basket).toHaveTextContent("Batch 1");
    expect(basket).toHaveTextContent("Batch 2");
    expect(basket).toHaveTextContent("Engineering");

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

  it("supports Day-0 presets, tier_role, in_use_count badges, additive evolution, and 409 errors in ConfigureHierarchyDialog", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-hier",
    );

    let currentHierarchy: AcademicHierarchyResponse = {
      locked: false,
      levels: [
        {
          id: "lvl-1",
          position: 1,
          key: "batch",
          label: "Batch",
          is_required: true,
          tier_role: "INTAKE",
          in_use_count: 0,
          created_at: "2026-01-01T00:00:00Z",
        },
      ],
    };

    const putPayloads: Array<{
      levels: Array<{
        position: number;
        key: string;
        label: string;
        is_required: boolean;
        tier_role?: string;
      }>;
    }> = [];
    let nextPutError: { status: number; code: string; message: string } | null =
      null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        if (req.method === "PUT") {
          const body = JSON.parse(await req.clone().text()) as {
            levels: Array<{
              position: number;
              key: string;
              label: string;
              is_required: boolean;
              tier_role?: string;
            }>;
          };
          putPayloads.push(body);
          if (nextPutError) {
            return jsonResponse(
              { code: nextPutError.code, message: nextPutError.message },
              nextPutError.status,
            );
          }
          currentHierarchy = {
            locked: currentHierarchy.locked,
            levels: body.levels.map((lvl, idx) => ({
              id: `lvl-${idx + 1}`,
              position: lvl.position,
              key: lvl.key,
              label: lvl.label,
              is_required: lvl.is_required,
              tier_role:
                (lvl.tier_role as "STRUCTURAL" | "INTAKE" | "TERM") ??
                "STRUCTURAL",
              in_use_count: 0,
              created_at: "2026-01-01T00:00:00Z",
            })),
          };
          return jsonResponse(currentHierarchy);
        }
        return jsonResponse(currentHierarchy);
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [] });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const firstView = render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await screen.findByRole("combobox", { name: "Batch" });

    // Day-0: test all 3 presets
    fireEvent.click(
      screen.getByRole("button", { name: "Configure hierarchy" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Configure academic hierarchy",
    });

    fireEvent.click(
      within(dialog).getByRole("button", {
        name: "Graduate / Cohort-Only",
      }),
    );
    expect(within(dialog).getByDisplayValue("school")).toBeInTheDocument();
    expect(within(dialog).getByDisplayValue("cohort")).toBeInTheDocument();

    fireEvent.click(
      within(dialog).getByRole("button", {
        name: "Liberal Arts / Degree-Program",
      }),
    );
    expect(within(dialog).getByDisplayValue("section")).toBeInTheDocument();

    fireEvent.click(
      within(dialog).getByRole("button", {
        name: "Standard Engineering / Multi-Campus",
      }),
    );
    expect(
      within(dialog).getByDisplayValue("specialization"),
    ).toBeInTheDocument();
    expect(within(dialog).getByDisplayValue("division")).toBeInTheDocument();

    // Sole INTAKE tier (batch at index 4) has Required checked & disabled, and Remove disabled
    const batchReqCheckbox = within(dialog).getByLabelText("Required", {
      selector: "#hier-req-4",
    });
    expect(batchReqCheckbox).toBeChecked();
    expect(batchReqCheckbox).toBeDisabled();
    expect(
      within(dialog).getByRole("button", { name: "Remove Batch" }),
    ).toBeDisabled();

    fireEvent.click(
      within(dialog).getByRole("button", { name: "Save hierarchy" }),
    );

    await waitFor(() => {
      expect(putPayloads).toHaveLength(1);
    });
    expect(putPayloads[0].levels).toEqual([
      {
        position: 1,
        key: "college",
        label: "College",
        is_required: true,
        tier_role: "STRUCTURAL",
      },
      {
        position: 2,
        key: "degree",
        label: "Degree",
        is_required: true,
        tier_role: "STRUCTURAL",
      },
      {
        position: 3,
        key: "branch",
        label: "Branch",
        is_required: false,
        tier_role: "STRUCTURAL",
      },
      {
        position: 4,
        key: "specialization",
        label: "Specialization",
        is_required: false,
        tier_role: "STRUCTURAL",
      },
      {
        position: 5,
        key: "batch",
        label: "Batch",
        is_required: true,
        tier_role: "INTAKE",
      },
      {
        position: 6,
        key: "semester",
        label: "Semester",
        is_required: false,
        tier_role: "TERM",
      },
      {
        position: 7,
        key: "division",
        label: "Division",
        is_required: false,
        tier_role: "STRUCTURAL",
      },
    ]);
    firstView.unmount();

    // Locked (groups exist) with in_use_count badges, additive edits, and 409 surfacing
    currentHierarchy = {
      locked: true,
      levels: [
        {
          id: "lvl-c",
          position: 1,
          key: "college",
          label: "College",
          is_required: true,
          tier_role: "STRUCTURAL",
          in_use_count: 12,
          created_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "lvl-b",
          position: 2,
          key: "branch",
          label: "Branch",
          is_required: true,
          tier_role: "STRUCTURAL",
          in_use_count: 12,
          created_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "lvl-in",
          position: 3,
          key: "batch",
          label: "Batch",
          is_required: true,
          tier_role: "INTAKE",
          in_use_count: 12,
          created_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "lvl-s",
          position: 4,
          key: "semester",
          label: "Semester",
          is_required: false,
          tier_role: "STRUCTURAL",
          in_use_count: 0,
          created_at: "2026-01-01T00:00:00Z",
        },
      ],
    };

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await screen.findByRole("combobox", { name: "College" });

    fireEvent.click(
      screen.getByRole("button", { name: "Configure hierarchy" }),
    );
    const lockedDialog = await screen.findByRole("dialog", {
      name: "Configure academic hierarchy",
    });

    expect(within(lockedDialog).getAllByText("12 groups")).toHaveLength(3);
    // Used key input is disabled
    expect(within(lockedDialog).getByDisplayValue("college")).toBeDisabled();

    // Relax required on Branch, set Semester tier_role to TERM, reorder, and add optional tier
    const branchRequired = lockedDialog.querySelector(
      "#hier-req-1",
    ) as HTMLInputElement;
    expect(branchRequired).not.toBeDisabled();
    fireEvent.click(branchRequired);
    expect(branchRequired).not.toBeChecked();

    const semesterRole = lockedDialog.querySelector(
      "#hier-role-3",
    ) as HTMLSelectElement;
    fireEvent.change(semesterRole, { target: { value: "TERM" } });

    fireEvent.click(
      within(lockedDialog).getByRole("button", { name: "Add tier level" }),
    );
    const newKeyInput = lockedDialog.querySelector(
      "#hier-key-4",
    ) as HTMLInputElement;
    const newLabelInput = lockedDialog.querySelector(
      "#hier-label-4",
    ) as HTMLInputElement;
    expect(newKeyInput).not.toBeDisabled();
    fireEvent.change(newKeyInput, { target: { value: "department" } });
    fireEvent.change(newLabelInput, { target: { value: "Department" } });
    fireEvent.click(
      within(lockedDialog).getByRole("button", { name: "Move Department up" }),
    );

    // 409 HIERARCHY_TIER_HAS_NULLS keeps dialog open and shows exact backend message
    nextPutError = {
      status: 409,
      code: "HIERARCHY_TIER_HAS_NULLS",
      message:
        "Cannot make tier 'department' required while 5 groups have null values.",
    };
    fireEvent.click(
      within(lockedDialog).getByRole("button", { name: "Save hierarchy" }),
    );
    await waitFor(() => {
      expect(
        within(lockedDialog).getByText(
          "Cannot make tier 'department' required while 5 groups have null values.",
        ),
      ).toBeInTheDocument();
    });
    expect(lockedDialog).toBeInTheDocument();

    // 409 HIERARCHY_TIER_IN_USE keeps dialog open and shows exact backend message
    nextPutError = {
      status: 409,
      code: "HIERARCHY_TIER_IN_USE",
      message: "Cannot remove tier 'branch' while 12 groups use it.",
    };
    fireEvent.click(
      within(lockedDialog).getByRole("button", { name: "Save hierarchy" }),
    );
    await waitFor(() => {
      expect(
        within(lockedDialog).getByText(
          "Cannot remove tier 'branch' while 12 groups use it.",
        ),
      ).toBeInTheDocument();
    });

    // Clear error and save successfully
    nextPutError = null;
    fireEvent.click(
      within(lockedDialog).getByRole("button", { name: "Save hierarchy" }),
    );
    await waitFor(() => {
      expect(putPayloads).toHaveLength(4);
    });
    const lastPut = putPayloads[3].levels;
    expect(lastPut.map((l) => l.key)).toEqual([
      "college",
      "branch",
      "batch",
      "department",
      "semester",
    ]);
    expect(lastPut.find((l) => l.key === "branch")?.is_required).toBe(false);
    expect(lastPut.find((l) => l.key === "semester")?.tier_role).toBe("TERM");
  });

  it("pre-fills CreateGroupDialog from active Prefix (mapping __none__ to null), supports Matrix Generator preview, rejects >200 combinations, and submits batch-create", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-matrix",
    );

    const fiveLevelHierarchy: AcademicHierarchyResponse = {
      locked: true,
      levels: [
        {
          id: "lvl-1",
          position: 1,
          key: "college",
          label: "College",
          is_required: true,
          tier_role: "STRUCTURAL",
          in_use_count: 2,
          created_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "lvl-2",
          position: 2,
          key: "branch",
          label: "Branch",
          is_required: false,
          tier_role: "STRUCTURAL",
          in_use_count: 2,
          created_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "lvl-3",
          position: 3,
          key: "specialization",
          label: "Specialization",
          is_required: false,
          tier_role: "STRUCTURAL",
          in_use_count: 0,
          created_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "lvl-4",
          position: 4,
          key: "batch",
          label: "Batch",
          is_required: true,
          tier_role: "INTAKE",
          in_use_count: 2,
          created_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "lvl-5",
          position: 5,
          key: "division",
          label: "Division",
          is_required: false,
          tier_role: "STRUCTURAL",
          in_use_count: 2,
          created_at: "2026-01-01T00:00:00Z",
        },
      ],
    };

    const batchCreateCalls: Array<{ body: unknown }> = [];
    const singleCreateCalls: Array<{ body: unknown }> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse(fiveLevelHierarchy);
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
              key: "branch",
              label: "Branch",
              position: 2,
              is_required: false,
              has_none: true,
              values: ["CSE", "ECE"],
            },
            {
              key: "specialization",
              label: "Specialization",
              position: 3,
              is_required: false,
              has_none: true,
              values: ["AI"],
            },
            {
              key: "batch",
              label: "Batch",
              position: 4,
              is_required: true,
              has_none: false,
              values: ["2026-2030"],
            },
            {
              key: "division",
              label: "Division",
              position: 5,
              is_required: false,
              has_none: true,
              values: ["A", "B"],
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        if (req.method === "POST") {
          const body = JSON.parse(await req.clone().text());
          singleCreateCalls.push({ body });
          return jsonResponse(GROUP_1, 201);
        }
        return jsonResponse({ items: [GROUP_1] });
      }
      if (
        url.pathname === "/api/v1/academic-groups/batch-create" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text());
        batchCreateCalls.push({ body });
        return jsonResponse({
          created: [GROUP_1, GROUP_2],
          existing: [GROUP_1],
          total_combinations: 6,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const collegeCombo = await screen.findByRole("combobox", {
      name: "College",
    });
    fireEvent.click(collegeCombo);
    fireEvent.click(await screen.findByRole("option", { name: "Engineering" }));

    const specCombo = screen.getByRole("combobox", { name: "Specialization" });
    fireEvent.click(specCombo);
    fireEvent.click(await screen.findByRole("option", { name: "(None)" }));

    const batchCombo = screen.getByRole("combobox", {
      name: "Batch",
    });
    fireEvent.click(batchCombo);
    fireEvent.click(await screen.findByRole("option", { name: "2026-2030" }));

    // Open Create group dialog and verify pre-fill (__none__ -> empty/null, never "__none__")
    fireEvent.click(screen.getByRole("button", { name: "Create group" }));
    const createDialog = await screen.findByRole("dialog", {
      name: "Create academic group",
    });

    expect(
      within(createDialog).getByRole("combobox", { name: "College" }),
    ).toHaveValue("Engineering");
    expect(
      within(createDialog).getByRole("combobox", { name: "Batch" }),
    ).toHaveValue("2026-2030");
    const modalSpecInput = within(createDialog).getByRole("combobox", {
      name: /Specialization/i,
    });
    expect(modalSpecInput).toHaveValue("");
    expect(modalSpecInput).not.toHaveValue("__none__");
    expect(
      within(createDialog).getByText("Pinned to (None) from active prefix"),
    ).toBeInTheDocument();

    // Submit once in Single mode to confirm __none__ maps to null in POST /api/v1/academic-groups
    fireEvent.change(within(createDialog).getByLabelText("Effective from"), {
      target: { value: "2026-07-01" },
    });
    fireEvent.click(
      within(createDialog).getByRole("button", { name: "Save group" }),
    );
    await waitFor(() => {
      expect(singleCreateCalls).toHaveLength(1);
    });
    expect(singleCreateCalls[0].body).toEqual({
      tiers: {
        college: "Engineering",
        branch: null,
        specialization: null,
        batch: "2026-2030",
        division: null,
      },
      effective_from: "2026-07-01",
      effective_to: null,
    });

    // Re-open Create group dialog and test Matrix generator mode
    fireEvent.click(screen.getByRole("button", { name: "Create group" }));
    const matrixDialog = await screen.findByRole("dialog", {
      name: "Create academic group",
    });

    // Toggle to Matrix generator mode
    fireEvent.click(
      within(matrixDialog).getByRole("button", { name: "Matrix generator" }),
    );

    // Pre-filled fixed tiers preserve Engineering, 2026-2030, and empty/(None) specialization
    expect(
      within(matrixDialog).getByRole("combobox", { name: "College" }),
    ).toHaveValue("Engineering");
    expect(
      within(matrixDialog).getByRole("combobox", {
        name: /Specialization/i,
      }),
    ).toHaveValue("");

    // Switch Branch and Division to Varying
    fireEvent.click(
      within(matrixDialog).getByRole("button", { name: "Branch varying" }),
    );
    fireEvent.click(
      within(matrixDialog).getByRole("button", { name: "Division varying" }),
    );

    const branchValuesInput =
      within(matrixDialog).getByLabelText(/Branch values/i);
    const divisionValuesInput =
      within(matrixDialog).getByLabelText(/Division values/i);

    fireEvent.change(branchValuesInput, {
      target: { value: "CSE, ECE, ME" },
    });
    fireEvent.change(divisionValuesInput, {
      target: { value: "A, B" },
    });

    expect(
      within(matrixDialog).getByText(/6 cohorts to generate/i),
    ).toBeInTheDocument();

    // Exceed 200 combinations -> inline error and 0 batch-create POST calls
    const overLimitDivisions = Array.from(
      { length: 68 },
      (_, idx) => `D${idx + 1}`,
    ).join(", ");
    fireEvent.change(divisionValuesInput, {
      target: { value: overLimitDivisions },
    });

    expect(
      within(matrixDialog).getByText(
        /Matrix generator supports at most 200 combinations per batch \(currently 204\)\./i,
      ),
    ).toBeInTheDocument();

    const submitButton = within(matrixDialog).getByRole("button", {
      name: /Generate/i,
    });
    fireEvent.click(submitButton);
    expect(batchCreateCalls).toHaveLength(0);

    // Back under limit (3 x 2 = 6) and submit
    fireEvent.change(divisionValuesInput, {
      target: { value: "A, B" },
    });
    fireEvent.change(within(matrixDialog).getByLabelText("Effective from"), {
      target: { value: "2026-07-01" },
    });

    fireEvent.click(
      within(matrixDialog).getByRole("button", { name: /Generate 6 groups/i }),
    );

    await waitFor(() => {
      expect(batchCreateCalls).toHaveLength(1);
    });
    expect(batchCreateCalls[0].body).toEqual({
      fixed_tiers: {
        college: "Engineering",
        specialization: null,
        batch: "2026-2030",
      },
      varying_tiers: {
        branch: ["CSE", "ECE", "ME"],
        division: ["A", "B"],
      },
      effective_from: "2026-07-01",
      effective_to: null,
    });
  });

  it("syncs PrefixFilterBar to URL search params with OPEN default, supports Add remaining / Replace basket, and keeps Import/Create enabled at 0 matches", async () => {
    const group3: AcademicGroup = {
      ...GROUP_2,
      id: "grp-3",
      anchor_id: "ag-3",
      slug: "arts-2025-ag-3",
      label: "Arts / 2025",
      canonical_key: "arts|2025",
      tiers: { college: "Arts", batch: "2025" },
    };
    const allGroups = [GROUP_1, GROUP_2, group3];
    const requestedLifecycles: Array<string | null> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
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
              none_count: 0,
              values: ["Engineering", "Arts"],
              value_counts: { Engineering: 2, Arts: 1 },
            },
            {
              key: "batch",
              label: "Batch",
              position: 2,
              is_required: true,
              has_none: false,
              none_count: 0,
              values: ["2024", "2025", "2099"],
              value_counts: { "2024": 1, "2025": 2, "2099": 0 },
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        requestedLifecycles.push(url.searchParams.get("lifecycle"));
        const tierParams = url.searchParams.getAll("tier");
        const collegeFilter = tierParams
          .find((t) => t.startsWith("college:"))
          ?.split(":")[1];
        const batchFilter = tierParams
          .find((t) => t.startsWith("batch:"))
          ?.split(":")[1];
        const filtered = allGroups.filter((g) => {
          if (collegeFilter && g.tiers.college !== collegeFilter) return false;
          if (batchFilter && g.tiers.batch !== batchFilter) return false;
          return true;
        });
        return jsonResponse({ items: filtered, total_count: filtered.length });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(
      () => {
        expect(
          screen.getByRole("link", { name: "Engineering / 2024" }),
        ).toBeInTheDocument();
      },
      { timeout: 3000 },
    );

    // Default lifecycle is OPEN
    expect(requestedLifecycles).toContain("OPEN");
    expect(screen.getByRole("button", { name: "Open" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );

    // Stage GROUP_1 via row checkbox, then check "3 matching (1 already in basket)"
    fireEvent.click(
      screen.getByRole("checkbox", { name: "Select Engineering / 2024" }),
    );
    expect(
      screen.getByText("3 matching (1 already in basket)"),
    ).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", { name: "Add remaining 2 to basket" }),
    );
    const basket = screen.getByRole("complementary", {
      name: "Selection basket",
    });
    expect(basket).toHaveTextContent("2025");
    expect(basket).toHaveTextContent("Engineering");
    expect(basket).toHaveTextContent("Arts");

    // Filter to College=Engineering -> Replace basket with 2
    const collegeCombo = screen.getByRole("combobox", { name: "College" });
    fireEvent.click(collegeCombo);
    fireEvent.click(await screen.findByRole("option", { name: "Engineering" }));

    await waitFor(() => {
      expect(
        screen.getByText("2 matching (2 already in basket)"),
      ).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "Replace basket with 2" }),
    );
    expect(basket).not.toHaveTextContent("Arts / 2025");

    // Import into this prefix builds /imports?tier=college%3AEngineering and stays enabled at 0 results
    const batchCombo = screen.getByRole("combobox", { name: "Batch" });
    fireEvent.click(batchCombo);
    fireEvent.click(await screen.findByRole("option", { name: "2099" }));

    await waitFor(() => {
      expect(
        screen.getByText("No academic groups match the current filters."),
      ).toBeInTheDocument();
    });

    const importLink = screen.getByRole("link", {
      name: "Import into this prefix",
    });
    expect(importLink).toHaveAttribute(
      "href",
      "/imports?tier=batch%3A2099&tier=college%3AEngineering",
    );
    expect(
      screen.getByRole("button", { name: "Create in this prefix" }),
    ).toBeEnabled();
  });

  it("causes 0 stale async overwrites during rapid 5-click tier changes via reactive React Query reconciliation", async () => {
    const slowResolver: { current: ((res: Response) => void) | null } = {
      current: null,
    };
    let tierOptionsCallCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse(HIERARCHY);
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        tierOptionsCallCount += 1;
        const tiers = url.searchParams.getAll("tier");
        // Delay the second call (first click: Engineering) so it resolves AFTER later clicks
        if (tierOptionsCallCount === 2 && !slowResolver.current) {
          return new Promise<Response>((resolve) => {
            slowResolver.current = resolve;
          });
        }
        const isArts = tiers.some((t) => t === "college:Arts");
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
              key: "batch",
              label: "Batch",
              position: 2,
              is_required: true,
              has_none: false,
              values: isArts ? ["2025"] : ["2024", "2025"],
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [GROUP_1, GROUP_2], total_count: 2 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const collegeCombo = await screen.findByRole("combobox", {
      name: "College",
    });
    const batchCombo = screen.getByRole("combobox", { name: "Batch" });

    // Rapid 5-click sequence: select Batch=2024, then rapidly toggle College 4 times ending on Arts
    fireEvent.click(batchCombo);
    fireEvent.click(await screen.findByRole("option", { name: "2024" }));

    fireEvent.click(collegeCombo);
    fireEvent.click(await screen.findByRole("option", { name: "Engineering" }));
    fireEvent.click(collegeCombo);
    fireEvent.click(await screen.findByRole("option", { name: "Arts" }));
    fireEvent.click(collegeCombo);
    fireEvent.click(await screen.findByRole("option", { name: "Engineering" }));
    fireEvent.click(collegeCombo);
    fireEvent.click(await screen.findByRole("option", { name: "Arts" }));

    // Resolve the slow earlier response (Engineering) AFTER the 5th click (Arts)
    if (slowResolver.current) {
      slowResolver.current(
        jsonResponse({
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
              key: "batch",
              label: "Batch",
              position: 2,
              is_required: true,
              has_none: false,
              values: ["2024", "2025"],
            },
          ],
        }),
      );
    }

    await waitFor(() => {
      expect(collegeCombo).toHaveValue("Arts");
      expect(batchCombo).toHaveValue("");
    });
  });

  it("collapses combobox grid for STUDENT with <= 8 unfiltered cohorts", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(
          makeAdmin({
            id: "stu-1",
            name: "Maya Student",
            roles: ["STUDENT"],
            active_role: "STUDENT",
          }),
        );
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
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [GROUP_1, GROUP_2], total_count: 2 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(
      () => {
        expect(
          screen.getByRole("link", { name: "Engineering / 2024" }),
        ).toBeInTheDocument();
      },
      { timeout: 3000 },
    );

    expect(
      screen.queryByRole("combobox", { name: "College" }),
    ).not.toBeInTheDocument();
  });

  it("embeds PrefixFilterBar in compact mode inside SessionsPage StartSessionDialog for FACULTY", async () => {
    const academicGroupQueries: Array<{
      tier: string[];
      lifecycle: string | null;
    }> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(
          makeAdmin({
            id: "fac-1",
            name: "Prof. Nair",
            roles: ["FACULTY"],
            active_role: "FACULTY",
          }),
        );
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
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
              values: ["Engineering", "Arts"],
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
        academicGroupQueries.push({
          tier: url.searchParams.getAll("tier"),
          lifecycle: url.searchParams.get("lifecycle"),
        });
        return jsonResponse({ items: [GROUP_1, GROUP_2], total_count: 2 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions?start=1"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const dialog = await screen.findByRole("dialog", {
      name: "Start session",
    });

    const collegeCombo = await within(dialog).findByRole("combobox", {
      name: "College",
    });
    expect(collegeCombo).toBeInTheDocument();
    expect(
      within(dialog).getByRole("combobox", { name: "Batch" }),
    ).toBeInTheDocument();
    expect(
      within(dialog).queryByRole("group", { name: "Lifecycle" }),
    ).not.toBeInTheDocument();

    fireEvent.click(collegeCombo);
    fireEvent.click(
      within(dialog).getByRole("option", { name: "Engineering" }),
    );

    await waitFor(() => {
      expect(
        academicGroupQueries.some(
          (q) =>
            q.lifecycle === "OPEN" && q.tier.includes("college:Engineering"),
        ),
      ).toBe(true);
    });
  });

  it("supports Export active roster CSV, Promote this cohort, and ?role=STUDENT / ?role=GUEST_INSTRUCTOR on GroupDetailPage", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-detail-1",
    );

    const detail: AcademicGroupDetail = {
      ...GROUP_1,
      instructors: [],
      subjects: [],
    };

    const peopleRolesRequested: Array<string | null> = [];
    let csvExported = false;
    const createObjectUrlMock = vi
      .spyOn(URL, "createObjectURL")
      .mockReturnValue("blob:active-roster");
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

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
      if (
        url.pathname === `/api/v1/academic-groups/${GROUP_1.slug}/roster.csv` &&
        req.method === "GET"
      ) {
        csvExported = true;
        return new Response("enrollment_number,email,name\n", {
          status: 200,
          headers: {
            "Content-Type": "text/csv; charset=utf-8",
            "Content-Disposition": 'attachment; filename="roster.csv"',
          },
        });
      }
      if (url.pathname === "/api/v1/people" && req.method === "GET") {
        peopleRolesRequested.push(url.searchParams.get("role"));
        return jsonResponse({ items: [] });
      }
      if (
        url.pathname === "/api/v1/academic-hierarchy" &&
        req.method === "GET"
      ) {
        return jsonResponse({
          locked: false,
          levels: [
            {
              key: "batch",
              label: "Batch",
              position: 1,
              is_required: true,
              tier_role: "INTAKE",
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
              source_group: GROUP_1,
              target_canonical_key: GROUP_1.canonical_key,
              target_label: GROUP_1.label,
              target_status: "INVALID",
              active_student_count: 0,
              eligible_count: 0,
              excluded_count: 0,
              error_code: "ALREADY_IN_TARGET_GROUP",
            },
          ],
          auto_create_groups: [],
          ineligible_students: [],
          totals: { cohorts: 1, eligible: 0, excluded: 0, ineligible: 0 },
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={[`/groups/${GROUP_1.slug}`]}>
        <AppShell />
      </MemoryRouter>,
    );

    const exportBtn = await screen.findByRole("button", {
      name: "Export active roster CSV",
    });
    fireEvent.click(exportBtn);
    await waitFor(() => {
      expect(csvExported).toBe(true);
    });
    expect(createObjectUrlMock).toHaveBeenCalled();

    // Open Roster -> Place student to verify ?role=STUDENT
    fireEvent.click(screen.getByRole("tab", { name: /Roster/i }));
    fireEvent.click(
      await screen.findByRole("button", { name: "Place student" }),
    );
    await waitFor(() => {
      expect(peopleRolesRequested).toContain("STUDENT");
    });
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    // Open Instructors -> Assign guest instructor to verify ?role=GUEST_INSTRUCTOR
    fireEvent.click(screen.getByRole("tab", { name: /Instructors/i }));
    fireEvent.click(
      await screen.findByRole("button", { name: "Assign guest instructor" }),
    );
    await waitFor(() => {
      expect(peopleRolesRequested).toContain("GUEST_INSTRUCTOR");
    });
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    // Click Promote this cohort to open SummaryGateModal in promote-cohorts mode
    fireEvent.click(
      screen.getByRole("button", { name: "Promote this cohort" }),
    );
    const dialog = await screen.findByRole("dialog");
    expect(
      within(dialog).getByRole("heading", { name: "Promote cohorts" }),
    ).toBeInTheDocument();

    vi.unstubAllGlobals();
  });

  it("paginates /groups past 200 cohorts and fetches all pages for Add all matching", async () => {
    window.sessionStorage.clear();
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-pag",
    );
    const admin = makeAdmin();
    const allGroups: AcademicGroup[] = Array.from({ length: 245 }, (_, i) => ({
      id: `grp-pag-${i + 1}`,
      anchor_id: `ag-pag-${i + 1}`,
      slug: `eng-2026-ag-pag-${i + 1}`,
      label: `Engineering / Cohort ${String(i + 1).padStart(3, "0")}`,
      canonical_key: `engineering|${i + 1}`,
      tiers: { college: "Engineering", batch: "2026" },
      effective_from: "2026-07-01",
      effective_to: null,
      closed_at: null,
      active_student_count: 0,
      lifecycle_state: "OPEN",
      created_at: "2026-07-01T00:00:00Z",
      updated_at: "2026-07-01T00:00:00Z",
    }));

    const requestedOffsets: number[] = [];
    const requestedLimits: number[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(admin);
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
              values: ["2026"],
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        const limit = Number(url.searchParams.get("limit") ?? "200");
        const offset = Number(url.searchParams.get("offset") ?? "0");
        requestedLimits.push(limit);
        requestedOffsets.push(offset);
        return jsonResponse({
          items: allGroups.slice(offset, offset + limit),
          total_count: allGroups.length,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    expect(await screen.findByText("245 groups")).toBeInTheDocument();
    expect(
      screen.getByText("Showing 1–200 of 245 groups (Page 1 of 2)"),
    ).toBeInTheDocument();
    expect(requestedLimits).toContain(200);
    expect(requestedOffsets).toContain(0);

    fireEvent.click(screen.getByRole("button", { name: "Next" }));

    expect(
      await screen.findByText("Showing 201–245 of 245 groups (Page 2 of 2)"),
    ).toBeInTheDocument();
    expect(requestedOffsets).toContain(200);

    fireEvent.click(screen.getByRole("button", { name: "Add all matching" }));

    await waitFor(() => {
      expect(requestedLimits).toContain(500);
      expect(
        within(
          screen.getByRole("complementary", { name: "Selection basket" }),
        ).getAllByText("245").length,
      ).toBeGreaterThanOrEqual(1);
      expect(
        screen.getByRole("button", { name: "Replace basket with 245" }),
      ).toBeInTheDocument();
    });

    window.sessionStorage.clear();
  });

  it("displays active_student_count, CLOSED remainder warning badge, URL-synced has_active_students filter, and forwards it to fetchAllAcademicGroups", async () => {
    window.sessionStorage.clear();
    const closedWithStudents: AcademicGroup = {
      ...GROUP_1,
      id: "grp-closed-rem",
      anchor_id: "ag-rem",
      slug: "eng-2023-ag-rem",
      label: "Engineering / 2023",
      canonical_key: "engineering|2023",
      tiers: { college: "Engineering", batch: "2023" },
      effective_from: "2023-07-01",
      effective_to: "2026-02-01",
      closed_at: "2026-02-01T00:00:00Z",
      active_student_count: 5,
      lifecycle_state: "CLOSED",
    };
    const openEmpty: AcademicGroup = {
      ...GROUP_2,
      active_student_count: 0,
      lifecycle_state: "OPEN",
    };
    const paginatedClosed: AcademicGroup[] = Array.from(
      { length: 210 },
      (_, i) => ({
        ...closedWithStudents,
        id: `grp-rem-${i + 1}`,
        anchor_id: `ag-rem-${i + 1}`,
        slug: `eng-2023-ag-rem-${i + 1}`,
        label: `Engineering / Rem ${i + 1}`,
      }),
    );

    const requestedHasActive: Array<string | null> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeAdmin());
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse(HIERARCHY);
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        const hasActive = url.searchParams.get("has_active_students");
        requestedHasActive.push(hasActive);
        if (hasActive === "true") {
          const limit = Number(url.searchParams.get("limit") ?? "200");
          const offset = Number(url.searchParams.get("offset") ?? "0");
          return jsonResponse({
            items: paginatedClosed.slice(offset, offset + limit),
            total_count: paginatedClosed.length,
          });
        }
        return jsonResponse({
          items: [closedWithStudents, openEmpty],
          total_count: 2,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups?lifecycle=ALL"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Engineering / 2023" }),
      ).toBeInTheDocument();
    });

    const closedRow = screen
      .getByRole("link", { name: "Engineering / 2023" })
      .closest("tr");
    if (!closedRow) {
      throw new Error("Expected closed group row");
    }
    expect(within(closedRow).getByText("5")).toBeInTheDocument();
    expect(
      within(closedRow).getByText(/Active students remain/i),
    ).toBeInTheDocument();

    // Toggle URL-synced has_active_students filter
    const hasActiveCheckbox = screen.getByRole("checkbox", {
      name: "Has active students",
    });
    fireEvent.click(hasActiveCheckbox);

    await waitFor(() => {
      expect(requestedHasActive).toContain("true");
      expect(screen.getByText("210 groups")).toBeInTheDocument();
    });

    // Add all matching on >200 paginated filtered list forwards has_active_students=true to fetchAllAcademicGroups
    requestedHasActive.length = 0;
    fireEvent.click(screen.getByRole("button", { name: "Add all matching" }));
    await waitFor(() => {
      expect(requestedHasActive).toContain("true");
    });

    // Reset filters clears has_active_students
    fireEvent.click(
      screen.getByRole("checkbox", { name: "Has active students" }),
    );
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Engineering / 2025" }),
      ).toBeInTheDocument();
    });
    window.sessionStorage.clear();
  });

  it("supports per-group Edit/Reopen/Close modal via PATCH /academic-groups/{slug} (ADMIN/MANAGEMENT only) and workspace-summary business_today defaults", async () => {
    window.sessionStorage.clear();
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-edit-grp",
    );

    let currentRole: "ADMIN" | "FACULTY" = "ADMIN";
    const closedExpiredGroup: AcademicGroup = {
      ...GROUP_1,
      id: "grp-closed-exp",
      anchor_id: "ag-exp",
      slug: "eng-2023-ag-exp",
      label: "Engineering / 2023",
      effective_from: "2023-07-01",
      effective_to: "2026-02-01",
      closed_at: "2026-02-01T00:00:00Z",
      active_student_count: 2,
      lifecycle_state: "CLOSED",
    };
    const openGroup: AcademicGroup = {
      ...GROUP_2,
      effective_from: "2026-03-15",
      effective_to: null,
      closed_at: null,
      active_student_count: 1,
      lifecycle_state: "OPEN",
    };

    const patchCalls: Array<{
      slug: string;
      body: Record<string, unknown>;
      csrf: string | null;
    }> = [];
    let workspaceSummaryCalls = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(
          makeAdmin({ roles: [currentRole], active_role: currentRole }),
        );
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        workspaceSummaryCalls += 1;
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse(HIERARCHY);
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({
          items: [closedExpiredGroup, openGroup],
          total_count: 2,
        });
      }
      if (
        url.pathname.startsWith("/api/v1/academic-groups/") &&
        req.method === "PATCH"
      ) {
        const slug = url.pathname.split("/").pop() ?? "";
        const body = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        patchCalls.push({
          slug,
          body,
          csrf: req.headers.get("X-CSRF-Token"),
        });
        const target =
          slug === closedExpiredGroup.slug ? closedExpiredGroup : openGroup;
        return jsonResponse({
          ...target,
          lifecycle_state: body.close_now ? "CLOSED" : "OPEN",
          effective_to: body.clear_effective_to ? null : target.effective_to,
          closed_at: body.clear_closed_at ? null : "2026-03-15T12:00:00Z",
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={["/groups?lifecycle=ALL"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Edit Engineering / 2023" }),
      ).toBeInTheDocument();
    });

    // CreateGroupDialog defaults effective_from to business_today (2026-03-15)
    fireEvent.click(screen.getByRole("button", { name: "Create group" }));
    const createDialog = await screen.findByRole("dialog", {
      name: "Create academic group",
    });
    expect(within(createDialog).getByLabelText("Effective from")).toHaveValue(
      "2026-03-15",
    );
    fireEvent.click(
      within(createDialog).getByRole("button", { name: "Cancel" }),
    );

    // Reopen CLOSED group with stale effective_to <= business_today defaults clear_effective_to=true
    fireEvent.click(
      screen.getByRole("button", { name: "Edit Engineering / 2023" }),
    );
    let editDialog = await screen.findByRole("dialog");
    const reopenCheckbox = within(editDialog).getByRole("checkbox", {
      name: /Reopen group/i,
    });
    fireEvent.click(reopenCheckbox);
    const clearEffectiveToCheckbox = within(editDialog).getByRole("checkbox", {
      name: /Clear effective end date/i,
    });
    expect(clearEffectiveToCheckbox).toBeChecked();

    const summaryCountBefore = workspaceSummaryCalls;
    fireEvent.click(
      within(editDialog).getByRole("button", { name: "Save changes" }),
    );

    await waitFor(() => {
      expect(patchCalls).toHaveLength(1);
    });
    expect(patchCalls[0]).toEqual({
      slug: closedExpiredGroup.slug,
      body: {
        clear_closed_at: true,
        clear_effective_to: true,
      },
      csrf: "csrf-edit-grp",
    });
    await waitFor(() => {
      expect(workspaceSummaryCalls).toBeGreaterThan(summaryCountBefore);
    });

    // Close OPEN group immediately via close_now: true
    fireEvent.click(
      screen.getByRole("button", { name: "Edit Engineering / 2025" }),
    );
    editDialog = await screen.findByRole("dialog");
    fireEvent.click(
      within(editDialog).getByRole("checkbox", {
        name: /Close immediately/i,
      }),
    );
    fireEvent.click(
      within(editDialog).getByRole("button", { name: "Save changes" }),
    );

    await waitFor(() => {
      expect(patchCalls).toHaveLength(2);
    });
    expect(patchCalls[1]).toEqual({
      slug: openGroup.slug,
      body: {
        close_now: true,
      },
      csrf: "csrf-edit-grp",
    });

    // FACULTY must not see Edit buttons
    unmount();
    currentRole = "FACULTY";
    render(
      <MemoryRouter initialEntries={["/groups?lifecycle=ALL"]}>
        <AppShell />
      </MemoryRouter>,
    );
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Engineering / 2023" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("button", { name: /Edit Engineering/i }),
    ).not.toBeInTheDocument();
  });
});
