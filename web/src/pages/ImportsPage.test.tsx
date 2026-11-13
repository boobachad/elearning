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
  CurrentPersonResponse,
  ImportTemplate,
} from "../api/client";
import { SELECTION_BASKET_STORAGE_KEY } from "../components/SelectionBasket";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function makeManagementPerson(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "mgmt-1",
    name: "Mgmt Priya",
    email: "mgmt@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["MANAGEMENT"],
    active_role: "MANAGEMENT",
    has_password: true,
    google_linked: true,
    enrollment_number: null,
    employee_id: "EMP-M1",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 0,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
    ...overrides,
  };
}

const TEMPLATES: ImportTemplate[] = [
  {
    operation: "ACADEMIC_GROUP_CREATE",
    label: "Academic Group Create",
    description: "Create academic cohorts.",
    headers: ["college", "batch", "effective_from", "effective_to"],
    requires_academic_group_ids: false,
    supports_auto_create_groups: false,
  },
  {
    operation: "STUDENT_ONBOARDING",
    label: "Student Onboarding",
    description: "Onboard students and auto-create open cohorts.",
    headers: [
      "name",
      "email",
      "phone",
      "enrollment_number",
      "college",
      "batch",
      "started_at",
      "effective_from",
      "effective_to",
    ],
    requires_academic_group_ids: false,
    supports_auto_create_groups: true,
  },
  {
    operation: "PROGRESSION",
    label: "Student Progression",
    description: "Advance students into new cohorts.",
    headers: [
      "enrollment_number",
      "email",
      "college",
      "batch",
      "effective_at",
      "effective_from",
      "effective_to",
    ],
    requires_academic_group_ids: false,
    supports_auto_create_groups: true,
  },
  {
    operation: "CORRECTION",
    label: "Placement Correction",
    description: "Fix active placement in place.",
    headers: ["enrollment_number", "email", "college", "batch"],
    requires_academic_group_ids: false,
    supports_auto_create_groups: false,
  },
  {
    operation: "SUBJECT_CONTEXT_ASSIGNMENT",
    label: "Subject Context Assignment",
    description: "Map global subjects to selected academic groups.",
    headers: ["subject_code", "subject_name"],
    requires_academic_group_ids: true,
    supports_auto_create_groups: false,
  },
  {
    operation: "SPECIAL_GROUP_MEMBERSHIP",
    label: "Special Group Membership",
    description: "Add active persons to special groups.",
    headers: ["special_group_anchor_id", "email"],
    requires_academic_group_ids: false,
    supports_auto_create_groups: false,
  },
  {
    operation: "EMPLOYEE_ONBOARDING",
    label: "Employee Onboarding",
    description: "Onboard faculty, guest instructors, or management.",
    headers: ["name", "email", "phone", "employee_id", "role"],
    requires_academic_group_ids: false,
    supports_auto_create_groups: false,
  },
];

const GROUP_1: AcademicGroup = {
  id: "11111111-1111-1111-1111-111111111111",
  anchor_id: "ag111111",
  slug: "eng-2026-ag111111",
  label: "Engineering / 2026",
  canonical_key: "college=eng|batch=2026",
  tiers: { college: "Engineering", batch: "2026" },
  effective_from: "2026-07-01",
  effective_to: null,
  lifecycle_state: "OPEN",
  created_at: "2026-07-01T00:00:00Z",
  updated_at: "2026-07-01T00:00:00Z",
};

afterEach(() => {
  window.sessionStorage.clear();
  cleanup();
  vi.restoreAllMocks();
});

describe("ImportsPage 5-stage CSV flow & Selection Basket integration", () => {
  it("renders all 7 templates, downloads BOM CSV template, steps through Stage 3 amber Summary Box, and downloads formula-safe error CSV", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-imp-1",
    );

    const downloadedBlobs: Array<{ blob: Blob }> = [];
    const origCreateObjectURL = URL.createObjectURL;
    const origRevokeObjectURL = URL.revokeObjectURL;
    URL.createObjectURL = vi.fn((obj: Blob | MediaSource) => {
      if (obj instanceof Blob) {
        downloadedBlobs.push({ blob: obj });
      }
      return "blob:mock-url";
    });
    URL.revokeObjectURL = vi.fn();

    try {
      const executeCalls: Array<{
        csrf: string | null;
        body: Record<string, unknown>;
      }> = [];

      vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
        const req = input instanceof Request ? input : new Request(input);
        const url = new URL(req.url, "http://localhost");
        if (url.pathname === "/api/v1/persons/me") {
          return jsonResponse(makeManagementPerson());
        }
        if (url.pathname === "/api/v1/imports/templates") {
          return jsonResponse({ items: TEMPLATES });
        }
        if (
          url.pathname ===
          "/api/v1/imports/templates/STUDENT_ONBOARDING/download"
        ) {
          return new Response(`\uFEFF${TEMPLATES[1].headers.join(",")}\n`, {
            status: 200,
            headers: {
              "Content-Type": "text/csv; charset=utf-8",
              "Content-Disposition":
                'attachment; filename="student_onboarding_template.csv"',
            },
          });
        }
        if (
          url.pathname === "/api/v1/imports/preflight" &&
          req.method === "POST"
        ) {
          const parsed = JSON.parse(await req.clone().text()) as {
            csv_text: string;
          };
          if (parsed.csv_text.startsWith("bad,")) {
            return jsonResponse(
              {
                code: "INVALID_CSV_HEADERS",
                message: "CSV headers mismatch",
              },
              400,
            );
          }
          return jsonResponse({
            operation: "STUDENT_ONBOARDING",
            headers: TEMPLATES[1].headers,
            total_rows: 2,
            valid_rows: 1,
            invalid_rows: 1,
            auto_create_groups: [
              {
                canonical_key: "college=eng|batch=2026",
                label: "Engineering / 2026",
                tiers: { college: "Engineering", batch: "2026" },
                effective_from: "2026-07-01",
                effective_to: null,
              },
            ],
            rows: [
              {
                row_number: 1,
                status: "VALID",
                values: {
                  name: "Asha",
                  email: "asha@inst.edu",
                  enrollment_number: "ENR-1",
                },
                error_code: null,
                error_message: null,
              },
              {
                row_number: 2,
                status: "INVALID",
                values: {
                  name: "=CMD()",
                  email: "asha@inst.edu",
                  enrollment_number: "ENR-2",
                },
                error_code: "DUPLICATE_IN_FILE",
                error_message: 'Duplicate email "asha@inst.edu" in CSV',
              },
            ],
          });
        }
        if (
          url.pathname === "/api/v1/imports/execute" &&
          req.method === "POST"
        ) {
          executeCalls.push({
            csrf: req.headers.get("X-CSRF-Token"),
            body: JSON.parse(await req.clone().text()) as Record<
              string,
              unknown
            >,
          });
          return jsonResponse({
            operation: "STUDENT_ONBOARDING",
            total_rows: 2,
            succeeded_rows: 1,
            failed_rows: 1,
            created_groups: [GROUP_1],
            results: [
              {
                row_number: 1,
                status: "SUCCEEDED",
                values: { name: "Asha", email: "asha@inst.edu" },
                error_code: null,
                error_message: null,
              },
              {
                row_number: 2,
                status: "FAILED",
                values: { name: "=CMD()", email: "asha@inst.edu" },
                error_code: "DUPLICATE_IN_FILE",
                error_message: 'Duplicate email "asha@inst.edu" in CSV',
              },
            ],
            error_csv:
              "\uFEFFname,email,error_code,error_message\n'=CMD(),asha@inst.edu,DUPLICATE_IN_FILE,Duplicate email\n",
          });
        }
        return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
      });

      render(
        <MemoryRouter initialEntries={["/imports"]}>
          <AppShell />
        </MemoryRouter>,
      );

      await waitFor(() => {
        expect(screen.getByText("7 templates")).toBeInTheDocument();
      });

      const templatesSection = screen.getByRole("region", {
        name: "1. Choose an import template",
      });
      for (const tmpl of TEMPLATES) {
        expect(
          within(templatesSection).getByText(tmpl.label),
        ).toBeInTheDocument();
      }

      // Upload stage active before preflight.
      const stepper = screen.getByRole("navigation", {
        name: "Import progress",
      });
      expect(
        within(stepper).getByText("1. Upload").closest("li"),
      ).toHaveAttribute("aria-current", "step");

      // Download CSV template for Student Onboarding
      const downloadButtons = screen.getAllByRole("button", {
        name: "Download CSV template",
      });
      fireEvent.click(downloadButtons[1]);
      await waitFor(() => {
        expect(downloadedBlobs).toHaveLength(1);
      });

      // Header mismatch renders error AlertBanner
      const csvInput = screen.getByLabelText("CSV content");
      fireEvent.change(csvInput, { target: { value: "bad,hdr\n1,2\n" } });
      fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));
      await waitFor(() => {
        expect(screen.getByText("CSV headers mismatch")).toBeInTheDocument();
      });

      // Valid header CSV transitions to Stage 3 amber Summary Box
      fireEvent.change(csvInput, {
        target: {
          value:
            "name,email,phone,enrollment_number,college,batch,started_at,effective_from,effective_to\nAsha,asha@inst.edu,,ENR-1,Engineering,2026,,,\n=CMD(),asha@inst.edu,,ENR-2,Engineering,2026,,,\n",
        },
      });
      fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));

      await waitFor(() => {
        expect(
          screen.getByText("Missing academic groups will be created"),
        ).toBeInTheDocument();
      });
      expect(
        within(stepper).getByText("3. Review groups").closest("li"),
      ).toHaveAttribute("aria-current", "step");
      expect(screen.getByText("Engineering / 2026")).toBeInTheDocument();
      expect(
        screen.getByText('Duplicate email "asha@inst.edu" in CSV'),
      ).toBeInTheDocument();

      // Run import stays disabled until Stage 3 confirmation checkbox is checked
      const runBtn = screen.getByRole("button", { name: "Run import" });
      expect(runBtn).toBeDisabled();

      fireEvent.click(
        screen.getByLabelText("Confirm creation of 1 missing academic group"),
      );
      expect(runBtn).not.toBeDisabled();
      fireEvent.click(runBtn);

      await waitFor(() => {
        expect(
          screen.getByRole("heading", { name: "5. Import results" }),
        ).toBeInTheDocument();
      });
      expect(executeCalls).toHaveLength(1);
      expect(executeCalls[0].csrf).toBe("csrf-imp-1");
      expect(executeCalls[0].body.confirm_auto_create_groups).toBe(true);

      // Download formula-safe error CSV
      fireEvent.click(
        screen.getByRole("button", { name: "Download error CSV" }),
      );
      expect(downloadedBlobs).toHaveLength(2);
    } finally {
      URL.createObjectURL = origCreateObjectURL;
      URL.revokeObjectURL = origRevokeObjectURL;
    }
  });

  it("navigates from SelectionBasket Subject CSV assignment to /imports with persisted academic_group_ids", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-basket-csv",
    );

    let capturedPreflightBody: Record<string, unknown> | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeManagementPerson());
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse({
          locked: true,
          levels: [
            {
              id: "l1",
              position: 1,
              key: "college",
              label: "College",
              is_required: true,
              created_at: "2026-01-01T00:00:00Z",
            },
            {
              id: "l2",
              position: 2,
              key: "batch",
              label: "Batch",
              is_required: true,
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [GROUP_1] });
      }
      if (url.pathname === "/api/v1/imports/templates") {
        return jsonResponse({ items: TEMPLATES });
      }
      if (
        url.pathname === "/api/v1/imports/preflight" &&
        req.method === "POST"
      ) {
        capturedPreflightBody = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        return jsonResponse({
          operation: "SUBJECT_CONTEXT_ASSIGNMENT",
          headers: ["subject_code", "subject_name"],
          total_rows: 1,
          valid_rows: 1,
          invalid_rows: 0,
          auto_create_groups: [],
          rows: [
            {
              row_number: 1,
              status: "VALID",
              values: { subject_code: "CS401", subject_name: "Compilers" },
              error_code: null,
              error_message: null,
            },
          ],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/groups"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const addBtn = await screen.findByRole("button", {
      name: `Add ${GROUP_1.label} to basket`,
    });
    fireEvent.click(addBtn);

    expect(
      window.sessionStorage.getItem(SELECTION_BASKET_STORAGE_KEY),
    ).toContain(GROUP_1.id);

    fireEvent.click(
      screen.getByRole("link", { name: "Subject CSV assignment" }),
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "CSV imports" }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("heading", {
          name: "Target academic groups (1 selected)",
        }),
      ).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText("CSV content"), {
      target: { value: "subject_code,subject_name\nCS401,Compilers\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));

    await waitFor(() => {
      expect(capturedPreflightBody).toEqual({
        operation: "SUBJECT_CONTEXT_ASSIGNMENT",
        csv_text: "subject_code,subject_name\nCS401,Compilers\n",
        academic_group_ids: [GROUP_1.id],
      });
    });
  });

  it("blocks FACULTY from accessing /imports via RequireManagementRole", async () => {
    const faculty = makeManagementPerson({
      id: "fac-1",
      roles: ["FACULTY"],
      active_role: "FACULTY",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/sessions") {
        return jsonResponse({ items: [] });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/imports"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: `Welcome, ${faculty.name}` }),
      ).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("heading", { name: "CSV imports" }),
    ).not.toBeInTheDocument();
  });
});
