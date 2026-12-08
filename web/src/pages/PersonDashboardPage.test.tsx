import "@testing-library/jest-dom/vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { CurrentPersonResponse, PersonDashboard } from "../api/client";
import { AuthProvider } from "../auth/AuthProvider";
import { PersonDashboardPage } from "./PersonDashboardPage";

const OWNER_ID = "11111111-1111-1111-1111-111111111111";
const OTHER_ID = "33333333-3333-3333-3333-333333333333";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function renderDashboard(
  viewer: CurrentPersonResponse,
  target: PersonDashboard,
) {
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const req = input instanceof Request ? input : new Request(input);
    const url = new URL(req.url, "http://localhost");
    if (url.pathname === "/api/v1/persons/me") {
      return jsonResponse(viewer);
    }
    if (url.pathname === `/api/v1/persons/${target.id}`) {
      return jsonResponse(target);
    }
    return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
  });

  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/persons/${target.id}`]}>
        <AuthProvider>
          <Routes>
            <Route path="/persons/:id" element={<PersonDashboardPage />} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("PersonDashboardPage", () => {
  it("renders Session activity for owner and omits Visitor Mode or impersonation banners", async () => {
    const viewer: CurrentPersonResponse = {
      id: OWNER_ID,
      name: "Neha Verma",
      email: "neha@inst.edu",
      phone: null,
      account_status: "ACTIVE",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      has_password: true,
      google_linked: true,
      enrollment_number: "ENR-2026-001",
      employee_id: null,
      created_at: "2026-01-01T00:00:00Z",
      academic_group_count: 1,
      special_group_count: 1,
      academic_groups: [
        {
          id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
          anchor_id: "btech-cse-2026-a1",
          label: "BTech / CSE / 2026",
          lifecycle_state: "OPEN",
          membership_started_at: "2026-01-01T00:00:00Z",
          membership_ended_at: null,
          membership_is_active: true,
        },
      ],
      special_groups: [
        {
          id: "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
          anchor_id: "robotics-club-b1",
          name: "Robotics Club",
          lifecycle_state: "OPEN",
        },
      ],
      session_activity: [
        {
          id: "cccccccc-cccc-cccc-cccc-cccccccccccc",
          active_role: "STUDENT",
          created_at: "2026-12-01T10:00:00Z",
          last_seen_at: "2026-12-01T10:05:00Z",
          idle_expires_at: "2026-12-15T10:00:00Z",
          revoked_at: null,
          is_current: true,
        },
      ],
    };

    const target: PersonDashboard = {
      id: viewer.id,
      name: viewer.name,
      email: viewer.email,
      phone: viewer.phone,
      account_status: viewer.account_status,
      roles: viewer.roles,
      enrollment_number: viewer.enrollment_number,
      employee_id: viewer.employee_id,
      created_at: viewer.created_at,
      academic_group_count: viewer.academic_group_count,
      special_group_count: viewer.special_group_count,
      academic_groups: viewer.academic_groups,
      special_groups: viewer.special_groups,
      session_activity: viewer.session_activity,
    };

    renderDashboard(viewer, target);

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Neha Verma" }),
      ).toBeInTheDocument();
    });

    expect(screen.getByText("ENR-2026-001")).toBeInTheDocument();
    expect(screen.getByText("BTech / CSE / 2026")).toBeInTheDocument();
    expect(screen.getByText("Robotics Club")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Session activity" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Current session")).toBeInTheDocument();
    expect(screen.queryByText(/visitor mode/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/impersonation/i)).not.toBeInTheDocument();
    expect(screen.queryAllByRole("link")).toHaveLength(0);
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });

  it("renders identical read-only overview for ADMIN viewing another person and omits non-empty Session activity completely", async () => {
    const adminViewer: CurrentPersonResponse = {
      id: OWNER_ID,
      name: "Admin User",
      email: "admin@inst.edu",
      phone: null,
      account_status: "ACTIVE",
      roles: ["ADMIN"],
      active_role: "ADMIN",
      has_password: true,
      google_linked: true,
      enrollment_number: null,
      employee_id: "EMP-001",
      created_at: "2026-01-01T00:00:00Z",
      academic_group_count: 0,
      special_group_count: 0,
      academic_groups: [],
      special_groups: [],
      session_activity: [],
    };

    const otherStudent: PersonDashboard = {
      id: OTHER_ID,
      name: "Rohan Das",
      email: "rohan@inst.edu",
      phone: null,
      account_status: "ACTIVE",
      roles: ["STUDENT"],
      enrollment_number: "ENR-2026-099",
      employee_id: null,
      created_at: "2026-01-01T00:00:00Z",
      academic_group_count: 1,
      special_group_count: 1,
      academic_groups: [
        {
          id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaab",
          anchor_id: "btech-ece-2026-a1",
          label: "BTech / ECE / 2026",
          lifecycle_state: "OPEN",
          membership_started_at: "2026-01-01T00:00:00Z",
          membership_ended_at: null,
          membership_is_active: true,
        },
      ],
      special_groups: [
        {
          id: "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbc",
          anchor_id: "debate-club-b1",
          name: "Debate Society",
          lifecycle_state: "OPEN",
        },
      ],
      session_activity: [
        {
          id: "dddddddd-dddd-dddd-dddd-dddddddddddd",
          active_role: "STUDENT",
          created_at: "2026-12-01T10:00:00Z",
          last_seen_at: "2026-12-01T10:05:00Z",
          idle_expires_at: "2026-12-15T10:00:00Z",
          revoked_at: null,
          is_current: true,
        },
      ],
    };

    renderDashboard(adminViewer, otherStudent);

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Rohan Das" }),
      ).toBeInTheDocument();
    });

    expect(screen.getByText("BTech / ECE / 2026")).toBeInTheDocument();
    expect(screen.getByText("Debate Society")).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Session activity" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("Current session")).not.toBeInTheDocument();
    expect(screen.queryByText(/visitor mode/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/impersonation/i)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /deactivate/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /unlink google/i }),
    ).not.toBeInTheDocument();
    expect(screen.queryAllByRole("link")).toHaveLength(0);
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });

  it.each(["MANAGEMENT", "FACULTY", "GUEST_INSTRUCTOR", "STUDENT"] as const)(
    "renders non-clickable read-only overview for %s viewing a peer and omits non-empty Session activity",
    async (viewerRole) => {
      const peerViewer: CurrentPersonResponse = {
        id: OWNER_ID,
        name: "Viewer Person",
        email: "viewer@inst.edu",
        phone: null,
        account_status: "ACTIVE",
        roles: [viewerRole],
        active_role: viewerRole,
        has_password: true,
        google_linked: true,
        enrollment_number: viewerRole === "STUDENT" ? "ENR-VIEWER" : null,
        employee_id: viewerRole === "STUDENT" ? null : "EMP-VIEWER",
        created_at: "2026-01-01T00:00:00Z",
        academic_group_count: 0,
        special_group_count: 0,
        academic_groups: [],
        special_groups: [],
        session_activity: [],
      };

      const targetPeer: PersonDashboard = {
        id: OTHER_ID,
        name: "Dr. Kavita Iyer",
        email: "kavita@inst.edu",
        phone: null,
        account_status: "ACTIVE",
        roles: ["FACULTY"],
        enrollment_number: null,
        employee_id: "EMP-309",
        created_at: "2026-01-01T00:00:00Z",
        academic_group_count: 1,
        special_group_count: 1,
        academic_groups: [
          {
            id: "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee",
            anchor_id: "mtech-ai-2026-a1",
            label: "MTech / AI / 2026",
            lifecycle_state: "OPEN",
            membership_started_at: null,
            membership_ended_at: null,
            membership_is_active: null,
          },
        ],
        special_groups: [
          {
            id: "ffffffff-ffff-ffff-ffff-ffffffffffff",
            anchor_id: "curriculum-panel-b1",
            name: "Curriculum Panel",
            lifecycle_state: "OPEN",
          },
        ],
        session_activity: [
          {
            id: "12121212-1212-1212-1212-121212121212",
            active_role: "FACULTY",
            created_at: "2026-12-01T08:00:00Z",
            last_seen_at: "2026-12-01T09:00:00Z",
            idle_expires_at: "2026-12-15T08:00:00Z",
            revoked_at: null,
            is_current: true,
          },
        ],
      };

      renderDashboard(peerViewer, targetPeer);

      await waitFor(() => {
        expect(
          screen.getByRole("heading", { name: "Dr. Kavita Iyer" }),
        ).toBeInTheDocument();
      });

      expect(screen.getByText("MTech / AI / 2026")).toBeInTheDocument();
      expect(screen.getByText("Curriculum Panel")).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: "Session activity" }),
      ).not.toBeInTheDocument();
      expect(screen.queryByText("Current session")).not.toBeInTheDocument();
      expect(screen.queryAllByRole("link")).toHaveLength(0);
      expect(screen.queryAllByRole("button")).toHaveLength(0);
    },
  );

  it("renders Active, Ended with timeline range, and Allocated instructor badges distinctly", async () => {
    const viewer: CurrentPersonResponse = {
      id: OWNER_ID,
      name: "Viewer Person",
      email: "viewer@inst.edu",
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
    };

    const target: PersonDashboard = {
      id: OTHER_ID,
      name: "Meera Nair",
      email: "meera@inst.edu",
      phone: null,
      account_status: "ACTIVE",
      roles: ["STUDENT", "FACULTY"],
      enrollment_number: "ENR-2025-111",
      employee_id: "EMP-902",
      created_at: "2025-07-01T00:00:00Z",
      academic_group_count: 3,
      special_group_count: 0,
      academic_groups: [
        {
          id: "grp-active",
          anchor_id: "ag-active",
          label: "BTech / CSE / S4",
          lifecycle_state: "OPEN",
          membership_started_at: "2026-01-01T00:00:00Z",
          membership_ended_at: null,
          membership_is_active: true,
        },
        {
          id: "grp-ended",
          anchor_id: "ag-ended",
          label: "BTech / CSE / S3",
          lifecycle_state: "CLOSED",
          membership_started_at: "2025-07-01T00:00:00Z",
          membership_ended_at: "2025-12-20T00:00:00Z",
          membership_is_active: false,
        },
        {
          id: "grp-instructor",
          anchor_id: "ag-inst",
          label: "BTech / CSE / S1",
          lifecycle_state: "OPEN",
          membership_started_at: null,
          membership_ended_at: null,
          membership_is_active: null,
        },
      ],
      special_groups: [],
    };

    renderDashboard(viewer, target);

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Meera Nair" }),
      ).toBeInTheDocument();
    });

    expect(screen.getByText("Active")).toBeInTheDocument();
    expect(screen.getByText("Started 2026-01-01")).toBeInTheDocument();
    expect(screen.getByText("Ended")).toBeInTheDocument();
    expect(screen.getByText("2025-07-01 – 2025-12-20")).toBeInTheDocument();
    expect(screen.getByText("Allocated instructor")).toBeInTheDocument();
    expect(screen.queryByText(/visitor mode/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/impersonation/i)).not.toBeInTheDocument();
    expect(screen.queryAllByRole("link")).toHaveLength(0);
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });
});
