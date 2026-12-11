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
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import type {
  AcademicGroupDetail,
  AcademicSubBatch,
  CurrentPersonResponse,
  Role,
  RosterMember,
} from "../api/client";
import { AuthProvider } from "../auth/AuthProvider";
import { GroupDetailPage } from "./GroupDetailPage";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function makeViewer(activeRole: Role): CurrentPersonResponse {
  return {
    id: "viewer-1",
    name: "Viewer User",
    email: "viewer@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: [activeRole],
    active_role: activeRole,
    has_password: true,
    google_linked: true,
    enrollment_number: activeRole === "STUDENT" ? "ENR-99" : null,
    employee_id: activeRole === "STUDENT" ? null : "EMP-1",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 0,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
  };
}

function makeGroupDetail(
  overrides: Partial<AcademicGroupDetail> = {},
): AcademicGroupDetail {
  return {
    id: "grp-1",
    anchor_id: "ag-1",
    slug: "btech-cse-2024-s3-ag-1",
    label: "BTech / CSE / 2024 / S3",
    canonical_key: "btech|cse|2024|s3",
    tiers: { degree: "BTech", branch: "CSE", batch: "2024", semester: "S3" },
    effective_from: "2026-01-01",
    effective_to: null,
    closed_at: null,
    active_student_count: 2,
    lifecycle_state: "OPEN",
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
    instructors: [],
    subjects: [],
    ...overrides,
  };
}

const WORKSPACE_SUMMARY = {
  hierarchy_configured: true,
  business_today: "2026-06-15",
  academic_group_count: 1,
  special_group_count: 0,
  session_count: 0,
  subject_count: 0,
  person_count: 2,
};

function renderGroupDetail(slug: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/groups/${slug}`]}>
        <AuthProvider>
          <Routes>
            <Route path="/groups/:slug" element={<GroupDetailPage />} />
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

describe("GroupDetailPage", () => {
  it("renders From <origin_intake> pill on roster rows when origin_intake is non-null", async () => {
    const detail = makeGroupDetail();
    const members: RosterMember[] = [
      {
        membership_id: "mem-1",
        student_id: "stu-1",
        name: "Asha Student",
        email: "asha@inst.edu",
        enrollment_number: "ENR-001",
        started_at: "2026-01-05T00:00:00Z",
        ended_at: null,
        is_active: true,
        origin_intake: "2023",
      },
      {
        membership_id: "mem-2",
        student_id: "stu-2",
        name: "Vikram Student",
        email: "vikram@inst.edu",
        enrollment_number: "ENR-002",
        started_at: "2026-01-05T00:00:00Z",
        ended_at: null,
        is_active: true,
        origin_intake: null,
      },
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("ADMIN"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}/roster`) {
        return jsonResponse({ academic_group: detail, members });
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches`
      ) {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderGroupDetail(detail.slug);

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: detail.label }),
      ).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("tab", { name: /Roster/i }));

    await waitFor(() => {
      expect(screen.getByText("Asha Student")).toBeInTheDocument();
    });

    const ashaRow = screen.getByText("Asha Student").closest("tr");
    const vikramRow = screen.getByText("Vikram Student").closest("tr");
    expect(ashaRow).not.toBeNull();
    expect(vikramRow).not.toBeNull();
    expect(
      within(ashaRow as HTMLElement).getByText("From 2023"),
    ).toBeInTheDocument();
    expect(
      within(vikramRow as HTMLElement).queryByText(/^From /),
    ).not.toBeInTheDocument();
  });

  it.each(["FACULTY", "GUEST_INSTRUCTOR", "STUDENT"] as const)(
    "omits Edit, Close, and Reopen header buttons for %s",
    async (role) => {
      const detail = makeGroupDetail();

      vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
        const req = input instanceof Request ? input : new Request(input);
        const url = new URL(req.url, "http://localhost");
        if (url.pathname === "/api/v1/persons/me") {
          return jsonResponse(makeViewer(role));
        }
        if (url.pathname === "/api/v1/workspace-summary") {
          return jsonResponse(WORKSPACE_SUMMARY);
        }
        if (url.pathname === `/api/v1/academic-groups/${detail.slug}`) {
          return jsonResponse(detail);
        }
        if (url.pathname === `/api/v1/academic-groups/${detail.slug}/roster`) {
          return jsonResponse({ academic_group: detail, members: [] });
        }
        if (
          url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches`
        ) {
          return jsonResponse({ items: [] });
        }
        if (url.pathname === "/api/v1/sessions") {
          return jsonResponse({ items: [], total_count: 0 });
        }
        return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
      });

      renderGroupDetail(detail.slug);

      await waitFor(() => {
        expect(
          screen.getByRole("heading", { name: detail.label }),
        ).toBeInTheDocument();
      });

      expect(
        screen.queryByRole("button", { name: /Edit lifecycle/i }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: /Close cohort/i }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: /Reopen cohort/i }),
      ).not.toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: /Copy link/i }),
      ).toBeInTheDocument();
    },
  );

  it("supports Edit lifecycle, close_now validation, scheduled close, and query invalidation for MANAGEMENT", async () => {
    let detail = makeGroupDetail({ active_student_count: 3 });
    const patchCalls: unknown[] = [];
    let summaryFetchCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("MANAGEMENT"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        summaryFetchCount += 1;
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}` &&
        req.method === "GET"
      ) {
        return jsonResponse(detail);
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}` &&
        req.method === "PATCH"
      ) {
        const body = JSON.parse(await req.clone().text());
        patchCalls.push(body);
        detail = {
          ...detail,
          effective_from: body.effective_from ?? detail.effective_from,
          effective_to: body.clear_effective_to
            ? null
            : (body.effective_to ?? detail.effective_to),
          lifecycle_state: body.close_now ? "CLOSED" : detail.lifecycle_state,
          closed_at: body.close_now ? "2026-06-15T10:00:00Z" : detail.closed_at,
        };
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}/roster`) {
        return jsonResponse({ academic_group: detail, members: [] });
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches`
      ) {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderGroupDetail(detail.slug);

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Close cohort" }),
      ).toBeInTheDocument();
    });
    const initialSummaryFetches = summaryFetchCount;

    fireEvent.click(screen.getByRole("button", { name: "Close cohort" }));

    expect(
      screen.getByRole("heading", { name: "Edit group lifecycle" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/3 active students remain placed in this cohort/i),
    ).toBeInTheDocument();

    // Contradictory close_now + future effective_to > business_today is blocked inline
    fireEvent.change(screen.getByLabelText("Effective to (optional)"), {
      target: { value: "2026-07-01" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

    expect(
      screen.getByText(
        /Close date cannot be in the future when closing immediately/i,
      ),
    ).toBeInTheDocument();
    expect(patchCalls).toHaveLength(0);

    // Uncheck Close immediately to schedule future close
    fireEvent.click(screen.getByLabelText(/Close immediately/i));
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

    await waitFor(() => {
      expect(patchCalls).toHaveLength(1);
    });
    expect(patchCalls[0]).toEqual({ effective_to: "2026-07-01" });
    await waitFor(() => {
      expect(summaryFetchCount).toBeGreaterThan(initialSummaryFetches);
    });

    // Now close_now via Close cohort even while existing future effective_to (2026-07-01) is untouched
    fireEvent.click(screen.getByRole("button", { name: "Close cohort" }));
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

    await waitFor(() => {
      expect(patchCalls).toHaveLength(2);
    });
    expect(patchCalls[1]).toEqual({
      close_now: true,
    });
    await waitFor(() => {
      expect(screen.getByText("CLOSED")).toBeInTheDocument();
    });
  });

  it("reopens a CLOSED cohort and defaults clear_effective_to when effective_to <= business_today", async () => {
    let detail = makeGroupDetail({
      lifecycle_state: "CLOSED",
      effective_to: "2026-06-01",
      closed_at: "2026-06-01T12:00:00Z",
    });
    const patchCalls: unknown[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("ADMIN"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}` &&
        req.method === "GET"
      ) {
        return jsonResponse(detail);
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}` &&
        req.method === "PATCH"
      ) {
        const body = JSON.parse(await req.clone().text());
        patchCalls.push(body);
        detail = {
          ...detail,
          lifecycle_state: "OPEN",
          closed_at: null,
          effective_to: body.clear_effective_to ? null : detail.effective_to,
        };
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}/roster`) {
        return jsonResponse({ academic_group: detail, members: [] });
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches`
      ) {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderGroupDetail(detail.slug);

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Reopen cohort" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: "Reopen cohort" }));

    const reopenCheckbox = screen.getByLabelText(
      /Reopen group/i,
    ) as HTMLInputElement;
    const clearEndCheckbox = screen.getByLabelText(
      /Clear effective end date/i,
    ) as HTMLInputElement;
    expect(reopenCheckbox.checked).toBe(true);
    expect(clearEndCheckbox.checked).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

    await waitFor(() => {
      expect(patchCalls).toHaveLength(1);
    });
    expect(patchCalls[0]).toEqual({
      clear_closed_at: true,
      clear_effective_to: true,
    });
    await waitFor(() => {
      expect(screen.getByText("OPEN")).toBeInTheDocument();
    });
  });

  it("queries /api/v1/sessions with limit=200 and displays truncation banner when total_count > items.length", async () => {
    const detail = makeGroupDetail();
    const sessionUrls: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("STUDENT"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}/roster`) {
        return jsonResponse({ academic_group: detail, members: [] });
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches`
      ) {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/sessions") {
        sessionUrls.push(url.search);
        return jsonResponse({
          items: [
            {
              id: "44444444-4444-4444-4444-444444444444",
              anchor_id: "sess0001",
              slug: "lecture-1-sess0001",
              title: "Lecture 1",
              group_type: "ACADEMIC",
              subject_id: null,
              subject_code: "CS101",
              subject_name: "Algorithms",
              instructor_id: "22222222-2222-2222-2222-222222222222",
              instructor_name: "Dr. Rao",
              lifecycle_state: "ENDED",
              started_at: "2026-06-01T09:00:00Z",
              ended_at: "2026-06-01T10:00:00Z",
              editable_until: "2026-06-02T10:00:00Z",
              created_at: "2026-06-01T09:00:00Z",
              updated_at: "2026-06-01T10:00:00Z",
              groups: [],
            },
          ],
          total_count: 250,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderGroupDetail(detail.slug);

    await waitFor(() => {
      expect(
        screen.getByText("Showing 1 of 250 teaching sessions."),
      ).toBeInTheDocument();
    });
    expect(sessionUrls[0]).toContain("limit=200");
    expect(
      screen.getByRole("link", { name: "View all in Sessions" }),
    ).toHaveAttribute("href", "/sessions");
  });

  it("shows Sub-batches tab read-only for FACULTY/STUDENT and renders sub_batch badges on roster and sessions", async () => {
    const detail = makeGroupDetail();
    const subBatches: AcademicSubBatch[] = [
      {
        id: "sb-1",
        academic_group_id: detail.id,
        anchor_id: "SB-1",
        name: "A1",
        active_student_count: 1,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ];
    const members: RosterMember[] = [
      {
        membership_id: "mem-1",
        student_id: "stu-1",
        name: "Asha Student",
        email: "asha@inst.edu",
        enrollment_number: "ENR-001",
        started_at: "2026-01-05T00:00:00Z",
        ended_at: null,
        is_active: true,
        origin_intake: null,
        sub_batch: { id: "sb-1", name: "A1" },
      },
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("FACULTY"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}/roster`) {
        return jsonResponse({ academic_group: detail, members });
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches`
      ) {
        return jsonResponse({ items: subBatches });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({
          items: [
            {
              id: "sess-1",
              anchor_id: "TS-1",
              slug: "lab-1",
              title: "Lab 1",
              group_type: "ACADEMIC",
              subject_id: "sub-1",
              subject_code: "CS101",
              subject_name: "Algorithms",
              sub_batch: { id: "sb-1", name: "A1" },
              instructor_id: "viewer-1",
              instructor_name: "Viewer User",
              lifecycle_state: "LIVE",
              started_at: "2026-06-01T09:00:00Z",
              created_at: "2026-06-01T09:00:00Z",
              updated_at: "2026-06-01T09:00:00Z",
              groups: [],
            },
          ],
          total_count: 1,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderGroupDetail(detail.slug);

    await waitFor(() => {
      expect(screen.getByText("Lab 1")).toBeInTheDocument();
    });
    expect(screen.getByText("Sub-batch: A1")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("tab", { name: /Roster/i }));
    const ashaRow = (await screen.findByText("Asha Student")).closest("tr");
    expect(ashaRow).not.toBeNull();
    expect(
      within(ashaRow as HTMLElement).getByText("Sub-batch: A1"),
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole("tab", { name: /Sub-batches/i }));
    const panel = await screen.findByRole("tabpanel", { name: /Sub-batches/i });
    expect(within(panel).getByText("A1")).toBeInTheDocument();
    expect(within(panel).getByText("1")).toBeInTheDocument();
    expect(
      within(panel).queryByRole("button", { name: /Create sub-batch/i }),
    ).not.toBeInTheDocument();
    expect(
      within(panel).queryByRole("button", { name: /Rename/i }),
    ).not.toBeInTheDocument();
    expect(
      within(panel).queryByRole("button", { name: /Apply sub-batch update/i }),
    ).not.toBeInTheDocument();
  });

  it("allows ADMIN to create, rename, and bulk-assign/remove sub-batch memberships", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-sb-1",
    );

    const detail = makeGroupDetail();
    let subBatches: AcademicSubBatch[] = [
      {
        id: "sb-1",
        academic_group_id: detail.id,
        anchor_id: "SB-1",
        name: "A1",
        active_student_count: 1,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ];
    let members: RosterMember[] = [
      {
        membership_id: "mem-1",
        student_id: "stu-1",
        name: "Asha Student",
        email: "asha@inst.edu",
        enrollment_number: "ENR-001",
        started_at: "2026-01-05T00:00:00Z",
        ended_at: null,
        is_active: true,
        sub_batch: { id: "sb-1", name: "A1" },
      },
      {
        membership_id: "mem-2",
        student_id: "stu-2",
        name: "Vikram Student",
        email: "vikram@inst.edu",
        enrollment_number: "ENR-002",
        started_at: "2026-01-05T00:00:00Z",
        ended_at: null,
        is_active: true,
        sub_batch: null,
      },
    ];

    const createCalls: unknown[] = [];
    const renameCalls: unknown[] = [];
    const membershipCalls: unknown[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("ADMIN"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}/roster`) {
        return jsonResponse({ academic_group: detail, members });
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches` &&
        req.method === "GET"
      ) {
        return jsonResponse({ items: subBatches });
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches` &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text()) as { name: string };
        createCalls.push(body);
        const created: AcademicSubBatch = {
          id: "sb-2",
          academic_group_id: detail.id,
          anchor_id: "SB-2",
          name: body.name,
          active_student_count: 0,
          created_at: "2026-01-02T00:00:00Z",
          updated_at: "2026-01-02T00:00:00Z",
        };
        subBatches = [...subBatches, created];
        return jsonResponse(created, 201);
      }
      if (
        url.pathname ===
          `/api/v1/academic-groups/${detail.slug}/sub-batches/sb-2` &&
        req.method === "PATCH"
      ) {
        const body = JSON.parse(await req.clone().text()) as { name: string };
        renameCalls.push(body);
        subBatches = subBatches.map((sb) =>
          sb.id === "sb-2" ? { ...sb, name: body.name } : sb,
        );
        return jsonResponse(subBatches.find((sb) => sb.id === "sb-2"));
      }
      if (
        url.pathname ===
          `/api/v1/academic-groups/${detail.slug}/sub-batches/memberships` &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text()) as {
          assignments: Array<{
            student_id: string;
            sub_batch_id?: string | null;
          }>;
          effective_at?: string | null;
        };
        membershipCalls.push(body);
        members = members.map((m) => {
          const match = body.assignments.find(
            (a) => a.student_id === m.student_id,
          );
          if (!match) {
            return m;
          }
          const nextSb = match.sub_batch_id
            ? subBatches.find((sb) => sb.id === match.sub_batch_id)
            : null;
          return {
            ...m,
            sub_batch: nextSb ? { id: nextSb.id, name: nextSb.name } : null,
          };
        });
        return jsonResponse({
          updated_count: body.assignments.length,
          skipped_count: 0,
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderGroupDetail(detail.slug);

    const subBatchesTab = await screen.findByRole("tab", {
      name: /Sub-batches/i,
    });
    fireEvent.click(subBatchesTab);

    const panel = await screen.findByRole("tabpanel", { name: /Sub-batches/i });

    fireEvent.change(within(panel).getByLabelText("Sub-batch name"), {
      target: { value: "A2" },
    });
    fireEvent.click(
      within(panel).getByRole("button", { name: "Create sub-batch" }),
    );

    await waitFor(() => {
      expect(createCalls).toEqual([{ name: "A2" }]);
      expect(
        within(panel).getByRole("cell", { name: "A2" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(within(panel).getByRole("button", { name: "Rename A2" }));
    fireEvent.change(within(panel).getByLabelText("Rename sub-batch A2"), {
      target: { value: "Lab-A2" },
    });
    fireEvent.click(within(panel).getByRole("button", { name: "Save" }));

    await waitFor(() => {
      expect(renameCalls).toEqual([{ name: "Lab-A2" }]);
      expect(
        within(panel).getByRole("cell", { name: "Lab-A2" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(
      within(panel).getByRole("checkbox", { name: /Vikram Student/i }),
    );
    fireEvent.click(
      within(panel).getByRole("combobox", { name: "Target sub-batch" }),
    );
    fireEvent.click(
      await within(panel).findByRole("option", { name: "Lab-A2" }),
    );
    fireEvent.click(
      within(panel).getByRole("button", { name: "Apply sub-batch update" }),
    );

    await waitFor(() => {
      expect(membershipCalls).toHaveLength(1);
    });
    expect(membershipCalls[0]).toEqual({
      assignments: [{ student_id: "stu-2", sub_batch_id: "sb-2" }],
      effective_at: null,
    });

    // Remove Asha from sub-batch
    fireEvent.click(
      within(panel).getByRole("checkbox", { name: /Asha Student/i }),
    );
    fireEvent.click(
      within(panel).getByRole("combobox", { name: "Target sub-batch" }),
    );
    fireEvent.click(
      await within(panel).findByRole("option", {
        name: "Remove from sub-batch (unassign)",
      }),
    );
    fireEvent.click(
      within(panel).getByRole("button", { name: "Apply sub-batch update" }),
    );

    await waitFor(() => {
      expect(membershipCalls).toHaveLength(2);
    });
    expect(membershipCalls[1]).toEqual({
      assignments: [{ student_id: "stu-1", sub_batch_id: null }],
      effective_at: null,
    });
  });

  it("supports sub_batch_id in PlacementDialog (place, progression, correction) and enforces clear_sub_batch mutual exclusivity", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-place-sb",
    );

    const detail = makeGroupDetail();
    const targetGroup = makeGroupDetail({
      id: "grp-2",
      anchor_id: "ag-2",
      slug: "btech-cse-2024-s4-ag-2",
      label: "BTech / CSE / 2024 / S4",
      canonical_key: "btech|cse|2024|s4",
    });

    const subBatchesBySlug: Record<string, AcademicSubBatch[]> = {
      [detail.slug]: [
        {
          id: "sb-1",
          academic_group_id: detail.id,
          anchor_id: "SB-1",
          name: "A1",
          active_student_count: 1,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        },
        {
          id: "sb-2",
          academic_group_id: detail.id,
          anchor_id: "SB-2",
          name: "A2",
          active_student_count: 0,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        },
      ],
      [targetGroup.slug]: [
        {
          id: "sb-target-1",
          academic_group_id: targetGroup.id,
          anchor_id: "SB-3",
          name: "B1",
          active_student_count: 0,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        },
      ],
    };

    const members: RosterMember[] = [
      {
        membership_id: "mem-1",
        student_id: "stu-1",
        name: "Asha Student",
        email: "asha@inst.edu",
        enrollment_number: "ENR-001",
        started_at: "2026-01-05T00:00:00Z",
        ended_at: null,
        is_active: true,
        sub_batch: { id: "sb-1", name: "A1" },
      },
    ];

    const placeCalls: unknown[] = [];
    const transitionCalls: unknown[] = [];
    const correctionCalls: unknown[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("ADMIN"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === `/api/v1/academic-groups/${detail.slug}/roster`) {
        return jsonResponse({ academic_group: detail, members });
      }
      if (
        url.pathname === `/api/v1/academic-groups/${detail.slug}/sub-batches`
      ) {
        return jsonResponse({ items: subBatchesBySlug[detail.slug] });
      }
      if (
        url.pathname ===
        `/api/v1/academic-groups/${targetGroup.slug}/sub-batches`
      ) {
        return jsonResponse({ items: subBatchesBySlug[targetGroup.slug] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({
          items: [detail, targetGroup],
          total_count: 2,
        });
      }
      if (url.pathname === "/api/v1/people") {
        return jsonResponse({
          items: [
            {
              id: "stu-9",
              name: "New Student",
              email: "new@inst.edu",
              phone: null,
              account_status: "ACTIVE",
              roles: ["STUDENT"],
              enrollment_number: "ENR-009",
              employee_id: null,
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
          total_count: 1,
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/placements" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text());
        placeCalls.push(body);
        return jsonResponse(
          {
            id: "mem-9",
            academic_group_id: detail.id,
            student_id: "stu-9",
            started_at: "2026-01-05T00:00:00Z",
            created_at: "2026-01-05T00:00:00Z",
          },
          201,
        );
      }
      if (
        url.pathname === "/api/v1/academic-groups/placements/transition" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text());
        transitionCalls.push(body);
        return jsonResponse({
          id: "mem-1",
          academic_group_id: targetGroup.id,
          student_id: "stu-1",
          started_at: "2026-06-01T00:00:00Z",
          created_at: "2026-06-01T00:00:00Z",
        });
      }
      if (
        url.pathname === "/api/v1/academic-groups/placements/correction" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text());
        correctionCalls.push(body);
        return jsonResponse({
          id: "mem-1",
          academic_group_id: body.target_academic_group_id,
          student_id: "stu-1",
          started_at: "2026-01-05T00:00:00Z",
          created_at: "2026-01-05T00:00:00Z",
        });
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderGroupDetail(detail.slug);
    await screen.findByRole("heading", { name: detail.label });

    fireEvent.click(screen.getByRole("tab", { name: /Roster/i }));
    await screen.findByText("Asha Student");

    fireEvent.click(screen.getByRole("button", { name: "Place student" }));
    const placeDialog = await screen.findByRole("dialog");
    fireEvent.click(
      within(placeDialog).getByRole("combobox", { name: "Student" }),
    );
    fireEvent.click(
      await within(placeDialog).findByRole("option", { name: /New Student/i }),
    );
    fireEvent.click(
      within(placeDialog).getByRole("combobox", {
        name: "Sub-batch (optional)",
      }),
    );
    fireEvent.click(
      await within(placeDialog).findByRole("option", { name: "A1" }),
    );
    fireEvent.click(
      within(placeDialog).getByRole("button", { name: "Place student" }),
    );

    await waitFor(() => {
      expect(placeCalls).toHaveLength(1);
    });
    expect(placeCalls[0]).toMatchObject({
      student_id: "stu-9",
      academic_group_id: detail.id,
      sub_batch_id: "sb-1",
    });

    fireEvent.click(screen.getByRole("button", { name: "Progression" }));
    const progDialog = await screen.findByRole("dialog");
    fireEvent.click(
      within(progDialog).getByRole("combobox", {
        name: "Target academic group",
      }),
    );
    fireEvent.click(
      await within(progDialog).findByRole("option", {
        name: targetGroup.label,
      }),
    );
    fireEvent.click(
      await within(progDialog).findByRole("combobox", {
        name: "Sub-batch (optional)",
      }),
    );
    fireEvent.click(
      await within(progDialog).findByRole("option", { name: "B1" }),
    );
    fireEvent.click(
      within(progDialog).getByRole("button", { name: "Run progression" }),
    );

    await waitFor(() => {
      expect(transitionCalls).toHaveLength(1);
    });
    expect(transitionCalls[0]).toMatchObject({
      student_id: "stu-1",
      target_academic_group_id: targetGroup.id,
      sub_batch_id: "sb-target-1",
    });

    fireEvent.click(screen.getByRole("button", { name: "Correction" }));
    const corrDialog = await screen.findByRole("dialog");
    fireEvent.click(
      within(corrDialog).getByRole("combobox", {
        name: "Target academic group",
      }),
    );
    fireEvent.click(
      await within(corrDialog).findByRole("option", { name: detail.label }),
    );

    const sbCombo = await within(corrDialog).findByRole("combobox", {
      name: "Sub-batch (optional)",
    });
    fireEvent.click(sbCombo);
    fireEvent.click(
      await within(corrDialog).findByRole("option", { name: "A2" }),
    );

    const clearCheckbox = within(corrDialog).getByRole("checkbox", {
      name: /Clear sub-batch/i,
    }) as HTMLInputElement;
    fireEvent.click(clearCheckbox);
    expect(clearCheckbox.checked).toBe(true);
    expect(sbCombo).toBeDisabled();

    fireEvent.click(
      within(corrDialog).getByRole("button", { name: "Apply correction" }),
    );

    await waitFor(() => {
      expect(correctionCalls).toHaveLength(1);
    });
    expect(correctionCalls[0]).toEqual({
      student_id: "stu-1",
      target_academic_group_id: detail.id,
      clear_sub_batch: true,
    });
  });
});
