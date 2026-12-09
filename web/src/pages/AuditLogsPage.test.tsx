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
import type { AuditLogEntry, CurrentPersonResponse } from "../api/client";

function makePerson(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "11111111-1111-1111-1111-111111111111",
    name: "Asha Mehta",
    email: "asha@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["ADMIN"],
    active_role: "ADMIN",
    has_password: true,
    google_linked: true,
    enrollment_number: null,
    employee_id: "EMP-100",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 0,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
    ...overrides,
  };
}

function makeAuditEntry(
  index: number,
  overrides: Partial<AuditLogEntry> = {},
): AuditLogEntry {
  return {
    id: `00000000-0000-0000-0000-${String(index).padStart(12, "0")}`,
    actor_id: "11111111-1111-1111-1111-111111111111",
    actor_name: "Asha Mehta",
    actor_email: "asha@inst.edu",
    actor_active_role: "ADMIN",
    operation: "session.create",
    target_type: "teaching_session",
    target_id: `sess-${index}`,
    outcome: "SUCCESS",
    metadata: { anchor_id: `anc0000${index}` },
    request_id: `req-${index}`,
    created_at: "2026-12-05T10:15:30Z",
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
});

describe("AuditLogsPage", () => {
  it("supports outcome, operation prefix, search, date range filters, Clear filters, monospace IDs, and pagination", async () => {
    const admin = makePerson({ active_role: "MANAGEMENT" });

    const allEntries: AuditLogEntry[] = [
      makeAuditEntry(1, {
        operation: "auth.login",
        outcome: "FAILURE",
        actor_id: null,
        actor_name: "",
        actor_email: "bad@inst.edu",
        actor_active_role: "ANONYMOUS",
        target_type: "person_session",
        target_id: "anonymous-target-1",
        request_id: "req-fail-1",
        metadata: { error_code: "INVALID_CREDENTIALS" },
      }),
      ...Array.from({ length: 27 }, (_, idx) =>
        makeAuditEntry(idx + 2, {
          operation: "session.create",
          outcome: "SUCCESS",
        }),
      ),
    ];

    const recordedQueries: Array<{
      outcome: string | null;
      operation: string | null;
      q: string | null;
      from: string | null;
      to: string | null;
      limit: string | null;
      offset: string | null;
    }> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(admin);
      }
      if (url.pathname === "/api/v1/audit-logs") {
        const outcome = url.searchParams.get("outcome");
        const operation = url.searchParams.get("operation");
        const q = url.searchParams.get("q");
        const from = url.searchParams.get("from");
        const to = url.searchParams.get("to");
        const limit = Number(url.searchParams.get("limit") ?? "25");
        const offset = Number(url.searchParams.get("offset") ?? "0");
        recordedQueries.push({
          outcome,
          operation,
          q,
          from,
          to,
          limit: String(limit),
          offset: String(offset),
        });

        const filtered = allEntries.filter((entry) => {
          if (outcome && outcome !== "ALL" && entry.outcome !== outcome) {
            return false;
          }
          if (
            operation &&
            !entry.operation.toLowerCase().startsWith(operation.toLowerCase())
          ) {
            return false;
          }
          if (q) {
            const ql = q.toLowerCase();
            const hay = [
              entry.actor_name,
              entry.actor_email,
              entry.operation,
              entry.target_type,
              entry.target_id,
            ]
              .join(" ")
              .toLowerCase();
            if (!hay.includes(ql)) {
              return false;
            }
          }
          return true;
        });

        return jsonResponse({
          items: filtered.slice(offset, offset + limit),
          total: filtered.length,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/audit-logs"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Audit logs" }),
      ).toBeInTheDocument();
      expect(
        screen.getByText("Showing 1–25 of 28 records"),
      ).toBeInTheDocument();
    });

    // Verify monospace IDs & active role tags render
    const tableRegion = screen.getByRole("region", {
      name: "Audit log records",
    });
    expect(within(tableRegion).getByText("req-fail-1")).toBeInTheDocument();
    expect(
      within(tableRegion).getByText("anonymous-target-1"),
    ).toBeInTheDocument();
    expect(within(tableRegion).getByText("ANONYMOUS")).toBeInTheDocument();
    expect(within(tableRegion).getByText("FAILURE")).toBeInTheDocument();

    // Pagination Next -> page 2
    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await waitFor(() => {
      expect(
        screen.getByText("Showing 26–28 of 28 records"),
      ).toBeInTheDocument();
    });

    // Filter by outcome, operation prefix, q, from, to
    fireEvent.change(screen.getByLabelText("Outcome"), {
      target: { value: "FAILURE" },
    });
    fireEvent.change(screen.getByLabelText("Operation prefix"), {
      target: { value: "auth." },
    });
    fireEvent.change(screen.getByLabelText("Search actor or target"), {
      target: { value: "bad@inst.edu" },
    });
    fireEvent.change(screen.getByLabelText("From date"), {
      target: { value: "2026-12-01" },
    });
    fireEvent.change(screen.getByLabelText("To date"), {
      target: { value: "2026-12-05" },
    });

    await waitFor(() => {
      expect(
        recordedQueries.some(
          (q) =>
            q.outcome === "FAILURE" &&
            q.operation === "auth." &&
            q.q === "bad@inst.edu" &&
            q.from === "2026-12-01T00:00:00Z" &&
            q.to === "2026-12-05T23:59:59Z" &&
            q.offset === "0",
        ),
      ).toBe(true);
    });
    expect(screen.getByText("Showing 1–1 of 1 records")).toBeInTheDocument();

    // Clear filters resets all controls and returns all 28 records
    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    await waitFor(() => {
      expect(screen.getByLabelText("Outcome")).toHaveValue("ALL");
      expect(screen.getByLabelText("Operation prefix")).toHaveValue("");
      expect(screen.getByLabelText("Search actor or target")).toHaveValue("");
      expect(screen.getByLabelText("From date")).toHaveValue("");
      expect(screen.getByLabelText("To date")).toHaveValue("");
      expect(
        screen.getByText("Showing 1–25 of 28 records"),
      ).toBeInTheDocument();
    });
  });

  it("blocks STUDENT and FACULTY from accessing /audit-logs", async () => {
    for (const role of ["STUDENT", "FACULTY"] as const) {
      let auditApiCalled = false;
      const person = makePerson({
        id: `user-${role.toLowerCase()}`,
        name: `User ${role}`,
        roles: [role],
        active_role: role,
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
            subject_count: null,
            person_count: null,
          });
        }
        if (url.pathname === "/api/v1/sessions") {
          return jsonResponse({ items: [], total_count: 0 });
        }
        if (url.pathname === "/api/v1/audit-logs") {
          auditApiCalled = true;
          return jsonResponse({ code: "FORBIDDEN", message: "Forbidden" }, 403);
        }
        return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
      });

      const { unmount } = render(
        <MemoryRouter initialEntries={["/audit-logs"]}>
          <AppShell />
        </MemoryRouter>,
      );

      await waitFor(() => {
        expect(
          screen.getByRole("heading", { name: `Welcome, ${person.name}` }),
        ).toBeInTheDocument();
      });
      expect(
        screen.queryByRole("heading", { name: "Audit logs" }),
      ).not.toBeInTheDocument();
      expect(auditApiCalled).toBe(false);

      unmount();
      vi.restoreAllMocks();
    }
  });

  it("opens Slide-Over inspector dialog with metadata, request_id, J/K stepping, and Escape dismissal", async () => {
    const admin = makePerson({ active_role: "ADMIN" });
    const entries = [
      makeAuditEntry(1, {
        operation: "auth.login",
        request_id: "req-inspect-1",
        metadata: { method: "google", ip: "127.0.0.1" },
      }),
      makeAuditEntry(2, {
        operation: "session.lock",
        request_id: "req-inspect-2",
        metadata: { reason: "manual_lock" },
      }),
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(admin);
      }
      if (url.pathname === "/api/v1/audit-logs") {
        return jsonResponse({ items: entries, total: entries.length });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/audit-logs"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText("req-inspect-1")).toBeInTheDocument();
    });

    fireEvent.click(screen.getAllByRole("button", { name: /Inspect/i })[0]);

    const dialog = screen.getByRole("dialog", { name: /Audit record/i });
    expect(dialog).toHaveAttribute("open");
    expect(within(dialog).getByText("req-inspect-1")).toBeInTheDocument();
    expect(within(dialog).getByText(/"method": "google"/)).toBeInTheDocument();

    // Press J to step to next record
    fireEvent.keyDown(window, { key: "j" });
    expect(within(dialog).getByText("req-inspect-2")).toBeInTheDocument();
    expect(
      within(dialog).getByText(/"reason": "manual_lock"/),
    ).toBeInTheDocument();

    // Press K to step back to previous record
    fireEvent.keyDown(window, { key: "k" });
    expect(within(dialog).getByText("req-inspect-1")).toBeInTheDocument();

    // Escape closes dialog
    fireEvent(dialog, new Event("cancel", { cancelable: true }));
    expect(
      screen.queryByRole("dialog", { name: /Audit record/i }),
    ).not.toBeInTheDocument();
  });
});
