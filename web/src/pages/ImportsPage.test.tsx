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
    operation: "STUDENT_CONCLUDE",
    label: "Student Conclude",
    description: "Conclude active student cohort placements at effective_at.",
    headers: ["enrollment_number", "email", "effective_at"],
    requires_academic_group_ids: false,
    supports_auto_create_groups: false,
  },
  {
    operation: "SUB_BATCH_ASSIGNMENT",
    label: "Sub-Batch Assignment",
    description:
      "Assign, switch, or clear intra-cohort sub-batches at effective_at.",
    headers: ["enrollment_number", "email", "sub_batch", "effective_at"],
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
  closed_at: null,
  active_student_count: 0,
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
  it("renders all 9 templates across 3 tabs, downloads BOM CSV template, blocks unmapped required columns, steps through Stage 3 amber Summary Box, and downloads formula-safe error CSV", async () => {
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
      const preflightCalls: Array<Record<string, unknown>> = [];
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
        if (url.pathname === "/api/v1/academic-hierarchy") {
          return jsonResponse({ locked: false, levels: [] });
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
          const parsed = JSON.parse(await req.clone().text()) as Record<
            string,
            unknown
          >;
          preflightCalls.push(parsed);
          return jsonResponse({
            operation: "STUDENT_ONBOARDING",
            headers: TEMPLATES[1].headers,
            ignored_columns: [],
            total_rows: 2,
            valid_rows: 1,
            skipped_existing_rows: 0,
            invalid_rows: 1,
            preview_truncated: false,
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
            ignored_columns: [],
            total_rows: 2,
            succeeded_rows: 1,
            skipped_existing_rows: 0,
            failed_rows: 1,
            created_groups: [GROUP_1],
            results: [
              {
                row_number: 1,
                status: "SUCCEEDED",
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
        expect(screen.getByText("9 templates")).toBeInTheDocument();
      });

      const templatesSection = screen.getByRole("region", {
        name: "1. Choose an import template",
      });

      // Day-0 Setup tab is active initially with 3 templates + Day-0 checklist
      const day0Tab = within(templatesSection).getByRole("tab", {
        name: "Day-0 Setup",
      });
      const termTab = within(templatesSection).getByRole("tab", {
        name: "Term Operations",
      });
      const exitsTab = within(templatesSection).getByRole("tab", {
        name: "Corrections & Exits",
      });
      expect(day0Tab).toHaveAttribute("aria-selected", "true");
      expect(
        within(templatesSection).getByText("Day-0 setup checklist"),
      ).toBeInTheDocument();
      expect(
        within(templatesSection).getByText("Academic Group Create"),
      ).toBeInTheDocument();
      expect(
        within(templatesSection).getByText("Student Onboarding"),
      ).toBeInTheDocument();
      expect(
        within(templatesSection).getByText("Employee Onboarding"),
      ).toBeInTheDocument();

      // Switch tabs to inspect Term Operations and Corrections & Exits
      fireEvent.click(termTab);
      expect(
        within(templatesSection).getByText("Student Progression"),
      ).toBeInTheDocument();
      expect(
        within(templatesSection).getByText("Sub-Batch Assignment"),
      ).toBeInTheDocument();
      expect(
        within(templatesSection).getByText("Subject Context Assignment"),
      ).toBeInTheDocument();
      expect(
        within(templatesSection).getByText("Special Group Membership"),
      ).toBeInTheDocument();

      fireEvent.click(exitsTab);
      expect(
        within(templatesSection).getByText("Placement Correction"),
      ).toBeInTheDocument();
      expect(
        within(templatesSection).getByText("Student Conclude"),
      ).toBeInTheDocument();

      // Return to Day-0 Setup and select Student Onboarding
      fireEvent.click(day0Tab);
      const studentCard = within(templatesSection)
        .getByText("Student Onboarding")
        .closest("article");
      expect(studentCard).not.toBeNull();
      fireEvent.click(
        within(studentCard as HTMLElement).getByRole("button", {
          name: /Select template|Active/,
        }),
      );

      // Upload stage active before preflight.
      const stepper = screen.getByRole("navigation", {
        name: "Import progress",
      });
      expect(
        within(stepper).getByText("1. Upload").closest("li"),
      ).toHaveAttribute("aria-current", "step");

      // Download CSV template for Student Onboarding
      fireEvent.click(
        within(studentCard as HTMLElement).getByRole("button", {
          name: "Download CSV template",
        }),
      );
      await waitFor(() => {
        expect(downloadedBlobs).toHaveLength(1);
      });

      // Missing required columns blocks preflight inline before network POST
      const csvInput = screen.getByLabelText("Spreadsheet or CSV content");
      fireEvent.change(csvInput, { target: { value: "bad,hdr\n1,2\n" } });
      fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));
      await waitFor(() => {
        expect(
          screen.getByText(/Missing required columns/i),
        ).toBeInTheDocument();
      });
      expect(preflightCalls).toHaveLength(0);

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
      expect(preflightCalls).toHaveLength(1);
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
    const requestedGroupLimits: Array<string | null> = [];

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
        requestedGroupLimits.push(url.searchParams.get("limit"));
        return jsonResponse({ items: [GROUP_1] });
      }
      if (
        url.pathname === "/api/v1/academic-groups/resolve" &&
        req.method === "POST"
      ) {
        return jsonResponse({ items: [GROUP_1], missing_ids: [] });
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
        screen.getByRole("heading", { name: "Bulk imports" }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("heading", {
          name: "Target academic groups (1 selected)",
        }),
      ).toBeInTheDocument();
      expect(screen.getByText(GROUP_1.label)).toBeInTheDocument();
      expect(screen.getByText(GROUP_1.anchor_id)).toBeInTheDocument();
    });
    expect(requestedGroupLimits).toContain("500");

    fireEvent.change(screen.getByLabelText("Spreadsheet or CSV content"), {
      target: { value: "subject_code,subject_name\nCS401,Compilers\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));

    await waitFor(() => {
      expect(capturedPreflightBody).toEqual({
        operation: "SUBJECT_CONTEXT_ASSIGNMENT",
        csv_text: "subject_code,subject_name\nCS401,Compilers\n",
        academic_group_ids: [GROUP_1.id],
      });
      expect(
        screen.getByRole("button", { name: "Run import" }),
      ).toBeInTheDocument();
    });

    // Mutating stagedGroups invalidates stale preflightResult.
    fireEvent.click(
      screen.getByRole("button", { name: `Remove ${GROUP_1.label}` }),
    );
    expect(
      screen.queryByRole("button", { name: "Run import" }),
    ).not.toBeInTheDocument();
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
      screen.queryByRole("heading", { name: "Bulk imports" }),
    ).not.toBeInTheDocument();
  });

  it("deep-links ?operation=STUDENT_CONCLUDE & ?tier=college:LIT&tier=specialization:__none__, passes ?tier= to download, translates __none__ to null in default_tiers, and clears pills", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-tier-pin",
    );

    const downloadUrls: string[] = [];
    const preflightBodies: Array<Record<string, unknown>> = [];
    const origCreateObjectURL = URL.createObjectURL;
    const origRevokeObjectURL = URL.revokeObjectURL;
    URL.createObjectURL = vi.fn(() => "blob:mock-tier-url");
    URL.revokeObjectURL = vi.fn();

    try {
      vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
        const req = input instanceof Request ? input : new Request(input);
        const url = new URL(req.url, "http://localhost");
        if (url.pathname === "/api/v1/persons/me") {
          return jsonResponse(makeManagementPerson());
        }
        if (url.pathname === "/api/v1/academic-hierarchy") {
          return jsonResponse({
            levels: [
              {
                id: "l1",
                position: 1,
                key: "college",
                label: "College",
                tier_role: "STRUCTURAL",
                is_required: true,
                created_at: "2026-01-01T00:00:00Z",
              },
              {
                id: "l2",
                position: 2,
                key: "batch",
                label: "Batch",
                tier_role: "INTAKE",
                is_required: true,
                created_at: "2026-01-01T00:00:00Z",
              },
              {
                id: "l3",
                position: 3,
                key: "specialization",
                label: "Specialization",
                tier_role: "STRUCTURAL",
                is_required: false,
                created_at: "2026-01-01T00:00:00Z",
              },
            ],
          });
        }
        if (url.pathname === "/api/v1/academic-groups/tier-options") {
          return jsonResponse({
            levels: [
              {
                key: "college",
                label: "College",
                values: ["LIT", "SOE"],
                value_counts: { LIT: 3, SOE: 1 },
                has_none: false,
                none_count: 0,
              },
              {
                key: "batch",
                label: "Batch",
                values: ["2026"],
                value_counts: { "2026": 4 },
                has_none: false,
                none_count: 0,
              },
              {
                key: "specialization",
                label: "Specialization",
                values: ["AI"],
                value_counts: { AI: 1 },
                has_none: true,
                none_count: 3,
              },
            ],
          });
        }
        if (url.pathname === "/api/v1/imports/templates") {
          return jsonResponse({ items: TEMPLATES });
        }
        if (
          url.pathname.startsWith("/api/v1/imports/templates/") &&
          url.pathname.endsWith("/download")
        ) {
          downloadUrls.push(`${url.pathname}${url.search}`);
          return new Response("\uFEFFname,email,enrollment_number,batch\n", {
            status: 200,
            headers: {
              "Content-Type": "text/csv; charset=utf-8",
              "Content-Disposition": 'attachment; filename="template.csv"',
            },
          });
        }
        if (
          url.pathname === "/api/v1/imports/preflight" &&
          req.method === "POST"
        ) {
          preflightBodies.push(
            JSON.parse(await req.clone().text()) as Record<string, unknown>,
          );
          return jsonResponse({
            operation: "STUDENT_ONBOARDING",
            headers: ["name", "email", "enrollment_number", "batch"],
            ignored_columns: [],
            total_rows: 1,
            valid_rows: 1,
            skipped_existing_rows: 0,
            invalid_rows: 0,
            preview_truncated: false,
            auto_create_groups: [],
            rows: [
              {
                row_number: 1,
                status: "VALID",
                error_code: null,
                error_message: null,
              },
            ],
          });
        }
        return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
      });

      render(
        <MemoryRouter
          initialEntries={[
            "/imports?operation=STUDENT_CONCLUDE&tier=college:LIT&tier=specialization:__none__",
          ]}
        >
          <AppShell />
        </MemoryRouter>,
      );

      // Owning tab Corrections & Exits and Student Conclude active automatically
      const templatesSection = await screen.findByRole("region", {
        name: "1. Choose an import template",
      });
      expect(
        within(templatesSection).getByRole("tab", {
          name: "Corrections & Exits",
        }),
      ).toHaveAttribute("aria-selected", "true");
      await waitFor(() => {
        expect(
          screen.getByText(/Selected template:/i).parentElement?.textContent,
        ).toContain("Student Conclude");
      });

      // Pinned tier pills hydrated cleanly including (None)
      const prefixSection = screen.getByRole("region", {
        name: /Prefix defaults/i,
      });
      expect(
        within(prefixSection).getByText("college: LIT"),
      ).toBeInTheDocument();
      expect(
        within(prefixSection).getByText("specialization: (None)"),
      ).toBeInTheDocument();

      // Switch to Day-0 Setup -> Student Onboarding and download template with ?tier=
      fireEvent.click(
        within(templatesSection).getByRole("tab", { name: "Day-0 Setup" }),
      );
      const studentCard = within(templatesSection)
        .getByText("Student Onboarding")
        .closest("article");
      expect(studentCard).not.toBeNull();
      fireEvent.click(
        within(studentCard as HTMLElement).getByRole("button", {
          name: /Select template|Active/,
        }),
      );
      fireEvent.click(
        within(studentCard as HTMLElement).getByRole("button", {
          name: "Download CSV template",
        }),
      );

      await waitFor(() => {
        expect(downloadUrls).toHaveLength(1);
      });
      const dlUrl = new URL(downloadUrls[0], "http://localhost");
      expect(dlUrl.pathname).toBe(
        "/api/v1/imports/templates/STUDENT_ONBOARDING/download",
      );
      expect(dlUrl.searchParams.getAll("tier")).toEqual([
        "college:LIT",
        "specialization:__none__",
      ]);

      // Preflight omits pinned college requirement & translates __none__ -> null
      fireEvent.change(screen.getByLabelText("Spreadsheet or CSV content"), {
        target: {
          value:
            "name,email,enrollment_number,batch\nAsha,asha@inst.edu,ENR-1,2026\n",
        },
      });
      fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));

      await waitFor(() => {
        expect(preflightBodies).toHaveLength(1);
      });
      expect(preflightBodies[0].defaults).toEqual({
        default_tiers: {
          college: "LIT",
          specialization: null,
        },
      });

      // Clear specialization pill and verify pill bar updates
      fireEvent.click(
        within(prefixSection).getByRole("button", {
          name: "Remove specialization default",
        }),
      );
      expect(
        within(prefixSection).queryByText("specialization: (None)"),
      ).not.toBeInTheDocument();
      expect(
        within(prefixSection).getByText("college: LIT"),
      ).toBeInTheDocument();
    } finally {
      URL.createObjectURL = origCreateObjectURL;
      URL.revokeObjectURL = origRevokeObjectURL;
    }
  });

  it("auto-maps messy registrar CSV headers, ignores Sr No/error columns, sends column_mapping + batch defaults + skip_already_onboarded, and blocks missing required mapping", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-mapper",
    );

    const preflightBodies: Array<Record<string, unknown>> = [];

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
        url.pathname === "/api/v1/imports/preflight" &&
        req.method === "POST"
      ) {
        preflightBodies.push(
          JSON.parse(await req.clone().text()) as Record<string, unknown>,
        );
        return jsonResponse({
          operation: "STUDENT_ONBOARDING",
          headers: TEMPLATES[1].headers,
          ignored_columns: ["Sr No", "error_code"],
          total_rows: 1,
          valid_rows: 0,
          skipped_existing_rows: 1,
          invalid_rows: 0,
          preview_truncated: false,
          auto_create_groups: [],
          rows: [
            {
              row_number: 1,
              status: "SKIPPED_EXISTING",
              error_code: null,
              error_message: null,
            },
          ],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/imports?operation=STUDENT_ONBOARDING"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByLabelText("Spreadsheet or CSV content"),
      ).toBeInTheDocument();
    });

    // Messy registrar CSV with Sr No, Roll No, Student Name, Mail, Phone No, error_code
    fireEvent.change(screen.getByLabelText("Spreadsheet or CSV content"), {
      target: {
        value:
          "\uFEFFSr No,Roll No,Student Name,Mail,Phone No,college,batch,error_code\n1,ENR-101,Rohan,rohan@inst.edu,+91-9876543210,Engineering,2026,\n",
      },
    });

    const mapperSection = screen.getByRole("region", {
      name: /Column mapping/i,
    });
    expect(within(mapperSection).getByLabelText("Map Sr No")).toHaveValue("");
    expect(within(mapperSection).getByLabelText("Map Roll No")).toHaveValue(
      "enrollment_number",
    );
    expect(
      within(mapperSection).getByLabelText("Map Student Name"),
    ).toHaveValue("name");
    expect(within(mapperSection).getByLabelText("Map Mail")).toHaveValue(
      "email",
    );
    expect(within(mapperSection).getByLabelText("Map Phone No")).toHaveValue(
      "phone",
    );
    expect(within(mapperSection).getByLabelText("Map error_code")).toHaveValue(
      "",
    );

    // Unmap email -> inline blocker prevents preflight network POST
    fireEvent.change(within(mapperSection).getByLabelText("Map Mail"), {
      target: { value: "" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));
    await waitFor(() => {
      expect(
        screen.getByText(/Missing required columns.*email/i),
      ).toBeInTheDocument();
    });
    expect(preflightBodies).toHaveLength(0);

    // Remap Mail -> email, set batch defaults + skip_already_onboarded
    fireEvent.change(within(mapperSection).getByLabelText("Map Mail"), {
      target: { value: "email" },
    });
    fireEvent.change(screen.getByLabelText(/Default cohort start/i), {
      target: { value: "2026-07-01" },
    });
    fireEvent.click(screen.getByLabelText(/Skip already-onboarded students/i));
    fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));

    await waitFor(() => {
      expect(preflightBodies).toHaveLength(1);
    });
    expect(preflightBodies[0].column_mapping).toEqual({
      "Roll No": "enrollment_number",
      "Student Name": "name",
      Mail: "email",
      "Phone No": "phone",
    });
    expect(preflightBodies[0].defaults).toEqual({
      effective_from: "2026-07-01",
    });
    expect(preflightBodies[0].skip_already_onboarded).toBe(true);

    // Ignored columns badge rendered in preview
    expect(screen.getByText(/Ignored columns:/i)).toBeInTheDocument();
    expect(screen.getByText(/Sr No, error_code/)).toBeInTheDocument();
  });

  it("supports SUBJECT_CONTEXT_ASSIGNMENT Inline Curriculum Mode with 0 staged groups and omits academic_group_ids", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-inline-subj",
    );

    const preflightBodies: Array<Record<string, unknown>> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeManagementPerson());
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse({
          levels: [
            {
              id: "l1",
              position: 1,
              key: "college",
              label: "College",
              tier_role: "STRUCTURAL",
              is_required: true,
              created_at: "2026-01-01T00:00:00Z",
            },
            {
              id: "l2",
              position: 2,
              key: "division",
              label: "Division",
              tier_role: "STRUCTURAL",
              is_required: false,
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/academic-groups") {
        return jsonResponse({ items: [] });
      }
      if (url.pathname === "/api/v1/imports/templates") {
        return jsonResponse({ items: TEMPLATES });
      }
      if (
        url.pathname === "/api/v1/imports/preflight" &&
        req.method === "POST"
      ) {
        preflightBodies.push(
          JSON.parse(await req.clone().text()) as Record<string, unknown>,
        );
        return jsonResponse({
          operation: "SUBJECT_CONTEXT_ASSIGNMENT",
          headers: ["subject_code", "subject_name", "college", "division"],
          ignored_columns: [],
          total_rows: 1,
          valid_rows: 1,
          skipped_existing_rows: 0,
          invalid_rows: 0,
          preview_truncated: false,
          auto_create_groups: [],
          rows: [
            {
              row_number: 1,
              status: "VALID",
              error_code: null,
              error_message: null,
            },
          ],
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter
        initialEntries={["/imports?operation=SUBJECT_CONTEXT_ASSIGNMENT"]}
      >
        <AppShell />
      </MemoryRouter>,
    );

    // Switch from Selected Basket Cohorts to Inline Curriculum Columns
    const inlineRadio = await screen.findByRole("radio", {
      name: /Inline Curriculum Columns/i,
    });
    fireEvent.click(inlineRadio);

    expect(
      screen.getByText(/blank optional tier = \(None\)/i),
    ).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("Spreadsheet or CSV content"), {
      target: {
        value:
          "subject_code,subject_name,college,division\nCS501,Algorithms,Engineering,\n",
      },
    });

    const preflightBtn = screen.getByRole("button", { name: "Run preflight" });
    expect(preflightBtn).not.toBeDisabled();
    fireEvent.click(preflightBtn);

    await waitFor(() => {
      expect(preflightBodies).toHaveLength(1);
    });
    expect(preflightBodies[0].operation).toBe("SUBJECT_CONTEXT_ASSIGNMENT");
    expect(preflightBodies[0].academic_group_ids).toBeUndefined();
  });

  it("paginates 700-row truncated preflight & execute results to 50 rows per page (<=1500 DOM nodes) with All/Valid/Skipped/Invalid tabs and PREFIX_VALUE_CONFLICT display", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-page50",
    );

    const previewRows = Array.from({ length: 130 }, (_, idx) => {
      const rowNumber = idx + 1;
      if (idx < 60) {
        return {
          row_number: rowNumber,
          status: "VALID",
          error_code: null,
          error_message: null,
        };
      }
      if (idx < 75) {
        return {
          row_number: rowNumber,
          status: "SKIPPED_EXISTING",
          error_code: null,
          error_message: null,
        };
      }
      return {
        row_number: rowNumber,
        status: "INVALID",
        values: {
          name: `Student ${rowNumber}`,
          email: `s${rowNumber}@inst.edu`,
          enrollment_number: `ENR-${rowNumber}`,
          college: "SOE",
        },
        error_code: "PREFIX_VALUE_CONFLICT",
        error_message:
          'Column "college" has value "SOE", which conflicts with pinned default "LIT"',
      };
    });

    const executeRows = Array.from({ length: 120 }, (_, idx) => {
      const rowNumber = idx + 1;
      if (idx < 65) {
        return {
          row_number: rowNumber,
          status: "SUCCEEDED",
          error_code: null,
          error_message: null,
        };
      }
      return {
        row_number: rowNumber,
        status: "FAILED",
        values: { email: `s${rowNumber}@inst.edu` },
        error_code: "PREFIX_VALUE_CONFLICT",
        error_message: 'Column "college" conflicts with pinned default "LIT"',
      };
    });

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
        url.pathname === "/api/v1/imports/preflight" &&
        req.method === "POST"
      ) {
        return jsonResponse({
          operation: "STUDENT_ONBOARDING",
          headers: ["name", "email", "enrollment_number", "college"],
          ignored_columns: [],
          total_rows: 3000,
          valid_rows: 2000,
          skipped_existing_rows: 945,
          invalid_rows: 55,
          preview_truncated: true,
          auto_create_groups: [],
          rows: previewRows,
        });
      }
      if (url.pathname === "/api/v1/imports/execute" && req.method === "POST") {
        return jsonResponse({
          operation: "STUDENT_ONBOARDING",
          ignored_columns: [],
          total_rows: 120,
          succeeded_rows: 65,
          skipped_existing_rows: 0,
          failed_rows: 55,
          created_groups: [],
          results: executeRows,
          error_csv: "\uFEFFemail,error_code,error_message\n",
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/imports?operation=STUDENT_ONBOARDING"]}>
        <AppShell />
      </MemoryRouter>,
    );

    fireEvent.change(
      await screen.findByLabelText("Spreadsheet or CSV content"),
      {
        target: {
          value:
            "name,email,enrollment_number,college\nAsha,asha@inst.edu,ENR-1,LIT\n",
        },
      },
    );
    fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));

    const preflightSection = await screen.findByRole("region", {
      name: "3. Review preflight & duplicates",
    });

    expect(
      within(preflightSection).getByText(/Preview truncated/i),
    ).toBeInTheDocument();

    // Only 50 data rows rendered in DOM table on page 1 (well under 1500 DOM nodes)
    const preflightTable = within(preflightSection).getByRole("table");
    expect(preflightTable.querySelectorAll("tbody tr").length).toBe(50);
    expect(preflightTable.querySelectorAll("*").length).toBeLessThanOrEqual(
      1500,
    );
    expect(
      within(preflightSection).getByText("Page 1 of 3"),
    ).toBeInTheDocument();

    // Switch to Invalid filter tab -> shows PREFIX_VALUE_CONFLICT rows (55 rows -> 2 pages)
    fireEvent.click(
      within(preflightSection).getByRole("tab", { name: /Invalid \(55\)/i }),
    );
    expect(
      within(preflightSection).getByRole("table").querySelectorAll("tbody tr")
        .length,
    ).toBe(50);
    expect(
      within(preflightSection).getAllByText(/PREFIX_VALUE_CONFLICT/).length,
    ).toBeGreaterThan(0);

    fireEvent.click(
      within(preflightSection).getByRole("button", { name: "Next" }),
    );
    expect(
      within(preflightSection).getByRole("table").querySelectorAll("tbody tr")
        .length,
    ).toBe(5);
    expect(
      within(preflightSection).getByText("Page 2 of 2"),
    ).toBeInTheDocument();

    // Execute import and verify 50-row pagination on execute results too
    fireEvent.click(screen.getByRole("button", { name: "Run import" }));
    const resultsSection = await screen.findByRole("region", {
      name: "5. Import results",
    });
    const resultsTable = within(resultsSection).getByRole("table");
    expect(resultsTable.querySelectorAll("tbody tr").length).toBe(50);
    expect(resultsTable.querySelectorAll("*").length).toBeLessThanOrEqual(1500);
    expect(within(resultsSection).getByText("Page 1 of 3")).toBeInTheDocument();
  });

  it("paginates openGroupsQuery beyond 500 OPEN cohorts in SUBJECT_CONTEXT_ASSIGNMENT picker", async () => {
    window.sessionStorage.clear();
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-imp-pag",
    );
    const allOpenGroups: AcademicGroup[] = Array.from(
      { length: 505 },
      (_, idx) => ({
        id: `11111111-1111-1111-1111-${String(idx + 1).padStart(12, "0")}`,
        anchor_id: `ag${String(idx + 1).padStart(6, "0")}`,
        slug: `eng-cohort-${idx + 1}`,
        label: `Demo Cohort ${String(idx + 1).padStart(3, "0")}`,
        canonical_key: `college=demo|batch=${idx + 1}`,
        tiers: { college: "Demo", batch: String(idx + 1) },
        effective_from: "2026-07-01",
        effective_to: null,
        closed_at: null,
        active_student_count: 0,
        lifecycle_state: "OPEN",
        created_at: "2026-07-01T00:00:00Z",
        updated_at: "2026-07-01T00:00:00Z",
      }),
    );

    const requestedGroupPages: Array<{ limit: number; offset: number }> = [];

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
              id: "lvl-1",
              position: 1,
              key: "college",
              label: "College",
              tier_role: "STRUCTURAL",
              is_required: true,
              created_at: "2026-01-01T00:00:00Z",
            },
            {
              id: "lvl-2",
              position: 2,
              key: "batch",
              label: "Batch",
              tier_role: "INTAKE",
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
        const limit = Number(url.searchParams.get("limit") ?? "200");
        const offset = Number(url.searchParams.get("offset") ?? "0");
        requestedGroupPages.push({ limit, offset });
        return jsonResponse({
          items: allOpenGroups.slice(offset, offset + limit),
          total_count: allOpenGroups.length,
        });
      }
      if (url.pathname === "/api/v1/imports/templates") {
        return jsonResponse({ items: TEMPLATES });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter
        initialEntries={["/imports?operation=SUBJECT_CONTEXT_ASSIGNMENT"]}
      >
        <AppShell />
      </MemoryRouter>,
    );

    const groupPicker = await screen.findByLabelText("Add open academic group");
    fireEvent.focus(groupPicker);
    fireEvent.change(groupPicker, { target: { value: "Demo Cohort 505" } });

    expect(
      await screen.findByText(/Demo Cohort 505 \(ag000505\)/),
    ).toBeInTheDocument();
    expect(requestedGroupPages).toEqual([
      { limit: 500, offset: 0 },
      { limit: 500, offset: 500 },
    ]);
  });

  it("supports SUB_BATCH_ASSIGNMENT with auto_create_sub_batches confirmation gate and PROGRESSION cohort_transitions Intake change pill", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-subbatch",
    );

    const preflightBodies: Array<Record<string, unknown>> = [];
    const executeBodies: Array<Record<string, unknown>> = [];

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
              tier_role: "STRUCTURAL",
              is_required: true,
              created_at: "2026-01-01T00:00:00Z",
            },
            {
              id: "l2",
              position: 2,
              key: "batch",
              label: "Batch",
              tier_role: "INTAKE",
              is_required: true,
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/academic-groups/tier-options") {
        return jsonResponse({ levels: [] });
      }
      if (url.pathname === "/api/v1/imports/templates") {
        return jsonResponse({ items: TEMPLATES });
      }
      if (
        url.pathname === "/api/v1/imports/preflight" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        preflightBodies.push(body);
        if (body.operation === "SUB_BATCH_ASSIGNMENT") {
          return jsonResponse({
            operation: "SUB_BATCH_ASSIGNMENT",
            headers: [
              "enrollment_number",
              "email",
              "sub_batch",
              "effective_at",
            ],
            ignored_columns: [],
            total_rows: 1,
            valid_rows: 1,
            skipped_existing_rows: 0,
            invalid_rows: 0,
            preview_truncated: false,
            auto_create_groups: [],
            auto_create_sub_batches: [
              {
                academic_group_id: GROUP_1.id,
                canonical_key: GROUP_1.canonical_key,
                academic_group_label: GROUP_1.label,
                sub_batch_name: "Lab-A1",
              },
            ],
            rows: [
              {
                row_number: 1,
                status: "VALID",
                error_code: null,
                error_message: null,
              },
            ],
          });
        }
        return jsonResponse({
          operation: "PROGRESSION",
          headers: [
            "enrollment_number",
            "email",
            "college",
            "batch",
            "sub_batch",
            "effective_at",
          ],
          ignored_columns: [],
          total_rows: 2,
          valid_rows: 2,
          skipped_existing_rows: 0,
          invalid_rows: 0,
          preview_truncated: false,
          auto_create_groups: [],
          auto_create_sub_batches: [],
          cohort_transitions: [
            {
              target_group_id: GROUP_1.id,
              target_label: "Engineering / 2027",
              student_count: 2,
              is_intake_change: true,
            },
          ],
          rows: [
            {
              row_number: 1,
              status: "VALID",
              error_code: null,
              error_message: null,
            },
            {
              row_number: 2,
              status: "VALID",
              error_code: null,
              error_message: null,
            },
          ],
        });
      }
      if (url.pathname === "/api/v1/imports/execute" && req.method === "POST") {
        const body = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        executeBodies.push(body);
        return jsonResponse({
          operation: body.operation,
          ignored_columns: [],
          total_rows: 1,
          succeeded_rows: 1,
          skipped_existing_rows: 0,
          failed_rows: 0,
          created_groups: [],
          results: [
            {
              row_number: 1,
              status: "SUCCEEDED",
              error_code: null,
              error_message: null,
            },
          ],
          error_csv: null,
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter
        initialEntries={["/imports?operation=SUB_BATCH_ASSIGNMENT"]}
      >
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByText(
          (_, el) =>
            el?.tagName === "P" &&
            /Use __none__ in sub_batch to clear/i.test(el.textContent ?? ""),
        ),
      ).toBeInTheDocument();
    });

    // Omit effective_at column and supply via Batch Defaults instead
    fireEvent.change(screen.getByLabelText("Spreadsheet or CSV content"), {
      target: { value: "enrollment_number,sub_batch\nENR-1,Lab-A1\n" },
    });
    fireEvent.change(
      screen.getByLabelText(/Default effective timestamp \(effective_at\)/i),
      { target: { value: "2026-08-01T09:00" } },
    );

    fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));

    await waitFor(() => {
      expect(
        screen.getByText("Missing sub-batches will be created"),
      ).toBeInTheDocument();
    });
    expect(screen.getByText("Lab-A1")).toBeInTheDocument();

    const runBtn = screen.getByRole("button", { name: "Run import" });
    expect(runBtn).toBeDisabled();

    fireEvent.click(
      screen.getByLabelText("Confirm creation of 1 missing sub-batch"),
    );
    expect(runBtn).not.toBeDisabled();
    fireEvent.click(runBtn);

    await waitFor(() => {
      expect(executeBodies).toHaveLength(1);
    });
    expect(executeBodies[0].confirm_auto_create_sub_batches).toBe(true);

    // Switch to PROGRESSION and inspect cohort_transitions + Intake change pill
    fireEvent.click(screen.getByRole("button", { name: "Start new import" }));
    const templatesSection = screen.getByRole("region", {
      name: "1. Choose an import template",
    });
    fireEvent.click(
      within(templatesSection).getByRole("tab", { name: "Term Operations" }),
    );
    const progCard = within(templatesSection)
      .getByText("Student Progression")
      .closest("article");
    fireEvent.click(
      within(progCard as HTMLElement).getByRole("button", {
        name: /Select template|Active/,
      }),
    );

    fireEvent.change(screen.getByLabelText("Spreadsheet or CSV content"), {
      target: {
        value:
          "enrollment_number,college,batch,sub_batch,effective_at\nENR-1,Engineering,2027,Lab-A1,2026-09-01T09:00:00Z\n",
      },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));

    await waitFor(() => {
      expect(screen.getByText("Target cohort transitions")).toBeInTheDocument();
    });
    expect(screen.getByText("Engineering / 2027")).toBeInTheDocument();
    expect(screen.getByText("2 students")).toBeInTheDocument();
    expect(screen.getByText("Intake change")).toBeInTheDocument();
  });

  it("supports CSV/XLSX template format toggle (?format=xlsx) and .xlsx upload with ambiguous sheet picker dialog", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-xlsx-1",
    );

    const downloadUrls: string[] = [];
    const parseCalls: Array<{
      csrf: string | null;
      sheetName: string | null;
      filename: string | null;
    }> = [];
    const preflightBodies: Array<Record<string, unknown>> = [];

    const origCreateObjectURL = URL.createObjectURL;
    const origRevokeObjectURL = URL.revokeObjectURL;
    URL.createObjectURL = vi.fn(() => "blob:mock-xlsx");
    URL.revokeObjectURL = vi.fn();

    try {
      vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
        const req = input instanceof Request ? input : new Request(input);
        const method = init?.method ?? req.method;
        const headers = new Headers(init?.headers ?? req.headers);
        const url = new URL(req.url, "http://localhost");
        if (url.pathname === "/api/v1/persons/me") {
          return jsonResponse(makeManagementPerson());
        }
        if (url.pathname === "/api/v1/academic-hierarchy") {
          return jsonResponse({
            locked: true,
            levels: [
              {
                position: 1,
                key: "college",
                label: "College",
                is_required: true,
              },
              { position: 2, key: "batch", label: "Batch", is_required: true },
            ],
          });
        }
        if (url.pathname === "/api/v1/academic-groups/tier-options") {
          return jsonResponse({ levels: [] });
        }
        if (url.pathname === "/api/v1/imports/templates") {
          return jsonResponse({ items: TEMPLATES });
        }
        if (
          url.pathname ===
          "/api/v1/imports/templates/STUDENT_ONBOARDING/download"
        ) {
          downloadUrls.push(req.url);
          return new Response(new Uint8Array([0x50, 0x4b, 0x03, 0x04]), {
            status: 200,
            headers: {
              "Content-Type":
                "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
              "Content-Disposition":
                'attachment; filename="student_onboarding_template.xlsx"',
            },
          });
        }
        if (
          url.pathname === "/api/v1/imports/spreadsheet/parse" &&
          method === "POST"
        ) {
          const fd =
            init?.body instanceof FormData ? init.body : await req.formData();
          const uploaded = fd.get("file");
          const sheetName = fd.get("sheet_name");
          parseCalls.push({
            csrf: headers.get("X-CSRF-Token"),
            sheetName: typeof sheetName === "string" ? sheetName : null,
            filename: uploaded instanceof File ? uploaded.name : null,
          });
          if (!sheetName) {
            return jsonResponse(
              {
                code: "AMBIGUOUS_WORKBOOK_SHEETS",
                message: "Multiple visible non-empty sheets found.",
                details: { sheet_names: ["Instructions", "Students"] },
              },
              400,
            );
          }
          return jsonResponse({
            sheet_names: ["Instructions", "Students"],
            selected_sheet: String(sheetName),
            csv_text:
              "name,email,enrollment_number,college,batch\nRiya,riya@inst.edu,2603031050001,Engineering,2026\n",
          });
        }
        if (
          url.pathname === "/api/v1/imports/preflight" &&
          req.method === "POST"
        ) {
          preflightBodies.push(
            JSON.parse(await req.clone().text()) as Record<string, unknown>,
          );
          return jsonResponse({
            operation: "STUDENT_ONBOARDING",
            headers: TEMPLATES[1].headers,
            ignored_columns: [],
            total_rows: 1,
            valid_rows: 1,
            skipped_existing_rows: 0,
            invalid_rows: 0,
            preview_truncated: false,
            auto_create_groups: [],
            rows: [
              {
                row_number: 1,
                status: "VALID",
                error_code: null,
                error_message: null,
              },
            ],
          });
        }
        return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
      });

      render(
        <MemoryRouter
          initialEntries={["/imports?operation=STUDENT_ONBOARDING"]}
        >
          <AppShell />
        </MemoryRouter>,
      );

      await waitFor(() => {
        expect(screen.getByText("9 templates")).toBeInTheDocument();
      });

      // Switch template format toggle to XLSX and download template.
      const formatGroup = screen.getByRole("group", {
        name: "Template download format",
      });
      fireEvent.click(
        within(formatGroup).getByRole("button", { name: "XLSX" }),
      );

      const templatesSection = screen.getByRole("region", {
        name: "1. Choose an import template",
      });
      const studentCard = within(templatesSection)
        .getByText("Student Onboarding")
        .closest("article");
      expect(studentCard).not.toBeNull();
      fireEvent.click(
        within(studentCard as HTMLElement).getByRole("button", {
          name: "Download XLSX template",
        }),
      );

      await waitFor(() => {
        expect(downloadUrls).toHaveLength(1);
      });
      expect(
        new URL(downloadUrls[0], "http://localhost").searchParams.get("format"),
      ).toBe("xlsx");

      // Upload .xlsx file and verify AMBIGUOUS_WORKBOOK_SHEETS opens native <dialog> sheet picker.
      const fileInput = screen.getByLabelText(
        "Upload CSV or Excel (.xlsx) file",
      );
      expect(fileInput).toHaveAttribute(
        "accept",
        ".csv,text/csv,.xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      );
      const xlsxFile = new File(
        [new Uint8Array([0x50, 0x4b, 0x03, 0x04])],
        "roster.xlsx",
        {
          type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
        },
      );
      fireEvent.change(fileInput, { target: { files: [xlsxFile] } });

      await waitFor(() => {
        expect(parseCalls).toHaveLength(1);
      });
      const sheetDialog = await screen.findByRole("dialog", {
        name: "Select worksheet to import",
      });
      expect(parseCalls).toHaveLength(1);
      expect(parseCalls[0]).toEqual({
        csrf: "csrf-xlsx-1",
        sheetName: null,
        filename: "roster.xlsx",
      });

      // Select "Students" sheet and submit.
      fireEvent.click(within(sheetDialog).getByLabelText("Students"));
      fireEvent.click(
        within(sheetDialog).getByRole("button", { name: "Import sheet" }),
      );

      await waitFor(() => {
        expect(parseCalls).toHaveLength(2);
      });
      expect(parseCalls[1]).toEqual({
        csrf: "csrf-xlsx-1",
        sheetName: "Students",
        filename: "roster.xlsx",
      });

      // Normalized csv_text populates textarea + column mapper with 13-digit ID preserved.
      await waitFor(() => {
        expect(screen.getByLabelText("Spreadsheet or CSV content")).toHaveValue(
          "name,email,enrollment_number,college,batch\nRiya,riya@inst.edu,2603031050001,Engineering,2026\n",
        );
      });

      fireEvent.click(screen.getByRole("button", { name: "Run preflight" }));
      await waitFor(() => {
        expect(preflightBodies).toHaveLength(1);
      });
      expect(preflightBodies[0].csv_text).toContain("2603031050001");
    } finally {
      URL.createObjectURL = origCreateObjectURL;
      URL.revokeObjectURL = origRevokeObjectURL;
    }
  });

  it("displays AlertBanner and clears csvText when .xlsx parse fails with 400 INVALID_SPREADSHEET", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-xlsx-err",
    );

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const req = input instanceof Request ? input : new Request(input);
      const method = init?.method ?? req.method;
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeManagementPerson());
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse({ locked: false, levels: [] });
      }
      if (url.pathname === "/api/v1/imports/templates") {
        return jsonResponse({ items: TEMPLATES });
      }
      if (
        url.pathname === "/api/v1/imports/spreadsheet/parse" &&
        method === "POST"
      ) {
        return jsonResponse(
          {
            code: "INVALID_SPREADSHEET",
            message: "Macro-enabled workbooks (.xlsm) are not supported.",
          },
          400,
        );
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/imports?operation=STUDENT_ONBOARDING"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const fileInput = await screen.findByLabelText(
      "Upload CSV or Excel (.xlsx) file",
    );
    const badFile = new File(
      [new Uint8Array([0x50, 0x4b, 0x03, 0x04])],
      "bad.xlsx",
      {
        type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      },
    );
    fireEvent.change(fileInput, { target: { files: [badFile] } });

    await waitFor(() => {
      expect(screen.getByRole("alert")).toHaveTextContent(
        "Macro-enabled workbooks (.xlsm) are not supported.",
      );
    });
    expect(screen.getByLabelText("Spreadsheet or CSV content")).toHaveValue("");
    expect(
      screen.getByRole("button", { name: "Run preflight" }),
    ).toBeDisabled();
  });

  it("closes sheet picker dialog on Cancel without making a second spreadsheet parse call", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-xlsx-cancel",
    );

    let parseCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const req = input instanceof Request ? input : new Request(input);
      const method = init?.method ?? req.method;
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(makeManagementPerson());
      }
      if (url.pathname === "/api/v1/academic-hierarchy") {
        return jsonResponse({ locked: false, levels: [] });
      }
      if (url.pathname === "/api/v1/imports/templates") {
        return jsonResponse({ items: TEMPLATES });
      }
      if (
        url.pathname === "/api/v1/imports/spreadsheet/parse" &&
        method === "POST"
      ) {
        parseCount += 1;
        return jsonResponse(
          {
            code: "AMBIGUOUS_WORKBOOK_SHEETS",
            message: "Multiple visible non-empty sheets found.",
            details: { sheet_names: ["Sheet1", "Sheet2"] },
          },
          400,
        );
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/imports?operation=STUDENT_ONBOARDING"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const fileInput = await screen.findByLabelText(
      "Upload CSV or Excel (.xlsx) file",
    );
    const multiFile = new File(
      [new Uint8Array([0x50, 0x4b, 0x03, 0x04])],
      "multi.xlsx",
      {
        type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      },
    );
    fireEvent.change(fileInput, { target: { files: [multiFile] } });

    const sheetDialog = await screen.findByRole("dialog", {
      name: "Select worksheet to import",
    });
    expect(parseCount).toBe(1);

    fireEvent.click(
      within(sheetDialog).getByRole("button", { name: "Cancel" }),
    );

    await waitFor(() => {
      expect(
        screen.queryByRole("dialog", { name: "Select worksheet to import" }),
      ).not.toBeInTheDocument();
    });
    expect(parseCount).toBe(1);
    expect(screen.getByLabelText("Spreadsheet or CSV content")).toHaveValue("");
  });
});
