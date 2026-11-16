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
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { CurrentPersonResponse, PersonSummary, Role } from "../api/client";
import { AuthProvider } from "../auth/AuthProvider";
import { ManagePeoplePage } from "./ManagePeoplePage";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function makeViewer(activeRole: Role): CurrentPersonResponse {
  return {
    id: "11111111-1111-1111-1111-111111111111",
    name: "Actor User",
    email: "actor@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: [activeRole],
    active_role: activeRole,
    has_password: true,
    google_linked: true,
    enrollment_number: null,
    employee_id: "EMP-ACTOR",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 0,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
  };
}

function renderManagePeople(actorRole: Role, initialPeople: PersonSummary[]) {
  let people = [...initialPeople];
  const calls: Array<{ method: string; path: string; body?: unknown }> = [];

  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const req = input instanceof Request ? input : new Request(input);
    const url = new URL(req.url, "http://localhost");
    const bodyText =
      req.method === "GET" || req.method === "HEAD"
        ? undefined
        : await req.clone().text();
    const parsedBody = bodyText ? JSON.parse(bodyText) : undefined;
    calls.push({ method: req.method, path: url.pathname, body: parsedBody });

    if (url.pathname === "/api/v1/persons/me") {
      return jsonResponse(makeViewer(actorRole));
    }
    if (url.pathname === "/api/v1/people" && req.method === "GET") {
      return jsonResponse({ items: people });
    }
    if (url.pathname === "/api/v1/persons" && req.method === "POST") {
      const inputBody = parsedBody as {
        name: string;
        email: string;
        phone?: string | null;
        roles: Role[];
        enrollment_number?: string | null;
        employee_id?: string | null;
      };
      const created: PersonSummary = {
        id: "99999999-9999-9999-9999-999999999999",
        name: inputBody.name,
        email: inputBody.email,
        phone: inputBody.phone ?? null,
        account_status: "ACTIVE",
        roles: inputBody.roles,
        google_linked: false,
        enrollment_number: inputBody.enrollment_number ?? null,
        employee_id: inputBody.employee_id ?? null,
        created_at: "2026-01-01T00:00:00Z",
      };
      people = [created, ...people];
      return jsonResponse(created, 201);
    }
    if (url.pathname.endsWith("/deactivate") && req.method === "POST") {
      const id = url.pathname.split("/")[4];
      people = people.map((p) =>
        p.id === id ? { ...p, account_status: "DEACTIVATED" } : p,
      );
      const updated = people.find((p) => p.id === id);
      return jsonResponse(updated);
    }
    if (url.pathname.endsWith("/roles") && req.method === "POST") {
      const id = url.pathname.split("/")[4];
      const inputBody = parsedBody as {
        role: Role;
        employee_id?: string | null;
      };
      people = people.map((p) =>
        p.id === id
          ? {
              ...p,
              roles: [...p.roles, inputBody.role],
              employee_id: inputBody.employee_id ?? p.employee_id,
            }
          : p,
      );
      return jsonResponse(people.find((p) => p.id === id));
    }
    if (url.pathname.includes("/roles/") && req.method === "DELETE") {
      const parts = url.pathname.split("/");
      const id = parts[4];
      const role = parts[6] as Role;
      people = people.map((p) =>
        p.id === id ? { ...p, roles: p.roles.filter((r) => r !== role) } : p,
      );
      return jsonResponse(people.find((p) => p.id === id));
    }
    if (url.pathname.endsWith("/google") && req.method === "DELETE") {
      const id = url.pathname.split("/")[4];
      people = people.map((p) =>
        p.id === id ? { ...p, google_linked: false } : p,
      );
      return jsonResponse(people.find((p) => p.id === id));
    }
    return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
  });

  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={["/manage/people"]}>
        <AuthProvider>
          <ManagePeoplePage />
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );

  return { calls };
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("ManagePeoplePage", () => {
  const samplePeople: PersonSummary[] = [
    {
      id: "11111111-1111-1111-1111-111111111111",
      name: "Actor User",
      email: "actor@inst.edu",
      phone: null,
      account_status: "ACTIVE",
      roles: ["ADMIN"],
      google_linked: true,
      enrollment_number: null,
      employee_id: "EMP-ACTOR",
      created_at: "2026-01-01T00:00:00Z",
    },
    {
      id: "aaaa1111-1111-1111-1111-111111111111",
      name: "Mgr Priya",
      email: "priya@inst.edu",
      phone: null,
      account_status: "ACTIVE",
      roles: ["MANAGEMENT"],
      google_linked: false,
      enrollment_number: null,
      employee_id: "EMP-M1",
      created_at: "2026-01-01T00:00:00Z",
    },
    {
      id: "bbbb2222-2222-2222-2222-222222222222",
      name: "Student Arjun",
      email: "arjun@inst.edu",
      phone: null,
      account_status: "ACTIVE",
      roles: ["STUDENT", "GUEST_INSTRUCTOR"],
      google_linked: true,
      enrollment_number: "ENR-01",
      employee_id: "EMP-G1",
      created_at: "2026-01-01T00:00:00Z",
    },
  ];

  it("enforces vertical hierarchy for MANAGEMENT and hides Unlink Google", async () => {
    renderManagePeople("MANAGEMENT", samplePeople);

    await waitFor(() => {
      expect(screen.getByText("Mgr Priya")).toBeInTheDocument();
    });

    expect(
      screen.queryByRole("button", { name: /Unlink Google/i }),
    ).not.toBeInTheDocument();

    const priyaRow = screen.getByText("Mgr Priya").closest("tr");
    expect(priyaRow).not.toBeNull();
    if (priyaRow) {
      expect(
        within(priyaRow).queryByRole("button", { name: /Deactivate/i }),
      ).not.toBeInTheDocument();
      expect(
        within(priyaRow).queryByRole("button", { name: /Add role/i }),
      ).not.toBeInTheDocument();
    }

    fireEvent.click(screen.getByRole("button", { name: "Add person" }));
    const dialog = screen.getByRole("dialog", { name: "Add person" });
    expect(within(dialog).queryByLabelText("ADMIN")).not.toBeInTheDocument();
    expect(
      within(dialog).queryByLabelText("MANAGEMENT"),
    ).not.toBeInTheDocument();
    expect(within(dialog).getByLabelText("STUDENT")).toBeInTheDocument();
    expect(within(dialog).getByLabelText("FACULTY")).toBeInTheDocument();
    expect(
      within(dialog).getByLabelText("GUEST_INSTRUCTOR"),
    ).toBeInTheDocument();
  });

  it("allows ADMIN to create a person, add/remove roles, deactivate with confirmation modal, and unlink Google", async () => {
    const { calls } = renderManagePeople("ADMIN", samplePeople);

    await waitFor(() => {
      expect(screen.getByText("Student Arjun")).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: "Add person" }));
    const createDialog = screen.getByRole("dialog", { name: "Add person" });
    fireEvent.change(within(createDialog).getByLabelText("Name"), {
      target: { value: "Maya Nair" },
    });
    fireEvent.change(within(createDialog).getByLabelText("Email"), {
      target: { value: "maya@inst.edu" },
    });
    fireEvent.click(within(createDialog).getByLabelText("STUDENT"));
    fireEvent.change(within(createDialog).getByLabelText("Enrollment number"), {
      target: { value: "ENR-2026-500" },
    });
    fireEvent.click(
      within(createDialog).getByRole("button", { name: "Create person" }),
    );

    await waitFor(() => {
      expect(screen.getByText("Maya Nair")).toBeInTheDocument();
    });

    const selfRow = screen.getByText("Actor User").closest("tr");
    expect(selfRow).not.toBeNull();
    if (selfRow) {
      expect(
        within(selfRow).queryByRole("button", { name: "Deactivate" }),
      ).not.toBeInTheDocument();
    }

    const priyaRow = screen.getByText("Mgr Priya").closest("tr");
    expect(priyaRow).not.toBeNull();
    if (priyaRow) {
      expect(
        within(priyaRow).getByRole("button", { name: "Google not linked" }),
      ).toBeDisabled();
    }

    const arjunRow = screen.getByText("Student Arjun").closest("tr");
    expect(arjunRow).not.toBeNull();
    if (!arjunRow) return;

    fireEvent.click(
      within(arjunRow).getByRole("button", {
        name: "Remove GUEST_INSTRUCTOR from Student Arjun",
      }),
    );

    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "DELETE" &&
            c.path ===
              "/api/v1/persons/bbbb2222-2222-2222-2222-222222222222/roles/GUEST_INSTRUCTOR",
        ),
      ).toBe(true);
    });

    fireEvent.click(within(arjunRow).getByRole("button", { name: "Add role" }));
    const roleDialog = screen.getByRole("dialog", { name: /Add role/i });
    fireEvent.change(within(roleDialog).getByLabelText("Role"), {
      target: { value: "FACULTY" },
    });
    fireEvent.click(
      within(roleDialog).getByRole("button", { name: "Grant role" }),
    );

    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "POST" &&
            c.path ===
              "/api/v1/persons/bbbb2222-2222-2222-2222-222222222222/roles",
        ),
      ).toBe(true);
    });

    fireEvent.click(
      within(arjunRow).getByRole("button", { name: "Unlink Google" }),
    );
    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "DELETE" &&
            c.path ===
              "/api/v1/persons/bbbb2222-2222-2222-2222-222222222222/google",
        ),
      ).toBe(true);
      expect(
        within(arjunRow).getByRole("button", { name: "Google not linked" }),
      ).toBeDisabled();
    });

    fireEvent.click(
      within(arjunRow).getByRole("button", { name: "Deactivate" }),
    );
    expect(
      screen.getByText(
        "Deactivate Student Arjun? They will be signed out immediately.",
      ),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Deactivate person" }));

    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "POST" &&
            c.path ===
              "/api/v1/persons/bbbb2222-2222-2222-2222-222222222222/deactivate",
        ),
      ).toBe(true);
    });
  });

  it("renders deactivation error inline inside DeactivatePersonDialog without closing it", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeViewer("ADMIN"));
      }
      if (url.pathname === "/api/v1/people" && req.method === "GET") {
        return jsonResponse({ items: samplePeople });
      }
      if (url.pathname.endsWith("/deactivate") && req.method === "POST") {
        return jsonResponse(
          {
            code: "FORBIDDEN",
            message: "Cannot deactivate this account right now.",
          },
          403,
        );
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });

    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={["/manage/people"]}>
          <AuthProvider>
            <ManagePeoplePage />
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("Student Arjun")).toBeInTheDocument();
    });

    const arjunRow = screen.getByText("Student Arjun").closest("tr");
    expect(arjunRow).not.toBeNull();
    if (!arjunRow) return;

    fireEvent.click(
      within(arjunRow).getByRole("button", { name: "Deactivate" }),
    );

    const dialog = screen.getByRole("dialog", {
      name: "Deactivate Student Arjun?",
    });
    expect(dialog).toBeInTheDocument();

    fireEvent.click(
      within(dialog).getByRole("button", { name: "Deactivate person" }),
    );

    await waitFor(() => {
      expect(within(dialog).getByRole("alert")).toHaveTextContent(
        "Cannot deactivate this account right now.",
      );
    });

    expect(
      screen.getByRole("dialog", { name: "Deactivate Student Arjun?" }),
    ).toBeInTheDocument();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
  });
});
