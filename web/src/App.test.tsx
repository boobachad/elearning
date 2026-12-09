import "@testing-library/jest-dom/vitest";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppShell } from "./App";
import {
  apiClient,
  type CurrentPersonResponse,
  type PersonDashboard,
  type PersonSummary,
} from "./api/client";

function makeCurrentPerson(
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
    has_password: false,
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
  try {
    window.localStorage?.clear();
  } catch {
    // Ignore storage unavailability in restricted test environments.
  }
});

describe("App shell, routing, role switching, and password settings", () => {
  it("redirects unauthenticated visitors to /login", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(
          { code: "UNAUTHORIZED", message: "Authentication required" },
          401,
        );
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/people"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Sign in" }),
      ).toBeInTheDocument();
    });
  });

  it("renders role-filtered Sidebar for ADMIN vs STUDENT and switches active role with CSRF header", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-token-app",
    );

    let currentPerson = makeCurrentPerson({
      roles: ["ADMIN", "STUDENT"],
      active_role: "ADMIN",
      has_password: false,
    });

    const recordedRequests: Array<{
      method: string;
      pathname: string;
      csrfHeader: string | null;
      body: string | null;
    }> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      const bodyText =
        req.method === "GET" || req.method === "HEAD"
          ? null
          : await req.clone().text();
      recordedRequests.push({
        method: req.method,
        pathname: url.pathname,
        csrfHeader: req.headers.get("X-CSRF-Token"),
        body: bodyText,
      });

      if (url.pathname === "/api/v1/persons/me" && req.method === "GET") {
        return jsonResponse(currentPerson);
      }
      if (url.pathname === "/api/v1/people" && req.method === "GET") {
        return jsonResponse({ items: [currentPerson] });
      }
      if (
        url.pathname === "/api/v1/auth/switch-context" &&
        req.method === "POST"
      ) {
        const parsed = bodyText
          ? (JSON.parse(bodyText) as {
              role: CurrentPersonResponse["active_role"];
            })
          : null;
        currentPerson = makeCurrentPerson({
          ...currentPerson,
          active_role: parsed?.role ?? "STUDENT",
        });
        return jsonResponse(currentPerson);
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/manage/people"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Manage people" }),
      ).toBeInTheDocument();
    });

    const sidebar = screen.getByRole("complementary", {
      name: "Primary navigation",
    });
    expect(sidebar).toHaveTextContent("Manage People");
    expect(sidebar).toHaveTextContent("People");
    expect(sidebar).toHaveTextContent("Settings");

    // Switch role from ADMIN to STUDENT while on /manage/people
    fireEvent.click(screen.getByRole("button", { name: /Switch role/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: "STUDENT" }));

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: `Welcome, ${currentPerson.name}` }),
      ).toBeInTheDocument();
    });

    expect(sidebar).not.toHaveTextContent("Manage People");
    const switchCall = recordedRequests.find(
      (r) => r.pathname === "/api/v1/auth/switch-context",
    );
    expect(switchCall).toBeDefined();
    expect(switchCall?.csrfHeader).toBe("csrf-token-app");
    expect(JSON.parse(switchCall?.body ?? "{}")).toEqual({ role: "STUDENT" });
  });

  it("allows setting a password on SettingsPage when has_password is false and sends X-CSRF-Token", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-settings-99",
    );

    let currentPerson = makeCurrentPerson({ has_password: false });
    let capturedPasswordRequest: {
      csrf: string | null;
      body: Record<string, unknown>;
    } | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(currentPerson);
      }
      if (url.pathname === "/api/v1/auth/password" && req.method === "PUT") {
        capturedPasswordRequest = {
          csrf: req.headers.get("X-CSRF-Token"),
          body: JSON.parse(await req.clone().text()) as Record<string, unknown>,
        };
        currentPerson = makeCurrentPerson({ has_password: true });
        return jsonResponse({ status: "ok" });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/settings"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Set password" }),
      ).toBeInTheDocument();
    });

    expect(screen.queryByLabelText("Current password")).not.toBeInTheDocument();
    expect(screen.getByText("At least 12 characters.")).toBeInTheDocument();

    const newPasswordInput = screen.getByLabelText("New password");
    fireEvent.change(newPasswordInput, {
      target: { value: "correct-horse-battery-staple" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save password" }));

    await waitFor(() => {
      expect(screen.getByText("Password saved.")).toBeInTheDocument();
    });

    expect(capturedPasswordRequest).toEqual({
      csrf: "csrf-settings-99",
      body: {
        current_password: null,
        new_password: "correct-horse-battery-staple",
      },
    });
  });

  it("blocks STUDENT navigating directly to /manage/people via RequireManagementRole", async () => {
    const student = makeCurrentPerson({
      name: "Student Maya",
      email: "maya@inst.edu",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      enrollment_number: "ENR-2026-101",
      employee_id: null,
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(student);
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/manage/people"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: `Welcome, ${student.name}` }),
      ).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("heading", { name: "Manage people" }),
    ).not.toBeInTheDocument();
  });

  it("supports search, status filter, Clear filters, and profile links on PeopleDirectoryPage", async () => {
    const viewer = makeCurrentPerson({
      roles: ["FACULTY"],
      active_role: "FACULTY",
    });

    const directoryPeople: PersonSummary[] = [
      {
        id: "11111111-1111-1111-1111-111111111111",
        name: "Asha Mehta",
        email: "asha@inst.edu",
        phone: null,
        account_status: "ACTIVE",
        roles: ["FACULTY"],
        google_linked: true,
        enrollment_number: null,
        employee_id: "EMP-100",
        created_at: "2026-01-01T00:00:00Z",
      },
      {
        id: "22222222-2222-2222-2222-222222222222",
        name: "Vikram Sen",
        email: "vikram@inst.edu",
        phone: null,
        account_status: "DEACTIVATED",
        roles: ["STUDENT"],
        google_linked: false,
        enrollment_number: "ENR-2026-404",
        employee_id: null,
        created_at: "2026-01-01T00:00:00Z",
      },
    ];

    const vikramDashboard: PersonDashboard = {
      id: "22222222-2222-2222-2222-222222222222",
      name: "Vikram Sen",
      email: "vikram@inst.edu",
      phone: null,
      account_status: "DEACTIVATED",
      roles: ["STUDENT"],
      enrollment_number: "ENR-2026-404",
      employee_id: null,
      created_at: "2026-01-01T00:00:00Z",
      academic_group_count: 0,
      special_group_count: 0,
      academic_groups: [],
      special_groups: [],
    };

    const recordedQueries: Array<{ q: string | null; status: string | null }> =
      [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(viewer);
      }
      if (url.pathname === "/api/v1/people") {
        const q = url.searchParams.get("q");
        const status = url.searchParams.get("status");
        recordedQueries.push({ q, status });
        const filtered = directoryPeople.filter((person) => {
          const matchesQ =
            !q ||
            person.name.toLowerCase().includes(q.toLowerCase()) ||
            person.email.toLowerCase().includes(q.toLowerCase());
          const matchesStatus = !status || person.account_status === status;
          return matchesQ && matchesStatus;
        });
        return jsonResponse({ items: filtered });
      }
      if (
        url.pathname === "/api/v1/persons/22222222-2222-2222-2222-222222222222"
      ) {
        return jsonResponse(vikramDashboard);
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/people"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText("Vikram Sen")).toBeInTheDocument();
    });
    expect(
      screen.getByRole("link", { name: "Asha Mehta" }),
    ).toBeInTheDocument();

    const searchInput = screen.getByLabelText("Search by name, email, or ID");
    fireEvent.change(searchInput, { target: { value: "Vikram" } });

    await waitFor(() => {
      expect(recordedQueries.some((entry) => entry.q === "Vikram")).toBe(true);
    });
    await waitFor(() => {
      expect(
        screen.queryByRole("link", { name: "Asha Mehta" }),
      ).not.toBeInTheDocument();
    });
    expect(screen.getByText("Vikram Sen")).toBeInTheDocument();

    const statusSelect = screen.getByLabelText("Status");
    fireEvent.change(statusSelect, { target: { value: "DEACTIVATED" } });

    await waitFor(() => {
      expect(
        recordedQueries.some(
          (entry) => entry.q === "Vikram" && entry.status === "DEACTIVATED",
        ),
      ).toBe(true);
    });

    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));

    await waitFor(() => {
      expect(searchInput).toHaveValue("");
      expect(statusSelect).toHaveValue("ALL");
      expect(
        screen.getByRole("link", { name: "Asha Mehta" }),
      ).toBeInTheDocument();
    });

    const vikramLink = screen.getByRole("link", { name: "Vikram Sen" });
    expect(vikramLink).toHaveAttribute(
      "href",
      "/persons/22222222-2222-2222-2222-222222222222",
    );
    fireEvent.click(vikramLink);

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Vikram Sen" }),
      ).toBeInTheDocument();
    });
    expect(screen.getByText("ENR-2026-404")).toBeInTheDocument();
  });

  it("validates current password, minimum 12-char length, and handles INVALID_CREDENTIALS on SettingsPage when has_password is true", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-change-pw",
    );

    const viewer = makeCurrentPerson({ has_password: true });
    let passwordPutCalls = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(viewer);
      }
      if (url.pathname === "/api/v1/auth/password" && req.method === "PUT") {
        passwordPutCalls += 1;
        return jsonResponse(
          {
            code: "INVALID_CREDENTIALS",
            message: "Current password is wrong",
          },
          401,
        );
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/settings"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Change password" }),
      ).toBeInTheDocument();
    });

    const currentPasswordInput = screen.getByLabelText("Current password");
    const newPasswordInput = screen.getByLabelText("New password");
    const saveButton = screen.getByRole("button", { name: "Save password" });

    expect(currentPasswordInput).toBeRequired();

    // Missing current password
    fireEvent.change(newPasswordInput, {
      target: { value: "valid-new-password-123" },
    });
    fireEvent.click(saveButton);
    expect(
      screen.getByText("Enter your current password."),
    ).toBeInTheDocument();
    expect(passwordPutCalls).toBe(0);

    // Password shorter than 12 characters
    fireEvent.change(currentPasswordInput, {
      target: { value: "old-secret-password" },
    });
    fireEvent.change(newPasswordInput, { target: { value: "too-short" } });
    fireEvent.click(saveButton);
    expect(
      screen.getByText("Password must be at least 12 characters."),
    ).toBeInTheDocument();
    expect(passwordPutCalls).toBe(0);

    // Server INVALID_CREDENTIALS error
    fireEvent.change(newPasswordInput, {
      target: { value: "valid-new-password-123" },
    });
    fireEvent.click(saveButton);

    await waitFor(() => {
      expect(
        screen.getByText("Current password is incorrect."),
      ).toBeInTheDocument();
    });
    expect(passwordPutCalls).toBe(1);
  });

  it("omits Switch role in TopBar when roles.length <= 1 and Sign out calls POST /api/v1/auth/logout", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-logout-token",
    );

    let signedOut = false;
    let logoutCsrfHeader: string | null = null;
    let logoutCalled = false;

    const singleRolePerson = makeCurrentPerson({
      name: "Dr. Single Role",
      roles: ["FACULTY"],
      active_role: "FACULTY",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return signedOut
          ? jsonResponse(
              { code: "UNAUTHORIZED", message: "Authentication required" },
              401,
            )
          : jsonResponse(singleRolePerson);
      }
      if (url.pathname === "/api/v1/auth/logout" && req.method === "POST") {
        logoutCalled = true;
        signedOut = true;
        logoutCsrfHeader = req.headers.get("X-CSRF-Token");
        return new Response(null, { status: 204 });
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
        screen.getByRole("heading", {
          name: `Welcome, ${singleRolePerson.name}`,
        }),
      ).toBeInTheDocument();
    });

    expect(
      screen.queryByRole("button", { name: /Switch role/i }),
    ).not.toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", { name: new RegExp(singleRolePerson.name) }),
    );
    fireEvent.click(screen.getByRole("menuitem", { name: "Sign out" }));

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Sign in" }),
      ).toBeInTheDocument();
    });
    expect(logoutCalled).toBe(true);
    expect(logoutCsrfHeader).toBe("csrf-logout-token");
  });

  it("does not send X-CSRF-Token on /api/v1/auth/login or /api/v1/auth/google even when elearning_csrf cookie is present", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-present-token",
    );

    const capturedHeaders: Array<{
      pathname: string;
      csrfHeader: string | null;
    }> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      capturedHeaders.push({
        pathname: url.pathname,
        csrfHeader: req.headers.get("X-CSRF-Token"),
      });
      return jsonResponse({ status: "ok" });
    });

    await apiClient.POST("/api/v1/auth/login", {
      body: {
        email: "user@inst.edu",
        password: "password-123456",
        force: false,
      },
    });
    await apiClient.POST("/api/v1/auth/google", {
      body: { credential: "jwt-cred", g_csrf_token: "gis-csrf", force: false },
    });
    await apiClient.POST("/api/v1/auth/logout");

    expect(capturedHeaders).toEqual([
      { pathname: "/api/v1/auth/login", csrfHeader: null },
      { pathname: "/api/v1/auth/google", csrfHeader: null },
      { pathname: "/api/v1/auth/logout", csrfHeader: "csrf-present-token" },
    ]);
  });

  it("surfaces error feedback when TopBar role switch fails", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-switch-err",
    );

    const multiRolePerson = makeCurrentPerson({
      roles: ["ADMIN", "FACULTY"],
      active_role: "ADMIN",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(multiRolePerson);
      }
      if (
        url.pathname === "/api/v1/auth/switch-context" &&
        req.method === "POST"
      ) {
        return jsonResponse(
          { code: "UNAUTHORIZED", message: "Session revoked" },
          401,
        );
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
        screen.getByRole("button", { name: /Switch role/i }),
      ).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: /Switch role/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: "FACULTY" }));

    await waitFor(() => {
      expect(screen.getByText("Session revoked")).toBeInTheDocument();
    });
  });

  it("renders Slice 2 role-filtered Sidebar links and redirects GUEST_INSTRUCTOR away from /subjects", async () => {
    const student = makeCurrentPerson({
      roles: ["STUDENT", "GUEST_INSTRUCTOR"],
      active_role: "STUDENT",
    });

    let activePerson = student;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(activePerson);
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
      if (
        url.pathname === "/api/v1/auth/switch-context" &&
        req.method === "POST"
      ) {
        activePerson = makeCurrentPerson({
          ...student,
          active_role: "GUEST_INSTRUCTOR",
        });
        return jsonResponse(activePerson);
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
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

    const sidebar = screen.getByRole("complementary", {
      name: "Primary navigation",
    });
    expect(sidebar).toHaveTextContent("Academic Cohort");
    expect(sidebar).toHaveTextContent("Subjects");
    expect(sidebar).toHaveTextContent("Special Groups");

    fireEvent.click(screen.getByRole("button", { name: /Switch role/i }));
    fireEvent.click(
      screen.getByRole("menuitemradio", { name: "GUEST_INSTRUCTOR" }),
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Academic groups" }),
      ).toBeInTheDocument();
    });
    expect(sidebar).toHaveTextContent("Academic Groups");
    expect(sidebar).not.toHaveTextContent("Subjects");
  });

  it("renders Sessions / My Sessions + Start session nav links and auto-collapses Sidebar (w-16) on /sessions/:slug and /groups/:slug/subjects/:code", async () => {
    const faculty = makeCurrentPerson({
      id: "fac-1",
      name: "Prof. Meera",
      roles: ["FACULTY", "ADMIN"],
      active_role: "FACULTY",
    });

    let activeRole: CurrentPersonResponse["active_role"] = "FACULTY";

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse({ ...faculty, active_role: activeRole });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-05",
          academic_group_count: 1,
          special_group_count: 0,
          session_count: 0,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/sessions/algo-live-1") {
        return jsonResponse({
          id: "sess-1",
          anchor_id: "TS-1",
          slug: "algo-live-1",
          title: "Algo Live 1",
          group_type: "ACADEMIC",
          subject_id: "sub-1",
          subject_code: "CS301",
          subject_name: "Algorithms",
          instructor_id: "fac-1",
          instructor_name: "Prof. Meera",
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
          text_blocks: [],
          material_sections: [],
        });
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
      if (
        url.pathname === "/api/v1/auth/switch-context" &&
        req.method === "POST"
      ) {
        activeRole = "ADMIN";
        return jsonResponse({ ...faculty, active_role: "ADMIN" });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={["/sessions/algo-live-1"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Algo Live 1" }),
      ).toBeInTheDocument();
    });

    const sidebar = screen.getByRole("complementary", {
      name: "Primary navigation",
    });
    expect(sidebar).toHaveClass("w-15");
    expect(
      screen.getByRole("link", { name: /^Start session$/i }),
    ).toHaveAttribute("href", "/sessions?start=1");
    expect(screen.getByRole("link", { name: "My Sessions" })).toHaveAttribute(
      "href",
      "/sessions",
    );

    // Manual toggle expands the collapsed 60px rail
    fireEvent.click(screen.getByRole("button", { name: "Expand navigation" }));
    expect(sidebar).toHaveClass("w-56");

    // Navigate to /sessions keeps explicit expanded preference
    fireEvent.click(screen.getByRole("link", { name: "My Sessions" }));
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Teaching sessions" }),
      ).toBeInTheDocument();
    });
    expect(sidebar).toHaveClass("w-56");

    // Switch role to ADMIN -> Sidebar shows "Sessions" without "Start session" CTA
    fireEvent.click(screen.getByRole("button", { name: /Switch role/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: "ADMIN" }));
    await waitFor(() => {
      expect(
        within(sidebar).getByRole("link", { name: "Sessions" }),
      ).toHaveAttribute("href", "/sessions");
    });
    expect(
      screen.queryByRole("link", { name: /^Start session$/i }),
    ).not.toBeInTheDocument();

    unmount();
    window.localStorage?.clear();

    // /groups/:slug/subjects/:code also defaults to collapsed 60px rail when no localStorage preference exists
    render(
      <MemoryRouter initialEntries={["/groups/btech-cs-s5/subjects/CS301"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Algorithms" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.getByRole("complementary", { name: "Primary navigation" }),
    ).toHaveClass("w-15");
  });

  it("renders GroupDetailPage and GroupSubjectPage live teaching sessions with No Peeping and Start session flow", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-timeline-1",
    );

    const faculty = makeCurrentPerson({
      id: "fac-own",
      name: "Prof. Own",
      roles: ["FACULTY"],
      active_role: "FACULTY",
    });

    const ownSession = {
      id: "sess-own",
      anchor_id: "TS-10",
      slug: "own-session",
      title: "Own Graph Lecture",
      group_type: "ACADEMIC" as const,
      subject_id: "sub-1",
      subject_code: "CS301",
      subject_name: "Algorithms",
      instructor_id: "fac-own",
      instructor_name: "Prof. Own",
      lifecycle_state: "LIVE" as const,
      started_at: "2026-12-05T08:00:00Z",
      created_at: "2026-12-05T08:00:00Z",
      updated_at: "2026-12-05T08:00:00Z",
      groups: [
        {
          id: "grp-1",
          anchor_id: "AG-1",
          slug: "btech-cs-s5",
          name: "BTech CS S5",
          group_type: "ACADEMIC" as const,
        },
      ],
    };

    const peerSession = {
      ...ownSession,
      id: "sess-peer",
      anchor_id: "TS-11",
      slug: "peer-session",
      title: "Peer Restricted Lecture",
      instructor_id: "fac-peer",
      instructor_name: "Prof. Peer",
      lifecycle_state: "ENDED" as const,
    };

    let createAttempts = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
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
      if (url.pathname === "/api/v1/academic-groups/btech-cs-s5/roster") {
        return jsonResponse({ members: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({
          items: [
            {
              id: "grp-1",
              anchor_id: "AG-1",
              slug: "btech-cs-s5",
              label: "BTech CS S5",
              tiers: { branch: "CSE" },
              effective_from: "2026-01-01",
              effective_to: null,
              lifecycle_state: "OPEN",
              created_at: "2026-01-01T00:00:00Z",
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
        });
      }
      if (url.pathname === "/api/v1/sessions" && req.method === "GET") {
        return jsonResponse({
          items: [ownSession, peerSession],
          total_count: 2,
        });
      }
      if (url.pathname === "/api/v1/sessions" && req.method === "POST") {
        createAttempts += 1;
        if (createAttempts === 1) {
          return jsonResponse(
            {
              code: "GROUP_ALREADY_LIVE",
              message: "Participating group already has a LIVE session",
            },
            409,
          );
        }
        return jsonResponse(
          {
            ...ownSession,
            slug: "new-started-session",
            title: "Dynamic Programming",
            text_blocks: [],
            material_sections: [],
          },
          201,
        );
      }
      if (url.pathname === "/api/v1/sessions/new-started-session") {
        return jsonResponse({
          ...ownSession,
          slug: "new-started-session",
          title: "Dynamic Programming",
          text_blocks: [],
          material_sections: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={["/groups/btech-cs-s5"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Own Graph Lecture" }),
      ).toHaveAttribute("href", "/sessions/own-session");
    });

    // No Peeping: peer session renders title metadata without link
    expect(screen.getByText("Peer Restricted Lecture")).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Peer Restricted Lecture" }),
    ).not.toBeInTheDocument();

    unmount();

    // GroupSubjectPage also renders sessions with No Peeping and jumps to /sessions?start=1
    render(
      <MemoryRouter initialEntries={["/groups/btech-cs-s5/subjects/CS301"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: "Own Graph Lecture" }),
      ).toHaveAttribute("href", "/sessions/own-session");
    });
    expect(screen.getByText("Peer Restricted Lecture")).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Peer Restricted Lecture" }),
    ).not.toBeInTheDocument();

    // Click Start session button on GroupSubjectPage -> opens Start Session dialog on /sessions
    fireEvent.click(
      within(screen.getByRole("main")).getByRole("link", {
        name: "Start session",
      }),
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Start session" }),
      ).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText("Session title"), {
      target: { value: "Dynamic Programming" },
    });

    const submitButtons = screen.getAllByRole("button", {
      name: "Start session",
    });
    const modalSubmitBtn = submitButtons[submitButtons.length - 1];
    fireEvent.click(modalSubmitBtn);

    await waitFor(() => {
      expect(
        screen.getByText("Participating group already has a LIVE session"),
      ).toBeInTheDocument();
    });

    fireEvent.click(modalSubmitBtn);

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Dynamic Programming" }),
      ).toBeInTheDocument();
    });
  });
});

describe("Design v2 SSOT, self-hosted fonts, and @theme token parity", () => {
  interface NodeFsModule {
    existsSync: (path: string) => boolean;
    readFileSync: (path: string, encoding: "utf8") => string;
    statSync: (path: string) => { size: number };
  }

  async function loadPaths() {
    const specifier = "node:fs";
    const fs = (await import(/* @vite-ignore */ specifier)) as NodeFsModule;
    const webRoot = fs.existsSync("src/index.css") ? "." : "web";
    return {
      fs,
      webRoot,
      indexCssRaw: fs.readFileSync(`${webRoot}/src/index.css`, "utf8"),
      designMdRaw: fs.readFileSync(`${webRoot}/../docs/DESIGN.md`, "utf8"),
      designJsonRaw: fs.readFileSync(
        `${webRoot}/../.impeccable/design.json`,
        "utf8",
      ),
    };
  }

  it('places @import "tailwindcss"; before all @font-face rules and declares Newsreader, Public Sans, and JetBrains Mono with metric-override fallbacks', async () => {
    const { indexCssRaw } = await loadPaths();
    const trimmedCss = indexCssRaw.replace(/\/\*[\s\S]*?\*\//g, "").trimStart();
    expect(trimmedCss.startsWith('@import "tailwindcss";')).toBe(true);

    const importIndex = indexCssRaw.indexOf('@import "tailwindcss";');
    const firstFontFaceIndex = indexCssRaw.indexOf("@font-face");
    expect(importIndex).toBeGreaterThanOrEqual(0);
    expect(firstFontFaceIndex).toBeGreaterThan(importIndex);

    expect(indexCssRaw).toContain('font-family: "Public Sans"');
    expect(indexCssRaw).toContain('font-family: "Newsreader"');
    expect(indexCssRaw).toContain('font-family: "JetBrains Mono"');
    expect(indexCssRaw).toContain('font-family: "Public Sans Fallback"');
    expect(indexCssRaw).toContain('font-family: "Newsreader Fallback"');
    expect(indexCssRaw).toContain('font-family: "JetBrains Mono Fallback"');
  });

  it("self-hosts every @font-face WOFF2 file in web/public/fonts/ with non-zero bytes and zero external font URLs or Inter references", async () => {
    const { fs, webRoot, indexCssRaw, designMdRaw, designJsonRaw } =
      await loadPaths();

    const fontUrlMatches = Array.from(
      indexCssRaw.matchAll(/url\(\s*["']?([^"')]+)["']?\s*\)/g),
    ).map((match) => match[1]);

    expect(fontUrlMatches.length).toBeGreaterThanOrEqual(6);
    expect(fontUrlMatches).toContain(
      "/fonts/public-sans-latin-400-normal.woff2",
    );
    expect(fontUrlMatches.some((url) => url.includes("newsreader"))).toBe(true);
    expect(fontUrlMatches.some((url) => url.includes("jetbrains-mono"))).toBe(
      true,
    );

    for (const url of fontUrlMatches) {
      expect(url.startsWith("/fonts/")).toBe(true);
      expect(url).toMatch(/\.woff2$/);
      const fontPath = `${webRoot}/public${url}`;
      expect(fs.existsSync(fontPath)).toBe(true);
      expect(fs.statSync(fontPath).size).toBeGreaterThan(0);
    }

    for (const source of [indexCssRaw, designMdRaw, designJsonRaw]) {
      expect(source).not.toMatch(/url\(\s*["']?https?:\/\//i);
      expect(source).not.toMatch(/\bInter\b/);
    }
  });

  it("validates .impeccable/design.json schemaVersion 2 and 1:1 color token parity between docs/DESIGN.md frontmatter and web/src/index.css @theme", async () => {
    const { indexCssRaw, designMdRaw, designJsonRaw } = await loadPaths();

    const parsedDesignJson = JSON.parse(designJsonRaw) as {
      schemaVersion: number;
      extensions?: { colorMeta?: Record<string, unknown> };
    };
    expect(parsedDesignJson.schemaVersion).toBe(2);
    expect(parsedDesignJson.extensions?.colorMeta).toBeDefined();

    const frontmatterMatch = designMdRaw.match(/^---\n([\s\S]*?)\n---/);
    expect(frontmatterMatch).not.toBeNull();
    const frontmatter = frontmatterMatch?.[1] ?? "";

    const colorsSectionMatch = frontmatter.match(
      /^colors:\n((?: {2}[^\n]+\n?)+)/m,
    );
    expect(colorsSectionMatch).not.toBeNull();
    const yamlColors: Record<string, string> = {};
    for (const line of (colorsSectionMatch?.[1] ?? "").split("\n")) {
      const trimmed = line.trim();
      if (!trimmed) continue;
      const colonIdx = trimmed.indexOf(":");
      expect(colonIdx).toBeGreaterThan(0);
      const key = trimmed.slice(0, colonIdx).trim();
      const rawVal = trimmed.slice(colonIdx + 1).trim();
      yamlColors[key] = rawVal.replace(/^"(.*)"$/, "$1");
    }

    const themeMatch = indexCssRaw.match(/@theme\s*\{([\s\S]*?)\n\}/);
    expect(themeMatch).not.toBeNull();
    const themeColors: Record<string, string> = {};
    for (const match of (themeMatch?.[1] ?? "").matchAll(
      /--color-([a-z0-9-]+):\s*([^;]+);/g,
    )) {
      themeColors[match[1]] = match[2].trim();
    }

    expect(Object.keys(yamlColors).sort()).toEqual(
      Object.keys(themeColors).sort(),
    );
    expect(yamlColors).toEqual(themeColors);
    expect(themeColors.primary).toBe("#164e87");
    expect(themeColors["rail-surface"]).toBe("#efede7");
    expect(themeColors.canvas).toBe("#f7f6f2");
  });
});

describe("Warm stone rail, Cmd+K CommandPalette, chord navigation, and role-safe breadcrumbs", () => {
  it("opens Cmd+K CommandPalette, enforces role-scoped ?q= queries and No Peeping, and navigates via Enter", async () => {
    const guest = makeCurrentPerson({
      id: "guest-1",
      name: "Dr. Guest",
      roles: ["GUEST_INSTRUCTOR", "FACULTY"],
      active_role: "GUEST_INSTRUCTOR",
    });

    const requestedUrls: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      requestedUrls.push(`${url.pathname}${url.search}`);

      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(guest);
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-05",
          academic_group_count: 1,
          special_group_count: 0,
          session_count: 2,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        const q = url.searchParams.get("q");
        if (q === "Algo") {
          return jsonResponse({
            items: [
              {
                id: "sess-own",
                anchor_id: "TS-1",
                slug: "algo-own",
                title: "Algo Own Session",
                group_type: "ACADEMIC",
                subject_id: "sub-1",
                subject_code: "CS301",
                subject_name: "Algorithms",
                instructor_id: "guest-1",
                instructor_name: "Dr. Guest",
                lifecycle_state: "LIVE",
                started_at: "2026-12-05T08:00:00Z",
                created_at: "2026-12-05T08:00:00Z",
                updated_at: "2026-12-05T08:00:00Z",
                groups: [],
              },
              {
                id: "sess-peer",
                anchor_id: "TS-2",
                slug: "algo-peer",
                title: "Algo Peer Secret",
                group_type: "ACADEMIC",
                subject_id: "sub-1",
                subject_code: "CS301",
                subject_name: "Algorithms",
                instructor_id: "fac-other",
                instructor_name: "Prof. Peer",
                lifecycle_state: "ENDED",
                started_at: "2026-12-04T08:00:00Z",
                created_at: "2026-12-04T08:00:00Z",
                updated_at: "2026-12-04T08:00:00Z",
                groups: [],
              },
            ],
            total_count: 2,
          });
        }
        return jsonResponse({ items: [], total_count: 0 });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/special-groups") {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/people") {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/sessions/algo-own") {
        return jsonResponse({
          id: "sess-own",
          anchor_id: "TS-1",
          slug: "algo-own",
          title: "Algo Own Session",
          group_type: "ACADEMIC",
          subject_id: "sub-1",
          subject_code: "CS301",
          subject_name: "Algorithms",
          instructor_id: "guest-1",
          instructor_name: "Dr. Guest",
          lifecycle_state: "LIVE",
          started_at: "2026-12-05T08:00:00Z",
          created_at: "2026-12-05T08:00:00Z",
          updated_at: "2026-12-05T08:00:00Z",
          groups: [],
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

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: `Welcome, ${guest.name}` }),
      ).toBeInTheDocument();
    });

    const sidebar = screen.getByRole("complementary", {
      name: "Primary navigation",
    });
    expect(sidebar).toHaveClass("bg-rail-surface");
    expect(sidebar).toHaveClass("w-56");

    // Open Command Palette via Cmd+K
    fireEvent.keyDown(document, { key: "k", metaKey: true });

    const dialog = await screen.findByRole("dialog", {
      name: "Command palette",
    });
    const searchInput = within(dialog).getByRole("combobox", {
      name: "Search workspace",
    });
    fireEvent.change(searchInput, { target: { value: "Algo" } });

    await waitFor(() => {
      expect(within(dialog).getByText("Algo Own Session")).toBeInTheDocument();
    });
    // Quick search bounds /api/v1/sessions with limit=5
    expect(
      requestedUrls.some(
        (entry) =>
          entry.startsWith("/api/v1/sessions?") && entry.includes("limit=5"),
      ),
    ).toBe(true);
    // No Peeping: peer instructor session is omitted from GUEST_INSTRUCTOR palette
    expect(
      within(dialog).queryByText("Algo Peer Secret"),
    ).not.toBeInTheDocument();
    // GUEST_INSTRUCTOR cannot view /subjects so /api/v1/subjects must not be queried
    expect(
      requestedUrls.some((entry) => entry.startsWith("/api/v1/subjects")),
    ).toBe(false);

    // Select first matching session result via Enter
    fireEvent.keyDown(searchInput, { key: "Enter" });
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Algo Own Session" }),
      ).toBeInTheDocument();
    });
  });

  it("supports [ rail toggle persistence, chord navigation, editable input guard, and role-safe STUDENT breadcrumbs", async () => {
    const store = new Map<string, string>();
    const memoryStorage: Storage = {
      get length() {
        return store.size;
      },
      clear() {
        store.clear();
      },
      getItem(key) {
        return store.get(key) ?? null;
      },
      key(index) {
        return Array.from(store.keys())[index] ?? null;
      },
      removeItem(key) {
        store.delete(key);
      },
      setItem(key, value) {
        store.set(key, value);
      },
    };
    vi.spyOn(window, "localStorage", "get").mockReturnValue(memoryStorage);

    const student = makeCurrentPerson({
      id: "stu-1",
      name: "Student Maya",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      enrollment_number: "ENR-1",
      employee_id: null,
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(student);
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse({
          hierarchy_configured: true,
          business_today: "2026-12-05",
          academic_group_count: 1,
          special_group_count: 0,
          session_count: 0,
          subject_count: null,
          person_count: null,
        });
      }
      if (url.pathname === "/api/v1/people") {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/subjects") {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/sessions/intro-cs") {
        return jsonResponse({
          id: "sess-1",
          anchor_id: "TS-9",
          slug: "intro-cs",
          title: "Intro CS",
          group_type: "ACADEMIC",
          subject_id: "sub-1",
          subject_code: "CS101",
          subject_name: "Intro",
          instructor_id: "fac-1",
          instructor_name: "Prof. Rao",
          lifecycle_state: "LIVE",
          started_at: "2026-12-05T08:00:00Z",
          created_at: "2026-12-05T08:00:00Z",
          updated_at: "2026-12-05T08:00:00Z",
          groups: [],
          text_blocks: [],
          material_sections: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions/intro-cs"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Intro CS" }),
      ).toBeInTheDocument();
    });

    // Role-safe breadcrumb for STUDENT includes Sessions -> /sessions link
    const breadcrumb = screen.getByRole("navigation", { name: "Breadcrumb" });
    expect(
      within(breadcrumb).getByRole("link", { name: "Sessions" }),
    ).toHaveAttribute("href", "/sessions");

    // Command palette for STUDENT moves G S shortcut from Subjects to Sessions
    fireEvent.keyDown(document, { key: "k", metaKey: true });
    const palette = await screen.findByRole("dialog", {
      name: "Command palette",
    });
    const sessionsOpt = within(palette).getByRole("option", {
      name: /Sessions/,
    });
    expect(sessionsOpt).toHaveTextContent("G S");
    const subjectsOpt = within(palette).getByRole("option", {
      name: /Subjects/,
    });
    expect(subjectsOpt).not.toHaveTextContent("G S");
    fireEvent.click(
      within(palette).getByRole("button", { name: "Close command palette" }),
    );

    const sidebar = screen.getByRole("complementary", {
      name: "Primary navigation",
    });
    expect(sidebar).toHaveClass("w-15");

    // '[' toggles rail open and persists to window.localStorage
    fireEvent.keyDown(document, { key: "[" });
    expect(sidebar).toHaveClass("w-56");
    expect(window.localStorage.getItem("newelearn_sidebar_collapsed")).toBe(
      "false",
    );

    // Chord G S navigates STUDENT to /sessions and keeps persisted expanded rail
    fireEvent.keyDown(document, { key: "g" });
    fireEvent.keyDown(document, { key: "s" });
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Teaching sessions" }),
      ).toBeInTheDocument();
    });
    expect(sidebar).toHaveClass("w-56");

    // Editable input guard: '[' or 'g' 'p' typed inside search input must NOT toggle rail or navigate
    const filterInput = screen.getByRole("searchbox");
    filterInput.focus();
    fireEvent.keyDown(filterInput, { key: "[" });
    expect(sidebar).toHaveClass("w-56");
    fireEvent.keyDown(filterInput, { key: "g" });
    fireEvent.keyDown(filterInput, { key: "p" });
    expect(
      screen.getByRole("heading", { name: "Teaching sessions" }),
    ).toBeInTheDocument();

    // Outside input, G P navigates to /people
    filterInput.blur();
    fireEvent.keyDown(document, { key: "g" });
    fireEvent.keyDown(document, { key: "p" });
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "People" }),
      ).toBeInTheDocument();
    });
  });

  it("delays DelayedSkeleton for 150ms before rendering", async () => {
    vi.useFakeTimers();
    const { DelayedSkeleton } = await import("./components/DelayedSkeleton");

    render(<DelayedSkeleton />);
    expect(screen.queryByLabelText("Loading workspace")).toBeNull();

    act(() => {
      vi.advanceTimersByTime(149);
    });
    expect(screen.queryByLabelText("Loading workspace")).toBeNull();

    act(() => {
      vi.advanceTimersByTime(2);
    });
    expect(screen.getByLabelText("Loading workspace")).toBeInTheDocument();
  });
});
