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
  CurrentPersonResponse,
  TeachingSessionSummary,
} from "../api/client";

function makePerson(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "11111111-1111-1111-1111-111111111111",
    name: "Prof. Rao",
    email: "rao@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["FACULTY"],
    active_role: "FACULTY",
    has_password: true,
    google_linked: true,
    enrollment_number: null,
    employee_id: "EMP-101",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 1,
    special_group_count: 1,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
    ...overrides,
  };
}

function makeSession(
  overrides: Partial<TeachingSessionSummary> = {},
): TeachingSessionSummary {
  return {
    id: "sess-1",
    anchor_id: "TS-101",
    slug: "graph-algorithms-live",
    title: "Graph Algorithms Live",
    group_type: "ACADEMIC",
    subject_id: "sub-1",
    subject_code: "CS301",
    subject_name: "Algorithms",
    instructor_id: "11111111-1111-1111-1111-111111111111",
    instructor_name: "Prof. Rao",
    lifecycle_state: "ENDED",
    started_at: "2026-12-05T08:00:00Z",
    created_at: "2026-12-05T08:00:00Z",
    updated_at: "2026-12-05T08:00:00Z",
    groups: [
      {
        id: "grp-1",
        anchor_id: "AG-1",
        slug: "btech-cs-s5",
        name: "BTech CS S5",
        group_type: "ACADEMIC",
      },
    ],
    ...overrides,
  };
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe("SessionsPage list, calendar, pagination, and SPECIAL subject picker", () => {
  it("renders read-only /sessions for STUDENT without Start session button or Last 30 days chip", async () => {
    const student = makePerson({
      id: "stu-1",
      name: "Student Maya",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      enrollment_number: "ENR-101",
      employee_id: null,
    });

    const seenQueries: URLSearchParams[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(student);
      }
      if (url.pathname === "/api/v1/sessions") {
        seenQueries.push(url.searchParams);
        return jsonResponse({
          items: [
            makeSession({
              id: "sess-stu-1",
              slug: "stu-session-1",
              title: "Data Structures Lecture",
            }),
          ],
          total_count: 1,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions"]}>
        <AppShell />
      </MemoryRouter>,
    );

    expect(
      await screen.findByRole(
        "link",
        { name: "Data Structures Lecture" },
        { timeout: 3000 },
      ),
    ).toHaveAttribute("href", "/sessions/stu-session-1");
    expect(
      screen.queryByRole("button", { name: "Start session" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("Last 30 days")).not.toBeInTheDocument();
    expect(seenQueries.some((p) => p.has("from"))).toBe(false);
    expect(seenQueries.some((p) => p.get("limit") === "100")).toBe(true);
  });

  it("defaults staff List view to Last 30 days chip, clears to All dates, and paginates with limit=100 and offset", async () => {
    const faculty = makePerson({ active_role: "FACULTY" });
    const sessionRequests: Array<{
      from: string | null;
      limit: string | null;
      offset: string | null;
    }> = [];

    const page1Sessions = Array.from({ length: 100 }, (_, i) =>
      makeSession({
        id: `s-${i}`,
        slug: `s-${i}`,
        title: `Session Item ${i + 1}`,
      }),
    );
    const page2Sessions = [
      makeSession({
        id: "s-101",
        slug: "s-101",
        title: "Session Item 101",
      }),
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/sessions") {
        const offset = url.searchParams.get("offset");
        sessionRequests.push({
          from: url.searchParams.get("from"),
          limit: url.searchParams.get("limit"),
          offset,
        });
        if (offset === "100") {
          return jsonResponse({ items: page2Sessions, total_count: 101 });
        }
        return jsonResponse({ items: page1Sessions, total_count: 101 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions"]}>
        <AppShell />
      </MemoryRouter>,
    );

    expect(
      await screen.findByText("Showing 1–100 of 101 sessions"),
    ).toBeInTheDocument();
    expect(screen.getByText("Last 30 days")).toBeInTheDocument();
    expect(sessionRequests[0]?.from).toBeTruthy();
    expect(sessionRequests[0]?.limit).toBe("100");

    // Next page advances offset to 100
    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(
      await screen.findByRole("link", { name: "Session Item 101" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Showing 101–101 of 101 sessions"),
    ).toBeInTheDocument();

    // Clear "Last 30 days" chip via "All dates"
    fireEvent.click(screen.getByRole("button", { name: /All dates/i }));
    await waitFor(() => {
      expect(screen.queryByText("Last 30 days")).not.toBeInTheDocument();
      expect(
        sessionRequests.some((r) => r.from === null && r.offset === "0"),
      ).toBe(true);
    });
  });

  it("supports List | Calendar toggle, Month/Week switcher, IANA tz fallback, Day Drawer (>200 banner), and View day in List CTA", async () => {
    const origResolvedOptions = Intl.DateTimeFormat.prototype.resolvedOptions;
    vi.spyOn(
      Intl.DateTimeFormat.prototype,
      "resolvedOptions",
    ).mockImplementation(function mockResolved(this: Intl.DateTimeFormat) {
      const base = origResolvedOptions.call(this);
      return { ...base, timeZone: "Local" };
    });

    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date("2026-12-10T12:00:00Z"));

    const admin = makePerson({
      id: "adm-1",
      roles: ["ADMIN"],
      active_role: "ADMIN",
    });

    const calendarSummaryUrls: URLSearchParams[] = [];
    const sessionListUrls: URLSearchParams[] = [];

    const daySessions = Array.from({ length: 200 }, (_, idx) =>
      makeSession({
        id: `day-sess-${idx}`,
        slug: `day-sess-${idx}`,
        title: `Peak Day Session ${idx + 1}`,
        started_at: "2026-12-05T08:00:00Z",
      }),
    );

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(admin);
      }
      if (url.pathname === "/api/v1/sessions/calendar-summary") {
        calendarSummaryUrls.push(url.searchParams);
        return jsonResponse({
          days: [
            { date: "2026-12-05", total_count: 245, live_count: 2 },
            { date: "2026-12-10", total_count: 3, live_count: 0 },
          ],
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        sessionListUrls.push(url.searchParams);
        if (url.searchParams.get("limit") === "200") {
          return jsonResponse({
            items: daySessions,
            total_count: 245,
          });
        }
        return jsonResponse({
          items: [daySessions[0]],
          total_count: 245,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await screen.findByRole("heading", { name: "Teaching sessions" });

    // Switch to Calendar view
    fireEvent.click(screen.getByRole("button", { name: "Calendar" }));

    await waitFor(() => {
      expect(calendarSummaryUrls.length).toBeGreaterThan(0);
    });
    // "Local" timeZone falls back to "UTC"
    expect(calendarSummaryUrls[0]?.get("tz")).toBe("UTC");

    // Peak day button shows 245 sessions & 2 live
    const dayButton = await screen.findByRole("button", {
      name: /2026-12-05.*245 sessions/i,
    });
    expect(dayButton).toHaveTextContent("245");
    expect(dayButton).toHaveTextContent("2 live");

    // Switch to Week view and back to Month view
    fireEvent.click(screen.getByRole("button", { name: "Week" }));
    await waitFor(() => {
      expect(calendarSummaryUrls.length).toBeGreaterThanOrEqual(2);
    });
    fireEvent.click(screen.getByRole("button", { name: "Month" }));

    // Click peak day -> opens Day Drawer querying [dayStart, dayEnd) with limit=200
    const peakButton = await screen.findByRole("button", {
      name: /2026-12-05.*245 sessions/i,
    });
    fireEvent.click(peakButton);

    expect(await screen.findByText("Showing 200 of 245")).toBeInTheDocument();
    const drawerQuery = sessionListUrls.find((p) => p.get("limit") === "200");
    expect(drawerQuery?.get("from")).toBe("2026-12-05T00:00:00.000Z");
    expect(drawerQuery?.get("to")).toBe("2026-12-06T00:00:00.000Z");

    // Clicking "View day in List" switches to List view filtered to 2026-12-05
    fireEvent.click(screen.getByRole("button", { name: "View day in List" }));

    await waitFor(() => {
      expect(screen.queryByText("Showing 200 of 245")).not.toBeInTheDocument();
      const filteredListQuery = sessionListUrls.find(
        (p) =>
          p.get("limit") === "100" &&
          p.get("from") === "2026-12-05T00:00:00.000Z" &&
          p.get("to") === "2026-12-06T00:00:00.000Z",
      );
      expect(filteredListQuery).toBeDefined();
    });
  });

  it("allows GUEST_INSTRUCTOR to pick an optional Subject via ?for_session_start=true on SPECIAL while keeping /subjects hidden", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-guest-special",
    );

    const guest = makePerson({
      id: "guest-1",
      name: "Dr. Guest",
      roles: ["GUEST_INSTRUCTOR"],
      active_role: "GUEST_INSTRUCTOR",
    });

    const subjectQueries: string[] = [];
    let createdBody: Record<string, unknown> | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(guest);
      }
      if (url.pathname === "/api/v1/sessions" && req.method === "GET") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      if (url.pathname === "/api/v1/special-groups") {
        return jsonResponse({
          items: [
            {
              id: "sg-1",
              anchor_id: "SG-1",
              slug: "ai-guild",
              name: "AI Guild",
              description: "Workshop",
              lifecycle_state: "OPEN",
              effective_from: "2026-01-01",
              effective_to: null,
              closed_at: null,
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
          total_count: 1,
        });
      }
      if (url.pathname === "/api/v1/subjects") {
        subjectQueries.push(url.search);
        return jsonResponse({
          items: [
            {
              id: "sub-special-1",
              subject_code: "AI401",
              name: "Applied ML",
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
          total_count: 1,
        });
      }
      if (url.pathname === "/api/v1/sessions" && req.method === "POST") {
        createdBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return jsonResponse(
          {
            ...makeSession({
              id: "sess-sp-1",
              slug: "ai-guild-workshop",
              title: "AI Guild Kickoff",
              group_type: "SPECIAL",
              subject_id: "sub-special-1",
              subject_code: "AI401",
              subject_name: "Applied ML",
              instructor_id: "guest-1",
              instructor_name: "Dr. Guest",
              lifecycle_state: "LIVE",
            }),
            text_blocks: [],
            material_sections: [],
          },
          201,
        );
      }
      if (url.pathname === "/api/v1/sessions/ai-guild-workshop") {
        return jsonResponse({
          ...makeSession({
            id: "sess-sp-1",
            slug: "ai-guild-workshop",
            title: "AI Guild Kickoff",
            group_type: "SPECIAL",
            subject_id: "sub-special-1",
            subject_code: "AI401",
            subject_name: "Applied ML",
            instructor_id: "guest-1",
            instructor_name: "Dr. Guest",
            lifecycle_state: "LIVE",
          }),
          text_blocks: [],
          material_sections: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions?start=1&group_type=SPECIAL"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const dialog = await screen.findByRole("dialog", {
      name: "Start session",
    });

    // /subjects stays hidden from GUEST_INSTRUCTOR sidebar
    const sidebar = screen.getByRole("complementary", {
      name: "Primary navigation",
    });
    expect(sidebar).not.toHaveTextContent("Subjects");

    await waitFor(() => {
      expect(subjectQueries).toContain("?for_session_start=true");
    });

    fireEvent.change(within(dialog).getByLabelText("Session title"), {
      target: { value: "AI Guild Kickoff" },
    });

    const groupCombo = within(dialog).getByRole("combobox", {
      name: "Participating OPEN special groups",
    });
    fireEvent.click(groupCombo);
    fireEvent.click(
      await within(dialog).findByRole("option", { name: "AI Guild" }),
    );

    const subjectCombo = within(dialog).getByRole("combobox", {
      name: /Subject/i,
    });
    fireEvent.click(subjectCombo);
    fireEvent.click(
      await within(dialog).findByRole("option", { name: /AI401 — Applied ML/ }),
    );

    const submitButtons = within(dialog).getAllByRole("button", {
      name: "Start session",
    });
    fireEvent.click(submitButtons[submitButtons.length - 1]);

    await waitFor(() => {
      expect(createdBody).toEqual({
        title: "AI Guild Kickoff",
        group_type: "SPECIAL",
        subject_id: "sub-special-1",
        special_group_ids: ["sg-1"],
      });
    });
  });

  it("shows truncation banner and /sessions link on GroupSubjectPage when total_count > items.length", async () => {
    const student = makePerson({
      id: "stu-1",
      name: "Student Maya",
      roles: ["STUDENT"],
      active_role: "STUDENT",
    });

    let capturedSessionQuery = "";

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(student);
      }
      if (url.pathname === "/api/v1/academic-groups/btech-cs-s5") {
        return jsonResponse({
          id: "grp-1",
          anchor_id: "AG-1",
          slug: "btech-cs-s5",
          label: "BTech CS S5",
          tiers: { branch: "CSE" },
          effective_from: "2026-01-01",
          effective_to: null,
          closed_at: null,
          active_student_count: 10,
          lifecycle_state: "OPEN",
          created_at: "2026-01-01T00:00:00Z",
          subjects: [
            {
              id: "sub-1",
              subject_code: "CS301",
              name: "Algorithms",
              mapped_at: "2026-01-02T00:00:00Z",
            },
          ],
          instructors: [],
        });
      }
      if (url.pathname === "/api/v1/subjects") {
        return jsonResponse({
          items: [
            {
              id: "sub-1",
              subject_code: "CS301",
              name: "Algorithms",
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        capturedSessionQuery = url.search;
        return jsonResponse({
          items: [makeSession({ id: "s1", slug: "s1", title: "Session 1" })],
          total_count: 230,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups/btech-cs-s5/subjects/CS301"]}>
        <AppShell />
      </MemoryRouter>,
    );

    expect(
      await screen.findByText(/Showing 1 of 230 teaching sessions/i),
    ).toBeInTheDocument();
    expect(capturedSessionQuery).toContain("limit=200");
    expect(
      screen.getByRole("link", { name: "View all in Sessions" }),
    ).toHaveAttribute("href", "/sessions");
  });

  it("shows optional Sub-batch picker in StartSessionDialog only when 1 ACADEMIC group is selected and resets on adding a 2nd group", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-acad-sb",
    );

    const faculty = makePerson({ active_role: "FACULTY" });
    let createdBody: Record<string, unknown> | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/sessions" && req.method === "GET") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse({
          levels: [
            { level_order: 1, key: "batch", label: "Batch", tier_role: "NONE" },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({
          items: [
            {
              id: "grp-1",
              anchor_id: "AG-1",
              slug: "btech-cs-s5",
              label: "BTech CS S5",
              canonical_key: "btech-cs-s5",
              tiers: { batch: "2024" },
              effective_from: "2026-01-01",
              effective_to: null,
              closed_at: null,
              active_student_count: 20,
              lifecycle_state: "OPEN",
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
            {
              id: "grp-2",
              anchor_id: "AG-2",
              slug: "btech-it-s5",
              label: "BTech IT S5",
              canonical_key: "btech-it-s5",
              tiers: { batch: "2024" },
              effective_from: "2026-01-01",
              effective_to: null,
              closed_at: null,
              active_student_count: 20,
              lifecycle_state: "OPEN",
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
          ],
          total_count: 2,
        });
      }
      if (url.pathname === "/api/v1/academic-groups/btech-cs-s5/sub-batches") {
        return jsonResponse({
          items: [
            {
              id: "sb-1",
              academic_group_id: "grp-1",
              anchor_id: "SB-1",
              name: "A1",
              active_student_count: 10,
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/subjects") {
        return jsonResponse({
          items: [
            {
              id: "sub-1",
              subject_code: "CS301",
              name: "Algorithms",
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
          total_count: 1,
        });
      }
      if (url.pathname === "/api/v1/sessions" && req.method === "POST") {
        createdBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return jsonResponse(
          {
            ...makeSession({
              id: "sess-sb-1",
              slug: "lab-a1",
              title: "Lab A1",
              sub_batch: { id: "sb-1", name: "A1" },
              lifecycle_state: "LIVE",
            }),
            text_blocks: [],
            material_sections: [],
          },
          201,
        );
      }
      if (url.pathname === "/api/v1/sessions/lab-a1") {
        return jsonResponse({
          ...makeSession({
            id: "sess-sb-1",
            slug: "lab-a1",
            title: "Lab A1",
            sub_batch: { id: "sb-1", name: "A1" },
            lifecycle_state: "LIVE",
          }),
          text_blocks: [],
          material_sections: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions?start=1&group_type=ACADEMIC"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const dialog = await screen.findByRole("dialog", {
      name: "Start session",
    });

    fireEvent.change(within(dialog).getByLabelText("Session title"), {
      target: { value: "Lab A1" },
    });

    const groupCombo = within(dialog).getByRole("combobox", {
      name: "Participating OPEN academic groups",
    });
    fireEvent.click(groupCombo);
    fireEvent.click(
      await within(dialog).findByRole("option", { name: "BTech CS S5" }),
    );

    const subBatchCombo = await within(dialog).findByRole("combobox", {
      name: "Sub-batch (optional)",
    });
    fireEvent.click(subBatchCombo);
    fireEvent.click(await within(dialog).findByRole("option", { name: "A1" }));
    expect(subBatchCombo).toHaveValue("A1");

    // Adding a 2nd group hides & resets the sub-batch selector
    fireEvent.click(groupCombo);
    fireEvent.click(
      await within(dialog).findByRole("option", { name: "BTech IT S5" }),
    );
    expect(
      within(dialog).queryByRole("combobox", { name: "Sub-batch (optional)" }),
    ).not.toBeInTheDocument();

    // Removing the 2nd group shows Sub-batch (optional) again, reset to blank
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Remove BTech IT S5" }),
    );
    const subBatchComboAgain = await within(dialog).findByRole("combobox", {
      name: "Sub-batch (optional)",
    });
    expect(subBatchComboAgain).toHaveValue("");

    // Re-pick A1 and pick subject
    fireEvent.click(subBatchComboAgain);
    fireEvent.click(await within(dialog).findByRole("option", { name: "A1" }));

    const subjectCombo = within(dialog).getByRole("combobox", {
      name: "Subject",
    });
    fireEvent.click(subjectCombo);
    fireEvent.click(
      await within(dialog).findByRole("option", { name: /CS301 — Algorithms/ }),
    );

    const submitButtons = within(dialog).getAllByRole("button", {
      name: "Start session",
    });
    fireEvent.click(submitButtons[submitButtons.length - 1]);

    await waitFor(() => {
      expect(createdBody).toEqual({
        title: "Lab A1",
        group_type: "ACADEMIC",
        subject_id: "sub-1",
        academic_group_ids: ["grp-1"],
        sub_batch_id: "sb-1",
      });
    });
  });

  it("renders sub_batch badge on Metadata-only peer sessions in List view and Calendar Day Drawer", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date("2026-12-10T12:00:00Z"));

    const faculty = makePerson({ active_role: "FACULTY" });
    const peerSession = makeSession({
      id: "sess-peer-sb",
      slug: "peer-lab-a2",
      title: "Peer Lab A2",
      instructor_id: "22222222-2222-2222-2222-222222222222",
      instructor_name: "Dr. Peer",
      sub_batch: { id: "sb-2", name: "A2" },
      started_at: "2026-12-05T08:00:00Z",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/sessions/calendar-summary") {
        return jsonResponse({
          days: [{ date: "2026-12-05", total_count: 1, live_count: 0 }],
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({
          items: [peerSession],
          total_count: 1,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions"]}>
        <AppShell />
      </MemoryRouter>,
    );

    expect(await screen.findByText("Peer Lab A2")).toBeInTheDocument();
    expect(screen.getByText("Metadata only")).toBeInTheDocument();
    expect(screen.getByText("Sub-batch: A2")).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Peer Lab A2" }),
    ).not.toBeInTheDocument();

    // Also verify Day Drawer renders sub_batch badge on Metadata-only session
    fireEvent.click(screen.getByRole("button", { name: "Calendar" }));
    const dayButton = await screen.findByRole("button", {
      name: /2026-12-05.*1 session/i,
    });
    fireEvent.click(dayButton);

    const drawer = await screen.findByRole("complementary", {
      name: "Sessions on 2026-12-05",
    });
    expect(await within(drawer).findByText("Peer Lab A2")).toBeInTheDocument();
    expect(within(drawer).getByText("Metadata only")).toBeInTheDocument();
    expect(within(drawer).getByText("Sub-batch: A2")).toBeInTheDocument();
  });
});
