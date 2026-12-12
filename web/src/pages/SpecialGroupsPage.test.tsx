import "@testing-library/jest-dom/vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import type {
  CurrentPersonResponse,
  Role,
  SpecialGroupDetail,
} from "../api/client";
import { AuthProvider } from "../auth/AuthProvider";
import { SpecialGroupsPage } from "./SpecialGroupsPage";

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
    enrollment_number: activeRole === "STUDENT" ? "ENR-10" : null,
    employee_id: activeRole === "STUDENT" ? null : "EMP-10",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 0,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
  };
}

function makeSpecialGroup(
  overrides: Partial<SpecialGroupDetail> = {},
): SpecialGroupDetail {
  return {
    id: "sg-1",
    anchor_id: "sg-a1",
    slug: "robotics-lab-sg-a1",
    name: "Robotics Lab",
    description: "Autonomous systems lab",
    effective_from: "2026-01-10",
    effective_to: null,
    closed_at: null,
    lifecycle_state: "OPEN",
    created_at: "2026-01-10T00:00:00Z",
    updated_at: "2026-01-10T00:00:00Z",
    members: [],
    instructors: [],
    ...overrides,
  };
}

const WORKSPACE_SUMMARY = {
  hierarchy_configured: true,
  business_today: "2026-08-15",
  academic_group_count: 0,
  special_group_count: 1,
  session_count: 0,
  subject_count: 0,
  person_count: 1,
};

function renderSpecialGroups(initialEntry: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <AuthProvider>
          <Routes>
            <Route path="/special-groups" element={<SpecialGroupsPage />} />
            <Route
              path="/special-groups/:slug"
              element={<SpecialGroupsPage />}
            />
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

describe("SpecialGroupsPage", () => {
  it("uses workspace-summary business_today as default effective_from when creating a special group", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("ADMIN"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/special-groups") {
        return jsonResponse({ items: [] });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderSpecialGroups("/special-groups");

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Create special group" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "Create special group" }),
    );

    await waitFor(() => {
      expect(
        (screen.getByLabelText("Effective from") as HTMLInputElement).value,
      ).toBe("2026-08-15");
    });
  });

  it("supports CloseSpecialGroupDialog close_now vs scheduled close validation", async () => {
    let detail = makeSpecialGroup();
    const patchCalls: unknown[] = [];
    let summaryFetchCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("ADMIN"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        summaryFetchCount += 1;
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (
        url.pathname === `/api/v1/special-groups/${detail.slug}` &&
        req.method === "GET"
      ) {
        return jsonResponse(detail);
      }
      if (
        url.pathname === `/api/v1/special-groups/${detail.slug}` &&
        req.method === "PATCH"
      ) {
        const body = JSON.parse(await req.clone().text());
        patchCalls.push(body);
        detail = {
          ...detail,
          effective_to: body.effective_to ?? detail.effective_to,
          lifecycle_state: body.close_now ? "CLOSED" : detail.lifecycle_state,
          closed_at: body.close_now ? "2026-08-15T10:00:00Z" : detail.closed_at,
        };
        return jsonResponse(detail);
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderSpecialGroups(`/special-groups/${detail.slug}`);

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Close group" }),
      ).toBeInTheDocument();
    });
    const initialSummaryFetches = summaryFetchCount;

    fireEvent.click(screen.getByRole("button", { name: "Close group" }));

    const closeNowRadio = screen.getByLabelText(
      /Close now \(immediate\)/i,
    ) as HTMLInputElement;
    const scheduleRadio = screen.getByLabelText(
      /Schedule future close/i,
    ) as HTMLInputElement;
    expect(closeNowRadio.checked).toBe(true);
    expect(scheduleRadio.checked).toBe(false);

    // Reject close_now: true + future effective_to > business_today
    fireEvent.change(screen.getByLabelText("Close date (effective_to)"), {
      target: { value: "2026-09-01" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Confirm close group" }),
    );

    expect(
      screen.getByText(
        /Close date cannot be in the future when closing immediately/i,
      ),
    ).toBeInTheDocument();
    expect(patchCalls).toHaveLength(0);

    // Reject close_now: false + effective_to <= business_today
    fireEvent.click(scheduleRadio);
    fireEvent.change(screen.getByLabelText("Close date (effective_to)"), {
      target: { value: "2026-08-15" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Confirm close group" }),
    );

    expect(
      screen.getByText(/Scheduled close date must be after today/i),
    ).toBeInTheDocument();
    expect(patchCalls).toHaveLength(0);

    // Submit valid immediate close with optional blank effective_to
    fireEvent.click(closeNowRadio);
    fireEvent.change(screen.getByLabelText("Close date (effective_to)"), {
      target: { value: "" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Confirm close group" }),
    );

    await waitFor(() => {
      expect(patchCalls).toHaveLength(1);
    });
    expect(patchCalls[0]).toEqual({ close_now: true });
    await waitFor(() => {
      expect(screen.getByText("CLOSED")).toBeInTheDocument();
    });
    expect(summaryFetchCount).toBeGreaterThan(initialSummaryFetches);
  });

  it("supports Edit and Reopen on SpecialGroupDetailView and hides controls for FACULTY/STUDENT", async () => {
    let detail = makeSpecialGroup({
      lifecycle_state: "CLOSED",
      effective_to: "2026-08-01",
      closed_at: "2026-08-01T12:00:00Z",
    });
    const patchCalls: unknown[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("MANAGEMENT"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (
        url.pathname === `/api/v1/special-groups/${detail.slug}` &&
        req.method === "GET"
      ) {
        return jsonResponse(detail);
      }
      if (
        url.pathname === `/api/v1/special-groups/${detail.slug}` &&
        req.method === "PATCH"
      ) {
        const body = JSON.parse(await req.clone().text());
        patchCalls.push(body);
        detail = {
          ...detail,
          name: body.name ?? detail.name,
          description: body.clear_description
            ? null
            : (body.description ?? detail.description),
          effective_from: body.effective_from ?? detail.effective_from,
          effective_to: body.clear_effective_to
            ? null
            : (body.effective_to ?? detail.effective_to),
          closed_at: body.clear_closed_at ? null : detail.closed_at,
          lifecycle_state: body.clear_closed_at
            ? "OPEN"
            : detail.lifecycle_state,
        };
        return jsonResponse(detail);
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = renderSpecialGroups(`/special-groups/${detail.slug}`);

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Reopen group" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: "Reopen group" }));

    const reopenCheckbox = screen.getByLabelText(
      /Reopen special group/i,
    ) as HTMLInputElement;
    const clearEndCheckbox = screen.getByLabelText(
      /Clear effective end date/i,
    ) as HTMLInputElement;
    expect(reopenCheckbox.checked).toBe(true);
    expect(clearEndCheckbox.checked).toBe(true);

    fireEvent.change(screen.getByLabelText("Name"), {
      target: { value: "Robotics Lab II" },
    });
    fireEvent.click(screen.getByLabelText(/Clear description/i));
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

    await waitFor(() => {
      expect(patchCalls).toHaveLength(1);
    });
    expect(patchCalls[0]).toEqual({
      name: "Robotics Lab II",
      clear_description: true,
      clear_closed_at: true,
      clear_effective_to: true,
    });
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Robotics Lab II" }),
      ).toBeInTheDocument();
      expect(screen.getByText("OPEN")).toBeInTheDocument();
    });

    unmount();

    // Non-management roles must not see Edit/Close/Reopen controls
    vi.restoreAllMocks();
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("FACULTY"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === `/api/v1/special-groups/${detail.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [], total_count: 0 });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderSpecialGroups(`/special-groups/${detail.slug}`);

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Robotics Lab II" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("button", { name: "Edit group" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Close group" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Reopen group" }),
    ).not.toBeInTheDocument();
  });

  it("queries /api/v1/sessions with limit=200 and displays truncation banner when total_count > items.length", async () => {
    const detail = makeSpecialGroup();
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
      if (url.pathname === `/api/v1/special-groups/${detail.slug}`) {
        return jsonResponse(detail);
      }
      if (url.pathname === "/api/v1/sessions") {
        sessionUrls.push(url.search);
        return jsonResponse({
          items: [
            {
              id: "55555555-5555-5555-5555-555555555555",
              anchor_id: "sess0002",
              slug: "workshop-1-sess0002",
              title: "Workshop 1",
              group_type: "SPECIAL",
              subject_id: null,
              subject_code: null,
              subject_name: null,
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

    renderSpecialGroups(`/special-groups/${detail.slug}`);

    await waitFor(() => {
      expect(
        screen.getByText("Showing 1 of 250 teaching sessions."),
      ).toBeInTheDocument();
    });
    expect(sessionUrls[0]).toContain("limit=200");
    expect(
      screen.getByRole("heading", { name: "Teaching sessions (250)" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "View all in Sessions" }),
    ).toHaveAttribute("href", "/sessions");
  });

  it("hides Bulk roster overhaul for FACULTY and supports target-roster Preview -> row_errors block -> Apply with 409 refresh", async () => {
    const sg1 = makeSpecialGroup({
      id: "11111111-1111-1111-1111-111111111111",
      anchor_id: "sg000001",
      slug: "robotics-lab-sg000001",
      name: "Robotics Lab",
    });
    const sg2 = makeSpecialGroup({
      id: "22222222-2222-2222-2222-222222222222",
      anchor_id: "sg000002",
      slug: "ai-guild-sg000002",
      name: "AI Guild",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("FACULTY"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/special-groups") {
        return jsonResponse({ items: [sg1, sg2] });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { unmount } = renderSpecialGroups("/special-groups");
    await waitFor(() => {
      expect(screen.getByText("Robotics Lab")).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("button", { name: /Bulk roster overhaul/i }),
    ).not.toBeInTheDocument();
    unmount();

    vi.restoreAllMocks();
    const previewBodies: unknown[] = [];
    const applyBodies: unknown[] = [];
    let previewCount = 0;
    let applyCount = 0;
    let summaryFetchCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("ADMIN"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        summaryFetchCount += 1;
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/special-groups") {
        return jsonResponse({ items: [sg1, sg2] });
      }
      if (url.pathname === "/api/v1/people") {
        return jsonResponse({ items: [] });
      }
      if (
        url.pathname === "/api/v1/special-groups/roster-overhaul/preview" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text());
        previewBodies.push(body);
        previewCount += 1;
        if (previewCount === 1) {
          return jsonResponse({
            revision: "rev-1",
            groups: [
              {
                special_group_id: sg1.id,
                name: sg1.name,
                anchor_id: sg1.anchor_id,
                added: 1,
                removed: 0,
                moved_in: 0,
                moved_out: 0,
                unchanged: 0,
                final_count: 1,
              },
            ],
            row_errors: [
              {
                special_group_id: sg1.id,
                identifier: "missing@inst.edu",
                row_index: 1,
                error_code: "NOT_FOUND",
                error_message: "Person not found",
              },
            ],
          });
        }
        return jsonResponse({
          revision: previewCount === 2 ? "rev-1" : "rev-2",
          groups: [
            {
              special_group_id: sg1.id,
              name: sg1.name,
              anchor_id: sg1.anchor_id,
              added: 1,
              removed: 0,
              moved_in: 0,
              moved_out: 1,
              unchanged: 0,
              final_count: 1,
            },
          ],
          row_errors: [],
        });
      }
      if (
        url.pathname === "/api/v1/special-groups/roster-overhaul/apply" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text());
        applyBodies.push(body);
        applyCount += 1;
        if (applyCount === 1) {
          return jsonResponse(
            {
              code: "REVISION_CONFLICT",
              message: "Special group roster changed concurrently.",
            },
            409,
          );
        }
        return jsonResponse({
          revision: "rev-3",
          applied_adds: 1,
          applied_removes: 0,
          applied_moves: 1,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderSpecialGroups("/special-groups");
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /Bulk roster overhaul/i }),
      ).toBeInTheDocument();
    });
    const initialSummaryFetches = summaryFetchCount;

    fireEvent.click(
      screen.getByRole("button", { name: /Bulk roster overhaul/i }),
    );

    const groupSelect = screen.getByLabelText(/Target special group/i);
    fireEvent.change(groupSelect, { target: { value: sg1.id } });

    const identifiersInput = screen.getByLabelText(/Identifiers/i);
    fireEvent.change(identifiersInput, {
      target: { value: "alice@inst.edu\nmissing@inst.edu" },
    });

    fireEvent.click(screen.getByRole("button", { name: /Preview overhaul/i }));

    await waitFor(() => {
      expect(screen.getByText("missing@inst.edu")).toBeInTheDocument();
      expect(screen.getByText("NOT_FOUND")).toBeInTheDocument();
    });
    expect(
      screen.getByRole("button", { name: /Apply overhaul/i }),
    ).toBeDisabled();

    fireEvent.change(identifiersInput, {
      target: { value: "alice@inst.edu" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Preview overhaul/i }));

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /Apply overhaul/i }),
      ).not.toBeDisabled();
    });

    fireEvent.click(screen.getByRole("button", { name: /Apply overhaul/i }));

    await waitFor(() => {
      expect(
        screen.getByText(/Special group roster changed concurrently/i),
      ).toBeInTheDocument();
    });
    expect(applyBodies[0]).toMatchObject({ expected_revision: "rev-1" });

    fireEvent.click(screen.getByRole("button", { name: /Refresh preview/i }));
    await waitFor(() => {
      expect(previewCount).toBe(3);
    });

    fireEvent.click(screen.getByRole("button", { name: /Apply overhaul/i }));
    await waitFor(() => {
      expect(applyBodies).toHaveLength(2);
    });
    expect(applyBodies[1]).toMatchObject({ expected_revision: "rev-2" });
    expect(summaryFetchCount).toBeGreaterThan(initialSummaryFetches);
  });

  it("supports delta operations (Add/Remove/Move) in Bulk roster overhaul", async () => {
    const sg1 = makeSpecialGroup({
      id: "11111111-1111-1111-1111-111111111111",
      anchor_id: "sg000001",
      slug: "robotics-lab-sg000001",
      name: "Robotics Lab",
    });
    const sg2 = makeSpecialGroup({
      id: "22222222-2222-2222-2222-222222222222",
      anchor_id: "sg000002",
      slug: "ai-guild-sg000002",
      name: "AI Guild",
    });
    const previewBodies: unknown[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("MANAGEMENT"));
      }
      if (url.pathname === "/api/v1/workspace-summary") {
        return jsonResponse(WORKSPACE_SUMMARY);
      }
      if (url.pathname === "/api/v1/special-groups") {
        return jsonResponse({ items: [sg1, sg2] });
      }
      if (url.pathname === "/api/v1/people") {
        return jsonResponse({
          items: [
            {
              id: "33333333-3333-3333-3333-333333333333",
              name: "Alice Student",
              email: "alice@inst.edu",
              phone: null,
              account_status: "ACTIVE",
              roles: ["STUDENT"],
              google_linked: false,
              enrollment_number: "ENR-01",
              employee_id: null,
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (
        url.pathname === "/api/v1/special-groups/roster-overhaul/preview" &&
        req.method === "POST"
      ) {
        previewBodies.push(JSON.parse(await req.clone().text()));
        return jsonResponse({
          revision: "rev-delta-1",
          groups: [
            {
              special_group_id: sg1.id,
              name: sg1.name,
              anchor_id: sg1.anchor_id,
              added: 0,
              removed: 0,
              moved_in: 0,
              moved_out: 1,
              unchanged: 0,
              final_count: 0,
            },
            {
              special_group_id: sg2.id,
              name: sg2.name,
              anchor_id: sg2.anchor_id,
              added: 0,
              removed: 0,
              moved_in: 1,
              moved_out: 0,
              unchanged: 0,
              final_count: 1,
            },
          ],
          row_errors: [],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    renderSpecialGroups("/special-groups");
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /Bulk roster overhaul/i }),
      ).toBeInTheDocument();
    });
    fireEvent.click(
      screen.getByRole("button", { name: /Bulk roster overhaul/i }),
    );

    fireEvent.click(screen.getByRole("button", { name: /Delta operations/i }));

    await waitFor(() => {
      expect(screen.getByLabelText(/Operation type/i)).toBeInTheDocument();
    });
    fireEvent.change(screen.getByLabelText(/Operation type/i), {
      target: { value: "MOVE" },
    });

    const personInput = screen.getByRole("combobox", { name: "Person" });
    fireEvent.focus(personInput);
    fireEvent.change(personInput, { target: { value: "Alice" } });
    fireEvent.click(
      await screen.findByRole("option", { name: /Alice Student/i }),
    );

    fireEvent.change(screen.getByLabelText(/From special group/i), {
      target: { value: sg1.id },
    });
    fireEvent.change(screen.getByLabelText(/To special group/i), {
      target: { value: sg2.id },
    });

    fireEvent.click(screen.getByRole("button", { name: /Queue operation/i }));
    fireEvent.click(screen.getByRole("button", { name: /Preview overhaul/i }));

    await waitFor(() => {
      expect(previewBodies).toHaveLength(1);
    });
    expect(previewBodies[0]).toEqual({
      moves: [
        {
          person_id: "33333333-3333-3333-3333-333333333333",
          from_special_group_id: sg1.id,
          to_special_group_id: sg2.id,
        },
      ],
    });
  });
});
