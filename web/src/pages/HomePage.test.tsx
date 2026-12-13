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
  Role,
  TeachingSessionSummary,
} from "../api/client";

function makePerson(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "11111111-1111-1111-1111-111111111111",
    name: "Asha Mehta",
    email: "asha@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["ADMIN", "FACULTY"],
    active_role: "ADMIN",
    has_password: true,
    google_linked: true,
    enrollment_number: null,
    employee_id: "EMP-100",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 1,
    special_group_count: 0,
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
    instructor_name: "Asha Mehta",
    lifecycle_state: "LIVE",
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

describe("HomePage launchpad and Phase 1 navigation", () => {
  it("renders Live now banner for active LIVE sessions and enforces No Peeping on peer instructor sessions", async () => {
    const faculty = makePerson({
      id: "fac-own",
      name: "Prof. Own",
      roles: ["FACULTY"],
      active_role: "FACULTY",
    });

    const ownLive = makeSession({
      id: "sess-own",
      slug: "own-live-session",
      title: "Dynamic Programming Workshop",
      subject_code: "CS301",
      subject_name: "Algorithms",
      instructor_id: "fac-own",
      instructor_name: "Prof. Own",
      lifecycle_state: "LIVE",
      groups: [
        {
          id: "grp-1",
          anchor_id: "AG-1",
          slug: "btech-cs-s5",
          name: "BTech CS S5",
          group_type: "ACADEMIC",
        },
      ],
    });

    const peerLive = makeSession({
      id: "sess-peer",
      slug: "peer-live-session",
      title: "Peer Operating Systems Lab",
      subject_code: "CS302",
      subject_name: "Operating Systems",
      instructor_id: "fac-peer",
      instructor_name: "Prof. Peer",
      lifecycle_state: "LIVE",
      groups: [
        {
          id: "grp-2",
          anchor_id: "AG-2",
          slug: "btech-cs-s6",
          name: "BTech CS S6",
          group_type: "ACADEMIC",
        },
      ],
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-05",
          academic_group_count: 2,
          special_group_count: 0,
          session_count: 2,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        const lifecycle = url.searchParams.get("lifecycle_state");
        if (lifecycle === "LIVE") {
          return jsonResponse({ items: [ownLive, peerLive], total_count: 2 });
        }
        return jsonResponse({ items: [ownLive, peerLive], total_count: 2 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Live now" }),
      ).toBeInTheDocument();
    });

    const liveSection = screen.getByRole("region", { name: "Live now" });
    expect(
      within(liveSection).getByText("Dynamic Programming Workshop"),
    ).toBeInTheDocument();
    expect(within(liveSection).getByText("CS301")).toBeInTheDocument();
    expect(within(liveSection).getByText("BTech CS S5")).toBeInTheDocument();
    expect(within(liveSection).getByText(/Prof\. Own/)).toBeInTheDocument();

    const openLink = within(liveSection).getByRole("link", {
      name: "Open session",
    });
    expect(openLink).toHaveAttribute("href", "/sessions/own-live-session");

    // Peer live session renders metadata only without clickable link (No Peeping)
    expect(
      within(liveSection).getByText("Peer Operating Systems Lab"),
    ).toBeInTheDocument();
    expect(within(liveSection).getByText("CS302")).toBeInTheDocument();
    expect(within(liveSection).getByText("BTech CS S6")).toBeInTheDocument();
    expect(within(liveSection).getByText(/Prof\. Peer/)).toBeInTheDocument();
    expect(within(liveSection).getByText("Metadata only")).toBeInTheDocument();
    expect(
      within(liveSection).queryByRole("link", {
        name: "Peer Operating Systems Lab",
      }),
    ).not.toBeInTheDocument();
  });

  it("omits Live now banner when zero LIVE sessions exist and stays resilient if /api/v1/sessions fails", async () => {
    const student = makePerson({
      id: "stu-1",
      name: "Neha Verma",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      enrollment_number: "ENR-2026-001",
      employee_id: null,
    });

    let shouldError = false;
    const endedSession = makeSession({
      id: "sess-ended",
      slug: "past-lecture",
      title: "Past Recursion Lecture",
      lifecycle_state: "ENDED",
      instructor_id: "fac-1",
      instructor_name: "Prof. Rao",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(student);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        if (shouldError) {
          return jsonResponse(
            { code: "INTERNAL_ERROR", message: "Backend error" },
            500,
          );
        }
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-05",
          academic_group_count: 1,
          special_group_count: 0,
          session_count: 1,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        if (shouldError) {
          return jsonResponse(
            { code: "INTERNAL_ERROR", message: "Backend error" },
            500,
          );
        }
        const lifecycle = url.searchParams.get("lifecycle_state");
        if (lifecycle === "LIVE") {
          return jsonResponse({ items: [], total_count: 0 });
        }
        return jsonResponse({ items: [endedSession], total_count: 1 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Welcome, Neha Verma" }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("link", { name: "Past Recursion Lecture" }),
      ).toHaveAttribute("href", "/sessions/past-lecture");
    });

    expect(
      screen.queryByRole("heading", { name: "Live now" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "View all sessions" }),
    ).toHaveAttribute("href", "/sessions");

    unmount();
    shouldError = true;

    render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Welcome, Neha Verma" }),
      ).toBeInTheDocument();
    });

    expect(
      screen.queryByRole("heading", { name: "Live now" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(
      screen.getByRole("region", { name: "Workspace" }),
    ).toBeInTheDocument();
  });

  it("caps Recent sessions at 5 items with status badges and View all sessions link for staff", async () => {
    const admin = makePerson({
      id: "adm-1",
      name: "Admin Priya",
      roles: ["ADMIN"],
      active_role: "ADMIN",
    });

    const sessions: TeachingSessionSummary[] = [
      makeSession({
        id: "s1",
        slug: "s-1",
        title: "Session One",
        lifecycle_state: "LIVE",
      }),
      makeSession({
        id: "s2",
        slug: "s-2",
        title: "Session Two",
        lifecycle_state: "ENDED",
      }),
      makeSession({
        id: "s3",
        slug: "s-3",
        title: "Session Three",
        lifecycle_state: "LOCKED",
      }),
      makeSession({
        id: "s4",
        slug: "s-4",
        title: "Session Four",
        lifecycle_state: "LOCKED",
      }),
      makeSession({
        id: "s5",
        slug: "s-5",
        title: "Session Five",
        lifecycle_state: "ENDED",
      }),
      makeSession({
        id: "s6",
        slug: "s-6",
        title: "Session Six Hidden",
        lifecycle_state: "LOCKED",
      }),
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(admin);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-05",
          academic_group_count: 1,
          special_group_count: 0,
          session_count: sessions.length,
          subject_count: 4,
          person_count: 20,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        if (url.searchParams.get("lifecycle_state") === "LIVE") {
          return jsonResponse({ items: [sessions[0]], total_count: 1 });
        }
        return jsonResponse({
          items: sessions,
          total_count: sessions.length,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Recent sessions" }),
      ).toBeInTheDocument();
    });

    const recentSection = screen.getByRole("region", {
      name: "Recent sessions",
    });
    expect(
      within(recentSection).getByRole("link", { name: "View all sessions" }),
    ).toHaveAttribute("href", "/sessions");
    expect(within(recentSection).getByText("Session One")).toBeInTheDocument();
    expect(within(recentSection).getByText("Session Five")).toBeInTheDocument();
    expect(
      within(recentSection).queryByText("Session Six Hidden"),
    ).not.toBeInTheDocument();
    expect(within(recentSection).getByText("LIVE")).toBeInTheDocument();
    expect(
      within(recentSection).getAllByText("ENDED").length,
    ).toBeGreaterThanOrEqual(1);
    expect(
      within(recentSection).getAllByText("LOCKED").length,
    ).toBeGreaterThanOrEqual(1);
  });

  it("renders strictly authorized Sidebar links and Launchpad shortcuts for all 5 roles with zero dead links", async () => {
    const expectations: Array<{
      role: Role;
      ctaLabel: string | null;
      ctaHref: string | null;
      sidebarLinks: Array<{ label: string; href: string }>;
      workspaceLinks: Array<{ label: string; href: string }>;
    }> = [
      {
        role: "ADMIN",
        ctaLabel: "Create group",
        ctaHref: "/groups",
        sidebarLinks: [
          { label: "Home", href: "/" },
          { label: "My Profile", href: "/persons/user-admin" },
          { label: "Academic Groups", href: "/groups" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "Subjects", href: "/subjects" },
          { label: "Sessions", href: "/sessions" },
          { label: "Bulk Imports", href: "/imports" },
          { label: "People", href: "/people" },
          { label: "Manage People", href: "/manage/people" },
          { label: "Audit Logs", href: "/audit-logs" },
          { label: "Settings", href: "/settings" },
        ],
        workspaceLinks: [
          { label: "My Profile", href: "/persons/user-admin" },
          { label: "Academic Groups", href: "/groups" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "Subjects", href: "/subjects" },
          { label: "Sessions", href: "/sessions" },
          { label: "People", href: "/people" },
          { label: "Manage People", href: "/manage/people" },
          { label: "Bulk Imports", href: "/imports" },
          { label: "Audit Logs", href: "/audit-logs" },
          { label: "Settings", href: "/settings" },
        ],
      },
      {
        role: "MANAGEMENT",
        ctaLabel: "Create group",
        ctaHref: "/groups",
        sidebarLinks: [
          { label: "Home", href: "/" },
          { label: "My Profile", href: "/persons/user-management" },
          { label: "Academic Groups", href: "/groups" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "Subjects", href: "/subjects" },
          { label: "Sessions", href: "/sessions" },
          { label: "Bulk Imports", href: "/imports" },
          { label: "People", href: "/people" },
          { label: "Manage People", href: "/manage/people" },
          { label: "Audit Logs", href: "/audit-logs" },
          { label: "Settings", href: "/settings" },
        ],
        workspaceLinks: [
          { label: "My Profile", href: "/persons/user-management" },
          { label: "Academic Groups", href: "/groups" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "Subjects", href: "/subjects" },
          { label: "Sessions", href: "/sessions" },
          { label: "People", href: "/people" },
          { label: "Manage People", href: "/manage/people" },
          { label: "Bulk Imports", href: "/imports" },
          { label: "Audit Logs", href: "/audit-logs" },
          { label: "Settings", href: "/settings" },
        ],
      },
      {
        role: "FACULTY",
        ctaLabel: "Start session",
        ctaHref: "/sessions?start=1",
        sidebarLinks: [
          { label: "Home", href: "/" },
          { label: "My Profile", href: "/persons/user-faculty" },
          { label: "My Sessions", href: "/sessions" },
          { label: "Academic Groups", href: "/groups" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "Subjects", href: "/subjects" },
          { label: "People", href: "/people" },
          { label: "Settings", href: "/settings" },
        ],
        workspaceLinks: [
          { label: "My Profile", href: "/persons/user-faculty" },
          { label: "My Sessions", href: "/sessions" },
          { label: "Academic Groups", href: "/groups" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "Subjects", href: "/subjects" },
          { label: "People", href: "/people" },
          { label: "Settings", href: "/settings" },
        ],
      },
      {
        role: "GUEST_INSTRUCTOR",
        ctaLabel: "Start session",
        ctaHref: "/sessions?start=1",
        sidebarLinks: [
          { label: "Home", href: "/" },
          { label: "My Profile", href: "/persons/user-guest_instructor" },
          { label: "My Sessions", href: "/sessions" },
          { label: "Academic Groups", href: "/groups" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "People", href: "/people" },
          { label: "Settings", href: "/settings" },
        ],
        workspaceLinks: [
          { label: "My Profile", href: "/persons/user-guest_instructor" },
          { label: "My Sessions", href: "/sessions" },
          { label: "Academic Groups", href: "/groups" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "People", href: "/people" },
          { label: "Settings", href: "/settings" },
        ],
      },
      {
        role: "STUDENT",
        ctaLabel: null,
        ctaHref: null,
        sidebarLinks: [
          { label: "Home", href: "/" },
          { label: "My Profile", href: "/persons/user-student" },
          { label: "Sessions", href: "/sessions" },
          { label: "Academic Cohort", href: "/groups" },
          { label: "Subjects", href: "/subjects" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "People", href: "/people" },
          { label: "Settings", href: "/settings" },
        ],
        workspaceLinks: [
          { label: "My Profile", href: "/persons/user-student" },
          { label: "Sessions", href: "/sessions" },
          { label: "Academic Cohort", href: "/groups" },
          { label: "Subjects", href: "/subjects" },
          { label: "Special Groups", href: "/special-groups" },
          { label: "People", href: "/people" },
          { label: "Settings", href: "/settings" },
        ],
      },
    ];

    for (const spec of expectations) {
      const person = makePerson({
        id: `user-${spec.role.toLowerCase()}`,
        name: `User ${spec.role}`,
        roles: [spec.role],
        active_role: spec.role,
      });

      vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
        const req = input instanceof Request ? input : new Request(input);
        const url = new URL(req.url, "http://localhost");
        if (url.pathname === "/api/v1/persons/me") {
          return jsonResponse(person);
        }
        if (url.pathname === "/api/v1/workspace-summary") {
          return jsonResponse({
            hierarchy_configured: true,
            business_today: "2026-12-05",
            academic_group_count: 1,
            special_group_count: 0,
            session_count: 0,
            subject_count:
              spec.role === "ADMIN" || spec.role === "MANAGEMENT" ? 3 : null,
            person_count:
              spec.role === "ADMIN" || spec.role === "MANAGEMENT" ? 12 : null,
          });
        }
        if (url.pathname === "/api/v1/sessions") {
          return jsonResponse({ items: [], total_count: 0 });
        }
        return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
      });

      const { unmount } = render(
        <MemoryRouter initialEntries={["/"]}>
          <AppShell />
        </MemoryRouter>,
      );

      await waitFor(() => {
        expect(
          screen.getByRole("heading", { name: `Welcome, ${person.name}` }),
        ).toBeInTheDocument();
      });

      const sidebar = screen.getByRole("complementary", {
        name: "Primary navigation",
      });
      const sidebarNav = within(sidebar).getByRole("navigation", {
        name: "Workspace",
      });

      const navAnchors = within(sidebarNav)
        .getAllByRole("link")
        .map((el) => ({
          label: el.textContent?.trim() ?? "",
          href: el.getAttribute("href"),
        }));
      expect(navAnchors).toEqual(spec.sidebarLinks);

      if (spec.ctaLabel && spec.ctaHref) {
        expect(
          within(sidebar).getByRole("link", { name: spec.ctaLabel }),
        ).toHaveAttribute("href", spec.ctaHref);
      } else {
        expect(
          within(sidebar).queryByRole("link", { name: /\+/ }),
        ).not.toBeInTheDocument();
      }

      const workspaceSection = screen.getByRole("region", {
        name: "Workspace",
      });
      const workspaceAnchors = within(workspaceSection)
        .getAllByRole("link")
        .map((el) => ({
          label: el.querySelector("p")?.textContent?.trim() ?? "",
          href: el.getAttribute("href"),
        }));
      expect(workspaceAnchors).toEqual(spec.workspaceLinks);

      // Zero unauthorized links or placeholder text
      const allHrefs = screen
        .getAllByRole("link")
        .map((el) => el.getAttribute("href"));
      if (spec.role !== "ADMIN" && spec.role !== "MANAGEMENT") {
        expect(allHrefs).not.toContain("/imports");
        expect(allHrefs).not.toContain("/audit-logs");
      } else {
        expect(allHrefs).toContain("/imports");
        expect(allHrefs).toContain("/audit-logs");
      }
      expect(document.body.textContent).not.toMatch(/Placeholder|Coming soon/i);

      unmount();
      vi.restoreAllMocks();
    }
  });

  it("invalidates TanStack Query caches and re-fetches sessions on role switch while redirecting away from unauthorized routes", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-switch-cache",
    );

    let activePerson = makePerson({
      id: "multi-1",
      name: "Asha Multi",
      roles: ["ADMIN", "FACULTY", "GUEST_INSTRUCTOR"],
      active_role: "ADMIN",
    });

    const adminLive = makeSession({
      id: "sess-admin",
      slug: "admin-live-1",
      title: "Admin Visible Live Session",
      instructor_id: "fac-other",
      instructor_name: "Prof. Other",
      lifecycle_state: "LIVE",
    });

    const facultyLive = makeSession({
      id: "sess-fac",
      slug: "faculty-live-1",
      title: "Faculty Own Live Session",
      instructor_id: "multi-1",
      instructor_name: "Asha Multi",
      lifecycle_state: "LIVE",
    });

    let sessionsGetCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(activePerson);
      }
      if (url.pathname === "/api/v1/people") {
        return jsonResponse({ items: [activePerson] });
      }
      if (url.pathname === "/api/v1/subjects") {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse({ locked: false, levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-05",
          academic_group_count: 1,
          special_group_count: 0,
          session_count: 1,
          subject_count: activePerson.active_role === "ADMIN" ? 5 : null,
          person_count: activePerson.active_role === "ADMIN" ? 15 : null,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        sessionsGetCount += 1;
        if (activePerson.active_role === "ADMIN") {
          return jsonResponse({ items: [adminLive], total_count: 1 });
        }
        return jsonResponse({ items: [facultyLive], total_count: 1 });
      }
      if (
        url.pathname === "/api/v1/auth/switch-context" &&
        req.method === "POST"
      ) {
        const parsed = JSON.parse(await req.clone().text()) as { role: Role };
        activePerson = makePerson({
          ...activePerson,
          active_role: parsed.role,
        });
        return jsonResponse(activePerson);
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={["/manage/people"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Manage people" }),
      ).toBeInTheDocument();
    });

    // Switch ADMIN -> FACULTY on /manage/people redirects to / and loads sessions for FACULTY
    fireEvent.click(screen.getByRole("button", { name: /Switch role/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: "FACULTY" }));

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Welcome, Asha Multi" }),
      ).toBeInTheDocument();
    });

    await waitFor(() => {
      const liveSection = screen.getByRole("region", { name: "Live now" });
      expect(
        within(liveSection).getByText("Faculty Own Live Session"),
      ).toBeInTheDocument();
    });
    const countAfterFaculty = sessionsGetCount;

    // Switch FACULTY -> ADMIN on / invalidates query cache and re-fetches /api/v1/sessions
    fireEvent.click(screen.getByRole("button", { name: /Switch role/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: "ADMIN" }));

    await waitFor(() => {
      expect(sessionsGetCount).toBeGreaterThan(countAfterFaculty);
      const liveSection = screen.getByRole("region", { name: "Live now" });
      expect(
        within(liveSection).getByText("Admin Visible Live Session"),
      ).toBeInTheDocument();
    });

    unmount();

    // Switch FACULTY -> GUEST_INSTRUCTOR while on /subjects redirects to /groups
    activePerson = makePerson({
      ...activePerson,
      active_role: "FACULTY",
    });

    render(
      <MemoryRouter initialEntries={["/subjects"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Subjects" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: /Switch role/i }));
    fireEvent.click(
      screen.getByRole("menuitemradio", { name: "GUEST_INSTRUCTOR" }),
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Academic groups" }),
      ).toBeInTheDocument();
    });
  });

  it("renders Teaching sessions on SpecialGroupDetailView and deep-links Start session with special_group_id", async () => {
    const faculty = makePerson({
      id: "fac-own",
      roles: ["FACULTY"],
      active_role: "FACULTY",
    });

    const specialDetail = {
      id: "sg-1",
      anchor_id: "sg123456",
      slug: "robotics-club-sg123456",
      name: "Robotics Club",
      description: "Robotics lab",
      lifecycle_state: "OPEN",
      effective_from: "2026-01-01",
      effective_to: null,
      closed_at: null,
      created_at: "2026-01-01T00:00:00Z",
      members: [],
      instructors: [],
    };

    const specialSession = makeSession({
      id: "sess-sg-1",
      slug: "ros2-workshop-ts123456",
      title: "ROS2 Workshop",
      group_type: "SPECIAL",
      subject_id: null,
      subject_code: null,
      subject_name: null,
      instructor_id: "fac-own",
      lifecycle_state: "ENDED",
      groups: [
        {
          id: "sg-1",
          anchor_id: "sg123456",
          slug: "robotics-club-sg123456",
          name: "Robotics Club",
          group_type: "SPECIAL",
        },
      ],
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/special-groups/robotics-club-sg123456") {
        return jsonResponse(specialDetail);
      }
      if (url.pathname === "/api/v1/special-groups") {
        return jsonResponse({ items: [specialDetail] });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [specialSession], total_count: 1 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/special-groups/robotics-club-sg123456"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Robotics Club" }),
      ).toBeInTheDocument();
      expect(screen.getByText("ROS2 Workshop")).toBeInTheDocument();
    });

    // Session summary list omits SPECIAL/ACADEMIC badge and emphasizes single participating group
    expect(screen.queryByText("SPECIAL")).not.toBeInTheDocument();
    const roboticsGroupChips = screen.getAllByText("Robotics Club");
    const sessionGroupChip = roboticsGroupChips.find((el) =>
      el.parentElement?.classList.contains("border-primary"),
    );
    expect(sessionGroupChip?.parentElement).toHaveClass(
      "border-primary",
      "bg-surface-tint",
      "text-sm",
      "font-semibold",
    );

    const startLink = within(screen.getByRole("main")).getByRole("link", {
      name: "Start session",
    });
    expect(startLink).toHaveAttribute(
      "href",
      "/sessions?start=1&group_type=SPECIAL&special_group_id=sg-1",
    );

    fireEvent.click(startLink);

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Start session" }),
      ).toBeInTheDocument();
    });

    const dialog = screen.getByRole("dialog");
    const groupTypeSelect = within(dialog).getByLabelText("Group type");
    expect(groupTypeSelect).toHaveValue("SPECIAL");
    await waitFor(() => {
      expect(within(dialog).getByText("Robotics Club")).toBeInTheDocument();
    });
  });

  it("renders 8/4 launchpad cohort counts, <24h ENDED editable priority card for owner only, and isolated LiveElapsedTimer", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const baseNow = new Date("2026-12-06T10:00:00Z");
    vi.setSystemTime(baseNow);

    const faculty = makePerson({
      id: "fac-own",
      name: "Prof. Own",
      roles: ["FACULTY"],
      active_role: "FACULTY",
      academic_group_count: 3,
      special_group_count: 2,
    });

    const ownLive = makeSession({
      id: "sess-live-1",
      slug: "live-timer-session",
      title: "Live Timer Session",
      instructor_id: "fac-own",
      instructor_name: "Prof. Own",
      lifecycle_state: "LIVE",
      started_at: "2026-12-06T09:58:59Z",
    });

    const ownEditableEnded = makeSession({
      id: "sess-ended-own",
      slug: "own-editable-ended",
      title: "Own Editable Session",
      instructor_id: "fac-own",
      instructor_name: "Prof. Own",
      lifecycle_state: "ENDED",
      started_at: "2026-12-06T07:00:00Z",
      ended_at: "2026-12-06T08:00:00Z",
      editable_until: "2026-12-07T08:00:00Z",
    });

    const peerEditableEnded = makeSession({
      id: "sess-ended-peer",
      slug: "peer-editable-ended",
      title: "Peer Secret Ended Session",
      instructor_id: "fac-other",
      instructor_name: "Prof. Other",
      lifecycle_state: "ENDED",
      started_at: "2026-12-06T06:00:00Z",
      ended_at: "2026-12-06T07:00:00Z",
      editable_until: "2026-12-07T07:00:00Z",
    });

    let sessionsFetchCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-06",
          academic_group_count: 3,
          special_group_count: 2,
          session_count: 3,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        sessionsFetchCount += 1;
        if (url.searchParams.get("lifecycle_state") === "LIVE") {
          return jsonResponse({ items: [ownLive], total_count: 1 });
        }
        if (url.searchParams.get("lifecycle_state") === "ENDED") {
          return jsonResponse({
            items: [ownEditableEnded, peerEditableEnded],
            total_count: 2,
          });
        }
        return jsonResponse({
          items: [ownLive, ownEditableEnded, peerEditableEnded],
          total_count: 3,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("region", { name: "Cohort summary" }),
      ).toBeInTheDocument();
    });

    const summary = screen.getByRole("region", { name: "Cohort summary" });
    expect(within(summary).getByText("3")).toBeInTheDocument();
    expect(within(summary).getByText("2")).toBeInTheDocument();

    // Isolated LiveElapsedTimer advances every second without re-fetching sessions
    const liveSection = screen.getByRole("region", { name: "Live now" });
    expect(within(liveSection).getByText("00:01:01")).toBeInTheDocument();
    const fetchesBeforeTick = sessionsFetchCount;
    await vi.advanceTimersByTimeAsync(2000);
    expect(within(liveSection).getByText("00:01:03")).toBeInTheDocument();
    expect(sessionsFetchCount).toBe(fetchesBeforeTick);

    // Editable <24h ENDED priority card surfaces ONLY owner's editable session
    const editableSection = screen.getByRole("region", {
      name: "Editable window",
    });
    expect(
      within(editableSection).getByRole("link", {
        name: "Own Editable Session",
      }),
    ).toHaveAttribute("href", "/sessions/own-editable-ended");
    expect(
      within(editableSection).queryByText("Peer Secret Ended Session"),
    ).not.toBeInTheDocument();

    // Recent sessions timeline enforces No Peeping on peer session
    const recentSection = screen.getByRole("region", {
      name: "Recent sessions",
    });
    expect(
      within(recentSection).getByText("Peer Secret Ended Session"),
    ).toBeInTheDocument();
    expect(
      within(recentSection).queryByRole("link", {
        name: "Peer Secret Ended Session",
      }),
    ).not.toBeInTheDocument();
  });

  it("hides editable priority card for STUDENT, prefetches session detail on hover/focus, and caps pills at <= 4 per row", async () => {
    const student = makePerson({
      id: "stu-1",
      name: "Neha Verma",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      enrollment_number: "ENR-2026-001",
      employee_id: null,
    });

    const manyGroupSession = makeSession({
      id: "sess-many",
      slug: "multi-group-ended",
      title: "Multi Group Ended Session",
      lifecycle_state: "ENDED",
      instructor_id: "fac-1",
      started_at: "not-a-valid-date",
      ended_at: "2026-12-06T08:00:00Z",
      editable_until: "2026-12-07T08:00:00Z",
      groups: [
        {
          id: "g1",
          anchor_id: "AG-1",
          slug: "g-1",
          name: "CSE A",
          group_type: "ACADEMIC",
        },
        {
          id: "g2",
          anchor_id: "AG-2",
          slug: "g-2",
          name: "CSE B",
          group_type: "ACADEMIC",
        },
        {
          id: "g3",
          anchor_id: "AG-3",
          slug: "g-3",
          name: "ECE A",
          group_type: "ACADEMIC",
        },
        {
          id: "g4",
          anchor_id: "AG-4",
          slug: "g-4",
          name: "MECH A",
          group_type: "ACADEMIC",
        },
      ],
    });

    const prefetchedSlugs: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(student);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-06",
          academic_group_count: 1,
          special_group_count: 0,
          session_count: 1,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        if (url.searchParams.get("lifecycle_state") === "LIVE") {
          return jsonResponse({ items: [], total_count: 0 });
        }
        return jsonResponse({ items: [manyGroupSession], total_count: 1 });
      }
      if (url.pathname === "/api/v1/sessions/multi-group-ended") {
        prefetchedSlugs.push("multi-group-ended");
        return jsonResponse({
          ...manyGroupSession,
          text_blocks: [],
          material_sections: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const sessionLink = await screen.findByRole("link", {
      name: "Multi Group Ended Session",
    });

    // STUDENT must never see instructor editable priority section
    expect(
      screen.queryByRole("region", { name: "Editable window" }),
    ).not.toBeInTheDocument();

    // Invalid started_at degrades gracefully to "—"
    const recentSection = screen.getByRole("region", {
      name: "Recent sessions",
    });
    expect(within(recentSection).getAllByText("—").length).toBeGreaterThan(0);

    // Group chips capped at 3 (+ 1 subject pill <= 4 pills per row) with +1 more indicator
    expect(within(recentSection).getByText("CSE A")).toBeInTheDocument();
    expect(within(recentSection).getByText("CSE B")).toBeInTheDocument();
    expect(within(recentSection).getByText("ECE A")).toBeInTheDocument();
    expect(within(recentSection).queryByText("MECH A")).not.toBeInTheDocument();
    expect(within(recentSection).getByText("+1 more")).toBeInTheDocument();

    // Hover/focus prefetches session detail
    fireEvent.pointerEnter(sessionLink);
    await waitFor(() => {
      expect(prefetchedSlugs).toContain("multi-group-ended");
    });
  });

  it("renders role-aware Day-0 launchpad via workspace-summary for ADMIN and STUDENT without rendering null counts", async () => {
    const admin = makePerson({
      id: "adm-day0",
      name: "Admin DayZero",
      roles: ["ADMIN"],
      active_role: "ADMIN",
      academic_group_count: 0,
      special_group_count: 0,
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(admin);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: false,
          business_today: "2026-12-08",
          academic_group_count: 0,
          special_group_count: 0,
          session_count: 0,
          subject_count: 4,
          person_count: 18,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const adminDay0Heading = await screen.findByRole("heading", {
      name: /Set up your institutional workspace/i,
    });
    const adminDay0Section = adminDay0Heading.closest("section");
    expect(adminDay0Section).not.toBeNull();
    expect(adminDay0Section).toHaveTextContent("4");
    expect(adminDay0Section).toHaveTextContent("18");

    unmount();
    vi.restoreAllMocks();

    const student = makePerson({
      id: "stu-day0",
      name: "Student DayZero",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      enrollment_number: "ENR-DAY0",
      employee_id: null,
      academic_group_count: 1,
      special_group_count: 0,
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(student);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-08",
          academic_group_count: 1,
          special_group_count: 0,
          session_count: 0,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const studentDay0Heading = await screen.findByRole("heading", {
      name: /No teaching sessions recorded yet/i,
    });
    const studentDay0Section = studentDay0Heading.closest("section");
    expect(studentDay0Section).not.toBeNull();
    expect(studentDay0Section?.textContent).not.toContain("null");
    expect(
      within(studentDay0Section as HTMLElement).getByRole("link", {
        name: "Browse sessions",
      }),
    ).toHaveAttribute("href", "/sessions");
  });

  it("queries recent sessions with limit=5 and surfaces editable <24h sessions outside top 5 via separate ENDED query", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date("2026-12-06T10:00:00Z"));

    const faculty = makePerson({
      id: "fac-own",
      name: "Prof. Own",
      roles: ["FACULTY"],
      active_role: "FACULTY",
    });

    const top5OtherSessions = Array.from({ length: 5 }, (_, idx) =>
      makeSession({
        id: `sess-top-${idx}`,
        slug: `sess-top-${idx}`,
        title: `Recent Peer Session ${idx + 1}`,
        instructor_id: "fac-other",
        instructor_name: "Prof. Other",
        lifecycle_state: "LOCKED",
      }),
    );

    const ownSixthEditable = makeSession({
      id: "sess-6-own",
      slug: "own-sixth-editable",
      title: "Own Sixth Editable Session",
      instructor_id: "fac-own",
      instructor_name: "Prof. Own",
      lifecycle_state: "ENDED",
      started_at: "2026-12-06T05:00:00Z",
      ended_at: "2026-12-06T06:00:00Z",
      editable_until: "2026-12-07T06:00:00Z",
    });

    const seenQueries: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-06",
          academic_group_count: 2,
          special_group_count: 0,
          session_count: 6,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        seenQueries.push(url.search);
        const lifecycle = url.searchParams.get("lifecycle_state");
        if (lifecycle === "LIVE") {
          return jsonResponse({ items: [], total_count: 0 });
        }
        if (lifecycle === "ENDED") {
          return jsonResponse({ items: [ownSixthEditable], total_count: 1 });
        }
        return jsonResponse({ items: top5OtherSessions, total_count: 6 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const editableSection = await screen.findByRole("region", {
      name: "Editable window",
    });
    expect(
      within(editableSection).getByRole("link", {
        name: "Own Sixth Editable Session",
      }),
    ).toHaveAttribute("href", "/sessions/own-sixth-editable");
    expect(seenQueries.some((q) => q.includes("limit=5"))).toBe(true);
    expect(
      seenQueries.some(
        (q) => q.includes("lifecycle_state=ENDED") && q.includes("limit=100"),
      ),
    ).toBe(true);
  });
});
