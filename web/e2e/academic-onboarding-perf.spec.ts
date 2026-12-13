import AxeBuilder from "@axe-core/playwright";
import {
  type Download,
  expect,
  type Locator,
  type Page,
  test,
} from "@playwright/test";

declare const process: {
  env: Record<string, string | undefined>;
};

type FilePayload = Extract<
  Parameters<Locator["setInputFiles"]>[0],
  { name: string }
>;

declare const Buffer: {
  from(value: string): FilePayload["buffer"];
};

const ADMIN_EMAIL = process.env.E2E_ADMIN_EMAIL ?? "admin@elearning.local";
const ADMIN_PASSWORD =
  process.env.E2E_ADMIN_PASSWORD ?? "elearn-local-admin-2026";

async function signInWithPassword(page: Page, email: string, password: string) {
  await page.goto("/login");
  await expect(
    page.getByRole("heading", { name: "Sign in", exact: true }),
  ).toBeVisible();

  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();

  const takeoverBtn = page.getByRole("button", {
    name: "End other session & sign in",
  });
  const welcomeHeading = page.getByRole("heading", { name: /^Welcome,/ });

  await expect(takeoverBtn.or(welcomeHeading)).toBeVisible();
  if (await takeoverBtn.isVisible()) {
    await takeoverBtn.click();
  }
  await expect(welcomeHeading).toBeVisible();
}

async function readDownloadText(download: Download): Promise<string> {
  const stream = await download.createReadStream();
  if (!stream) {
    throw new Error("Download stream unavailable");
  }
  const chunks: Uint8Array[] = [];
  for await (const chunk of stream as AsyncIterable<Uint8Array | string>) {
    if (typeof chunk === "string") {
      chunks.push(new TextEncoder().encode(chunk));
    } else {
      chunks.push(chunk);
    }
  }
  const total = chunks.reduce((acc, c) => acc + c.byteLength, 0);
  const merged = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    merged.set(c, offset);
    offset += c.byteLength;
  }
  return new TextDecoder("utf-8", { ignoreBOM: true }).decode(merged);
}

async function selectComboboxOption(
  page: Page,
  inputId: string,
  listboxLabel: string,
  optionName: string | RegExp,
) {
  const input = page.locator(`#${inputId}`);
  await input.click();
  const listbox = page.getByRole("listbox", { name: listboxLabel });
  await expect(listbox).toBeVisible();
  await listbox.getByRole("option", { name: optionName }).first().click();
  await expect(listbox).toBeHidden();
}

function futureLocalDateTime(minutesAhead: number): string {
  const d = new Date(Date.now() + minutesAhead * 60_000);
  const offset = d.getTimezoneOffset();
  return new Date(d.getTime() - offset * 60_000).toISOString().slice(0, 16);
}

async function fillCustomCombobox(page: Page, inputId: string, value: string) {
  const input = page.locator(`#${inputId}`);
  await input.fill(value);
  await input.press("Escape");
}

async function switchRole(page: Page, role: string) {
  const switchRoleBtn = page.getByRole("button", { name: /Switch role/i });
  await expect(switchRoleBtn).toBeVisible();
  await switchRoleBtn.click();
  await page.getByRole("menuitemradio", { name: role, exact: true }).click();
  await expect(
    page.getByRole("banner").getByText(role, { exact: true }),
  ).toBeVisible();
}

test.describe("academic taxonomy onboarding v2 constrained E2E (Flows 1-12)", () => {
  test("constrained 4x CPU / 1.5 Mbps E2E: Flows 1-12, 3,000-row Preflight Long Task <= 100ms, DOM <= 1500, and 1440px/375px WCAG 2.1 AA", async ({
    page,
  }) => {
    test.setTimeout(300_000);

    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });
    await cdp.send("Network.enable");
    await cdp.send("Network.emulateNetworkConditions", {
      offline: false,
      latency: 100,
      downloadThroughput: (1.5 * 1024 * 1024) / 8,
      uploadThroughput: (1.5 * 1024 * 1024) / 8,
    });

    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    await test.step("Flow 1: Day-0 Multi-College Setup (<= 2 matrix submissions, 0 CSVs, > 200 blocked)", async () => {
      await page.goto("/groups");
      await expect(
        page.getByRole("heading", { name: "Academic groups" }),
      ).toBeVisible();

      await page.getByRole("button", { name: "Configure hierarchy" }).click();
      const hierDialog = page.getByRole("dialog", {
        name: "Configure academic hierarchy",
      });
      await expect(hierDialog).toBeVisible();
      await hierDialog
        .getByRole("button", { name: "Standard Engineering / Multi-Campus" })
        .click();
      // Mark Semester required on Day-0 so Flow 2 demonstrates relaxing a required tier.
      await hierDialog.locator("#hier-req-5").check();
      await hierDialog.getByRole("button", { name: "Save hierarchy" }).click();
      await expect(hierDialog).toBeHidden();

      // Verify > 200 combinations are blocked client-side before DB writes.
      await page.getByRole("button", { name: "Create group" }).click();
      const createDialog = page.getByRole("dialog", {
        name: "Create academic group",
      });
      await expect(createDialog).toBeVisible();
      await createDialog
        .getByRole("button", { name: "Matrix generator" })
        .click();

      await fillCustomCombobox(page, "matrix-fixed-college", "LIT");
      await fillCustomCombobox(page, "matrix-fixed-degree", "B.Tech");
      await createDialog
        .getByRole("button", { name: "Branch varying" })
        .click();
      await createDialog
        .locator("#matrix-varying-branch")
        .fill("B1, B2, B3, B4, B5, B6, B7, B8, B9, B10, B11");
      await fillCustomCombobox(page, "matrix-fixed-batch", "2026-2030");
      await fillCustomCombobox(page, "matrix-fixed-semester", "S1");
      await createDialog
        .getByRole("button", { name: "Division varying" })
        .click();
      await createDialog
        .locator("#matrix-varying-division")
        .fill(
          "D1, D2, D3, D4, D5, D6, D7, D8, D9, D10, D11, D12, D13, D14, D15, D16, D17, D18, D19, D20",
        );

      await expect(
        createDialog.getByText(
          "Matrix generator supports at most 200 combinations per batch (currently 220).",
        ),
      ).toBeVisible();
      await expect(
        createDialog.getByRole("button", { name: "Generate 220 groups" }),
      ).toBeDisabled();

      // Submission 1 of 2: 36 B.Tech cohorts (3 branches x 2 specializations x 6 divisions)
      await createDialog
        .locator("#matrix-varying-branch")
        .fill("CSE, ECE, AI & ML");
      await createDialog
        .getByRole("button", { name: "Specialization varying" })
        .click();
      await createDialog
        .locator("#matrix-varying-specialization")
        .fill("Core, Honors");
      await createDialog
        .locator("#matrix-varying-division")
        .fill("A, B, C, D, E, F");
      await expect(createDialog).toContainText("3 × 2 × 6 = 36 cohorts");
      await createDialog
        .getByRole("button", { name: "Generate 36 groups" })
        .click();
      await expect(createDialog).toBeHidden();

      // Submission 2 of 2: 12 BCA cohorts (branch = null, 2 specializations x 6 divisions)
      await page.getByRole("button", { name: "Create group" }).click();
      await expect(createDialog).toBeVisible();
      await createDialog
        .getByRole("button", { name: "Matrix generator" })
        .click();
      await fillCustomCombobox(page, "matrix-fixed-college", "LIT");
      await fillCustomCombobox(page, "matrix-fixed-degree", "BCA");
      await fillCustomCombobox(page, "matrix-fixed-branch", "");
      await createDialog
        .getByRole("button", { name: "Specialization varying" })
        .click();
      await createDialog
        .locator("#matrix-varying-specialization")
        .fill("Cloud, Data");
      await fillCustomCombobox(page, "matrix-fixed-batch", "2026-2030");
      await fillCustomCombobox(page, "matrix-fixed-semester", "S1");
      await createDialog
        .getByRole("button", { name: "Division varying" })
        .click();
      await createDialog
        .locator("#matrix-varying-division")
        .fill("A, B, C, D, E, F");
      await expect(createDialog).toContainText("2 × 6 = 12 cohorts");
      await createDialog
        .getByRole("button", { name: "Generate 12 groups" })
        .click();
      await expect(createDialog).toBeHidden();

      await expect(page.getByText("48 groups", { exact: true })).toBeVisible();
    });

    await test.step("Flow 2: Mid-Year Program Launch (relax required tier, add department, non-semester PhD)", async () => {
      await page.getByRole("button", { name: "Configure hierarchy" }).click();
      const hierDialog = page.getByRole("dialog", {
        name: "Configure academic hierarchy",
      });
      await expect(hierDialog).toBeVisible();
      await expect(
        hierDialog.getByText(/Academic groups exist\./),
      ).toBeVisible();

      // Relax Semester from required -> optional, and add optional department tier.
      await hierDialog.locator("#hier-req-5").uncheck();
      await hierDialog.getByRole("button", { name: "Add tier level" }).click();
      await hierDialog.locator("#hier-key-7").fill("department");
      await hierDialog.locator("#hier-label-7").fill("Department");
      await hierDialog.getByRole("button", { name: "Save hierarchy" }).click();
      await expect(hierDialog).toBeHidden();

      // Launch non-semester PhD cohort (semester = null)
      await page.getByRole("button", { name: "Create group" }).click();
      const createDialog = page.getByRole("dialog", {
        name: "Create academic group",
      });
      await expect(createDialog).toBeVisible();
      await fillCustomCombobox(page, "create-group-tier-college", "LIT");
      await fillCustomCombobox(page, "create-group-tier-degree", "PhD");
      await fillCustomCombobox(page, "create-group-tier-batch", "2026-2030");
      await fillCustomCombobox(
        page,
        "create-group-tier-department",
        "Computer Science",
      );
      await createDialog.getByRole("button", { name: "Save group" }).click();
      await expect(createDialog).toBeHidden();

      // Create division-less S1 cohort for Flow 9 exact blank-division inline match proof.
      await page.getByRole("button", { name: "Create group" }).click();
      await expect(createDialog).toBeVisible();
      await fillCustomCombobox(page, "create-group-tier-college", "LIT");
      await fillCustomCombobox(page, "create-group-tier-degree", "B.Tech");
      await fillCustomCombobox(page, "create-group-tier-branch", "CSE");
      await fillCustomCombobox(page, "create-group-tier-batch", "2026-2030");
      await fillCustomCombobox(page, "create-group-tier-semester", "S1");
      await createDialog.getByRole("button", { name: "Save group" }).click();
      await expect(createDialog).toBeHidden();
    });

    await test.step("Flow 4 & 5: Partial-Prefix Onboarding (<= 7 cols + auto-create), Single-Cohort 3-col, and __none__ conflict", async () => {
      await selectComboboxOption(
        page,
        "tier-filter-college",
        "College options",
        /^LIT\b/,
      );
      await selectComboboxOption(
        page,
        "tier-filter-degree",
        "Degree options",
        /^B\.Tech\b/,
      );
      await page.getByRole("button", { name: /All tiers \(\d+\)/ }).click();
      const allTiersDialog = page.getByRole("dialog", {
        name: /All tiers \(\d+\)/,
      });
      await expect(allTiersDialog).toBeVisible();
      await selectComboboxOption(
        page,
        "all-tiers-filter-batch",
        "Batch options",
        /^2026-2030\b/,
      );
      await selectComboboxOption(
        page,
        "all-tiers-filter-semester",
        "Semester options",
        /^S1\b/,
      );
      await allTiersDialog.getByRole("button", { name: "Done" }).click();
      await expect(allTiersDialog).toBeHidden();

      await page.getByRole("link", { name: "Import into this prefix" }).click();
      await expect(page).toHaveURL(/\/imports\?.*tier=college%3ALIT/);
      await expect(
        page.getByRole("heading", { name: "Bulk imports" }),
      ).toBeVisible();
      await expect(page.getByText("college: LIT")).toBeVisible();
      await expect(page.getByText("degree: B.Tech")).toBeVisible();
      await expect(page.getByText("batch: 2026-2030")).toBeVisible();
      await expect(page.getByText("semester: S1")).toBeVisible();

      const studentCard = page
        .locator("article")
        .filter({ hasText: "Student Onboarding" });
      await studentCard.getByRole("button", { name: /Select|Active/ }).click();

      const [templateDownload] = await Promise.all([
        page.waitForEvent("download"),
        studentCard
          .getByRole("button", { name: "Download CSV template" })
          .click(),
      ]);
      const templateCsv = await readDownloadText(templateDownload);
      expect(templateCsv.startsWith("\uFEFF")).toBe(true);
      const templateHeaders = templateCsv
        .replace(/^\uFEFF/, "")
        .trim()
        .split(",");
      expect(templateHeaders).not.toContain("college");
      expect(templateHeaders).not.toContain("degree");
      expect(templateHeaders).not.toContain("batch");
      expect(templateHeaders).not.toContain("semester");

      // Flow 4: <= 7 column CSV with missing leaf division Z auto-created.
      const flow4Csv = [
        "name,email,enrollment_number,branch,specialization,division",
        "Aarav Mehta,aarav.mehta@lit.edu,LIT26CSE001,CSE,Core,A",
        "Diya Nair,diya.nair@lit.edu,LIT26CSE002,CSE,Core,A",
        "Kabir Rao,kabir.rao@lit.edu,LIT26CSE003,CSE,Core,B",
        "Meera Iyer,meera.iyer@lit.edu,LIT26CSE004,CSE,Core,Z",
      ].join("\n");
      await page.getByLabel("Spreadsheet or CSV content").fill(flow4Csv);
      await page.getByRole("button", { name: "Run preflight" }).click();

      await expect(
        page.getByRole("heading", { name: /Review preflight/i }),
      ).toBeVisible();
      await expect(
        page.getByText("Missing academic groups will be created"),
      ).toBeVisible();
      await page
        .getByLabel(/Confirm creation of 1 missing academic group/i)
        .check();
      await page.getByRole("button", { name: "Run import" }).click();

      await expect(
        page.getByRole("heading", { name: /Import results/i }),
      ).toBeVisible();
      await expect(
        page.getByText("Succeeded: 4", { exact: true }),
      ).toBeVisible();
      await expect(page.getByText("Created academic groups")).toBeVisible();

      // Flow 5: Single-cohort rapid 3-column CSV
      await page.getByRole("button", { name: "Start new import" }).click();
      await fillCustomCombobox(page, "imports-default-tier-branch", "CSE");
      await fillCustomCombobox(
        page,
        "imports-default-tier-specialization",
        "Core",
      );
      await fillCustomCombobox(page, "imports-default-tier-division", "A");

      await page
        .getByLabel("Spreadsheet or CSV content")
        .fill(
          "name,email,enrollment_number\nRohan Verma,rohan.verma@lit.edu,LIT26CSE005",
        );
      await page.getByRole("button", { name: "Run preflight" }).click();
      await expect(page.getByText("Valid: 1", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Run import" }).click();
      await expect(
        page.getByText("Succeeded: 1", { exact: true }),
      ).toBeVisible();

      // __none__ conflict verification
      await page.getByRole("button", { name: "Start new import" }).click();
      await page
        .locator("section")
        .filter({ hasText: "Prefix defaults" })
        .getByRole("button", { name: "Clear", exact: true })
        .click();

      await selectComboboxOption(
        page,
        "imports-default-tier-college",
        "College options",
        /^LIT\b/,
      );
      await selectComboboxOption(
        page,
        "imports-default-tier-degree",
        "Degree options",
        /^BCA\b/,
      );
      await selectComboboxOption(
        page,
        "imports-default-tier-branch",
        "Branch options",
        /^\(None\)/,
      );
      await expect(page.getByText("branch: (None)")).toBeVisible();

      await page
        .getByLabel("Spreadsheet or CSV content")
        .fill(
          "name,email,enrollment_number,branch,specialization,batch,semester,division\nConflict Student,conflict@lit.edu,LIT26BCA999,CSE,Cloud,2026-2030,S1,A",
        );
      await page.getByRole("button", { name: "Run preflight" }).click();
      await expect(page.getByText("Invalid: 1", { exact: true })).toBeVisible();
      await expect(page.getByText("PREFIX_VALUE_CONFLICT")).toBeVisible();

      await page
        .locator("section")
        .filter({ hasText: "Prefix defaults" })
        .getByRole("button", { name: "Clear", exact: true })
        .click();
      await page
        .locator("section")
        .filter({ hasText: "Upload spreadsheet or CSV data" })
        .getByRole("button", { name: "Clear", exact: true })
        .click();
    });

    await test.step("Perf Gate: 3,000-row Preflight Long Task <= 100ms & DOM <= 1500 under 4x CPU", async () => {
      await fillCustomCombobox(page, "imports-default-tier-college", "LIT");
      await fillCustomCombobox(page, "imports-default-tier-degree", "B.Tech");
      await fillCustomCombobox(page, "imports-default-tier-branch", "CSE");
      await fillCustomCombobox(
        page,
        "imports-default-tier-specialization",
        "Core",
      );
      await fillCustomCombobox(page, "imports-default-tier-batch", "2026-2030");
      await fillCustomCombobox(page, "imports-default-tier-semester", "S1");
      await fillCustomCombobox(page, "imports-default-tier-division", "A");

      const rows3000 = ["name,email,enrollment_number"];
      for (let i = 1; i <= 3000; i++) {
        rows3000.push(`Perf Student ${i},perf${i}@lit.edu,PERF26${i}`);
      }
      await page.locator("#csv-file-input").setInputFiles({
        name: "onboard_3000.csv",
        mimeType: "text/csv",
        buffer: Buffer.from(rows3000.join("\n")),
      });

      await page.evaluate(() => {
        const win = window as unknown as {
          __e2eLongTasks?: number[];
          __e2eObserver?: PerformanceObserver;
        };
        win.__e2eLongTasks = [];
        win.__e2eObserver?.disconnect();
        const observer = new PerformanceObserver((list) => {
          for (const entry of list.getEntries()) {
            win.__e2eLongTasks?.push(entry.duration);
          }
        });
        observer.observe({ entryTypes: ["longtask"] });
        win.__e2eObserver = observer;
      });

      const preflightRespPromise = page.waitForResponse(
        (res) =>
          res.url().includes("/api/v1/imports/preflight") &&
          res.request().method() === "POST",
      );
      await page.getByRole("button", { name: "Run preflight" }).click();
      await preflightRespPromise;

      // Measure Stage 3 table render Long Tasks (without wiping before render settles).
      await expect(
        page.getByRole("heading", { name: /Review preflight/i }),
      ).toBeVisible();
      await expect(page.getByText("Total: 3000")).toBeVisible();
      await expect(
        page.getByText(/Preview truncated for responsiveness/),
      ).toBeVisible();
      await page.waitForTimeout(150);

      const stage3RenderLongTask = await page.evaluate(() => {
        const win = window as unknown as { __e2eLongTasks?: number[] };
        const durations = win.__e2eLongTasks ?? [];
        win.__e2eLongTasks = [];
        return durations.length > 0 ? Math.max(...durations) : 0;
      });
      expect(stage3RenderLongTask).toBeLessThanOrEqual(100);

      const domTableNodes = await page.evaluate(
        () => document.querySelectorAll("table *").length,
      );
      expect(domTableNodes).toBeLessThanOrEqual(1500);

      // Measure Stage 3 filter switch under 4x CPU throttle with 50-row pagination.
      await page.getByRole("tab", { name: /^Valid \(3000\)/ }).click();
      await page.waitForTimeout(150);
      const tabSwitchLongTask = await page.evaluate(() => {
        const win = window as unknown as {
          __e2eLongTasks?: number[];
          __e2eObserver?: PerformanceObserver;
        };
        win.__e2eObserver?.disconnect();
        const durations = win.__e2eLongTasks ?? [];
        return durations.length > 0 ? Math.max(...durations) : 0;
      });
      expect(tabSwitchLongTask).toBeLessThanOrEqual(100);

      await page
        .locator("section")
        .filter({ hasText: "Upload spreadsheet or CSV data" })
        .getByRole("button", { name: "Clear", exact: true })
        .click();
    });

    await test.step("Flow 3 & 12: Cumulative Multi-Round Mapper/Skip + Error CSV Phone Round-Trip + Correction preserves started_at", async () => {
      // Flow 3: Messy registrar CSV with Column Mapper + skip_already_onboarded
      await page.getByLabel(/Skip already-onboarded students/i).check();

      const messyCsv = [
        "Sr No,Roll No,Student Name,Mail,phone",
        "1,LIT26CSE001,Aarav Mehta,aarav.mehta@lit.edu,+91-9811111111",
        "2,LIT26CSE999,Mismatch Student,diya.nair@lit.edu,+91-9822222222",
        "3,LIT26CSE006,Sana Kapoor,sana.kapoor@lit.edu,+91-9833333333",
      ].join("\n");
      await page.getByLabel("Spreadsheet or CSV content").fill(messyCsv);
      await page.getByRole("button", { name: "Run preflight" }).click();

      await expect(page.getByText("Ignored columns: Sr No")).toBeVisible();
      await expect(page.getByText("Valid: 1", { exact: true })).toBeVisible();
      await expect(page.getByText("Skipped: 1", { exact: true })).toBeVisible();
      await expect(page.getByText("Invalid: 1", { exact: true })).toBeVisible();
      await page.getByRole("tab", { name: /^Invalid \(1\)/ }).click();
      await expect(page.getByText("EMAIL_ALREADY_EXISTS")).toBeVisible();

      await page.getByRole("button", { name: "Run import" }).click();
      await expect(
        page.getByText("Succeeded: 1", { exact: true }),
      ).toBeVisible();
      await expect(page.getByText("Skipped: 1", { exact: true })).toBeVisible();
      await expect(page.getByText("Failed: 1", { exact: true })).toBeVisible();

      const [flow3ErrorDl] = await Promise.all([
        page.waitForEvent("download"),
        page.getByRole("button", { name: "Download error CSV" }).click(),
      ]);
      const flow3ErrorText = await readDownloadText(flow3ErrorDl);
      expect(flow3ErrorText).toContain("diya.nair@lit.edu");
      expect(flow3ErrorText).not.toContain("aarav.mehta@lit.edu");

      // Flow 12: Error Recovery (+91-9876543210 round-trip)
      await page.getByRole("button", { name: "Start new import" }).click();
      await page.getByLabel(/Skip already-onboarded students/i).uncheck();

      await page
        .getByLabel("Spreadsheet or CSV content")
        .fill(
          [
            "name,email,enrollment_number,phone",
            "Vikram Joshi,vikram.joshi@lit.edu,LIT26CSE007,+91-9876543210",
            "Neha Gupta,bad-email,LIT26CSE008,+91-9876543210",
          ].join("\n"),
        );
      await page.getByRole("button", { name: "Run preflight" }).click();
      await page.getByRole("button", { name: "Run import" }).click();
      await expect(
        page.getByText("Succeeded: 1", { exact: true }),
      ).toBeVisible();
      await expect(page.getByText("Failed: 1", { exact: true })).toBeVisible();

      const [flow12ErrorDl] = await Promise.all([
        page.waitForEvent("download"),
        page.getByRole("button", { name: "Download error CSV" }).click(),
      ]);
      const rawErrorCsv = await readDownloadText(flow12ErrorDl);
      expect(rawErrorCsv).toContain("'+91-9876543210");
      expect(rawErrorCsv).toContain("error_code");
      expect(rawErrorCsv).toContain("error_message");

      const fixedErrorCsv = rawErrorCsv.replace(
        "bad-email",
        "neha.gupta@lit.edu",
      );
      await page.getByRole("button", { name: "Start new import" }).click();
      await page.getByLabel("Spreadsheet or CSV content").fill(fixedErrorCsv);
      await page.getByRole("button", { name: "Run preflight" }).click();
      await expect(
        page.getByText(/Ignored columns:.*error_code.*error_message/),
      ).toBeVisible();
      await expect(page.getByText("Valid: 1", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Run import" }).click();
      await expect(
        page.getByText("Succeeded: 1", { exact: true }),
      ).toBeVisible();

      const nehaPhone = await page.evaluate(async () => {
        const res = await fetch("/api/v1/people?q=neha.gupta@lit.edu");
        const data = (await res.json()) as {
          items: Array<{ phone?: string | null }>;
        };
        return data.items[0]?.phone ?? null;
      });
      expect(nehaPhone).toBe("+91-9876543210");

      // Flow 12 part 2: CORRECTION preserves started_at
      const originalStartedAt = await page.evaluate(async () => {
        const grpRes = await fetch(
          "/api/v1/academic-groups?tier=college:LIT&tier=degree:B.Tech&tier=branch:CSE&tier=specialization:Core&tier=semester:S1&tier=division:A",
        );
        const grpData = (await grpRes.json()) as {
          items: Array<{ slug: string }>;
        };
        const slug = grpData.items[0]?.slug;
        const rosterRes = await fetch(`/api/v1/academic-groups/${slug}/roster`);
        const roster = (await rosterRes.json()) as {
          members: Array<{ enrollment_number: string; started_at: string }>;
        };
        return (
          roster.members.find((m) => m.enrollment_number === "LIT26CSE007")
            ?.started_at ?? null
        );
      });
      expect(originalStartedAt).not.toBeNull();

      await page.getByRole("button", { name: "Start new import" }).click();
      await page.getByRole("tab", { name: "Corrections & Exits" }).click();
      await page
        .locator("article")
        .filter({ hasText: "Placement Correction" })
        .getByRole("button", { name: /Select|Active/ })
        .click();
      await fillCustomCombobox(page, "imports-default-tier-division", "B");
      await page
        .getByLabel("Spreadsheet or CSV content")
        .fill("enrollment_number\nLIT26CSE007");
      await page.getByRole("button", { name: "Run preflight" }).click();
      await page.getByRole("button", { name: "Run import" }).click();
      await expect(
        page.getByText("Succeeded: 1", { exact: true }),
      ).toBeVisible();

      const correctedStartedAt = await page.evaluate(async () => {
        const grpRes = await fetch(
          "/api/v1/academic-groups?tier=college:LIT&tier=degree:B.Tech&tier=branch:CSE&tier=specialization:Core&tier=semester:S1&tier=division:B",
        );
        const grpData = (await grpRes.json()) as {
          items: Array<{ slug: string }>;
        };
        const slug = grpData.items[0]?.slug;
        const rosterRes = await fetch(`/api/v1/academic-groups/${slug}/roster`);
        const roster = (await rosterRes.json()) as {
          members: Array<{ enrollment_number: string; started_at: string }>;
        };
        return (
          roster.members.find((m) => m.enrollment_number === "LIT26CSE007")
            ?.started_at ?? null
        );
      });
      expect(correctedStartedAt).toBe(originalStartedAt);
    });

    await test.step("Flow 6, 7, 8: Combined Roster Export, Bulk Term Rollover, Graduation Exit", async () => {
      await page.goto("/groups");
      await selectComboboxOption(
        page,
        "tier-filter-college",
        "College options",
        /^LIT\b/,
      );
      await selectComboboxOption(
        page,
        "tier-filter-degree",
        "Degree options",
        /^B\.Tech\b/,
      );
      await selectComboboxOption(
        page,
        "tier-filter-branch",
        "Branch options",
        /^CSE\b/,
      );
      await selectComboboxOption(
        page,
        "tier-filter-specialization",
        "Specialization options",
        /^Core\b/,
      );
      await page.getByRole("button", { name: /All tiers \(\d+\)/ }).click();
      const allTiersFlow6 = page.getByRole("dialog", {
        name: /All tiers \(\d+\)/,
      });
      await expect(allTiersFlow6).toBeVisible();
      await selectComboboxOption(
        page,
        "all-tiers-filter-semester",
        "Semester options",
        /^S1\b/,
      );
      await allTiersFlow6.getByRole("button", { name: "Done" }).click();
      await expect(allTiersFlow6).toBeHidden();
      await page
        .getByRole("group", { name: "Lifecycle" })
        .getByRole("button", { name: "Open", exact: true })
        .click();

      await expect(page.getByText("7 groups", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Add all matching" }).click();

      const basket = page.getByRole("complementary", {
        name: "Selection basket",
      });

      // Flow 7: Combined Roster Export
      const [rosterDl] = await Promise.all([
        page.waitForEvent("download"),
        basket
          .getByRole("button", { name: "Export combined roster CSV" })
          .click(),
      ]);
      const combinedRosterCsv = await readDownloadText(rosterDl);
      expect(combinedRosterCsv.startsWith("\uFEFF")).toBe(true);
      const rosterHeader = combinedRosterCsv.split(/\r?\n/)[0] ?? "";
      expect(rosterHeader).toContain("enrollment_number,email,name");
      expect(rosterHeader).toContain(
        "effective_at,effective_from,effective_to",
      );
      expect(combinedRosterCsv).toContain("LIT26CSE001");
      expect(combinedRosterCsv).toContain("LIT26CSE007");

      // Flow 6: Bulk Term Rollover (1 modal submission, 0 CSVs)
      await basket.getByRole("button", { name: "Promote cohorts" }).click();
      const gateModal = page.getByRole("dialog");
      await expect(gateModal).toBeVisible();
      await expect(gateModal.locator("#term-map-S1")).toHaveValue("S2");
      await gateModal
        .locator("#bulk-effective-at")
        .fill(futureLocalDateTime(2));

      // Lazy expand cohort A roster and exclude Diya Nair
      await gateModal
        .getByRole("button", { name: "Expand roster" })
        .first()
        .click();
      await gateModal.getByLabel(/Exclude Diya Nair/).check();
      await expect(gateModal.getByText("Excluded students (1)")).toBeVisible();

      await gateModal
        .getByLabel("Close source cohorts after promotion")
        .check();
      await gateModal
        .getByLabel(/Confirm auto-creating 7 missing target groups/i)
        .check();
      await gateModal
        .getByRole("button", { name: "Promote 7 cohorts" })
        .click();

      await expect(
        gateModal.getByText(/Promotion complete:.*1 excluded · 0 failed · 7/),
      ).toBeVisible();
      await gateModal
        .getByRole("button", { name: "Stage new target cohorts in basket" })
        .click();
      await expect(gateModal).toBeHidden();

      // Verify zero duplicate active placements after rollover
      const duplicateCount = await page.evaluate(async () => {
        const res = await fetch("/api/v1/academic-groups?lifecycle=OPEN");
        const data = (await res.json()) as {
          items: Array<{ tiers?: Record<string, string | null> }>;
        };
        return data.items.filter((g) => g.tiers?.semester === "S2").length;
      });
      expect(duplicateCount).toBe(7);

      // Flow 8: Graduation Exit via Conclude cohorts modal (1 submission) + STUDENT_CONCLUDE CSV
      await basket.getByRole("button", { name: "Conclude cohorts" }).click();
      await expect(gateModal).toBeVisible();
      await gateModal
        .locator("#bulk-effective-at")
        .fill(futureLocalDateTime(4));
      await gateModal
        .getByRole("button", { name: "Expand roster" })
        .first()
        .click();
      await gateModal.getByLabel(/Exclude Aarav Mehta/).check();
      await gateModal
        .getByRole("button", { name: "Conclude 7 cohorts" })
        .click();
      await expect(
        gateModal.getByText(/Conclusion complete:.*1 excluded · 0 failed/),
      ).toBeVisible();
      await gateModal.getByRole("button", { name: "Done" }).click();
      await expect(gateModal).toBeHidden();

      // Also conclude Aarav Mehta via STUDENT_CONCLUDE CSV
      await page.goto("/imports");
      await page.getByRole("tab", { name: "Corrections & Exits" }).click();
      await page
        .locator("article")
        .filter({ hasText: "Student Conclude" })
        .getByRole("button", { name: /Select|Active/ })
        .click();
      await page
        .locator("#batch-default-effective-at")
        .fill(futureLocalDateTime(6));
      await page
        .getByLabel("Spreadsheet or CSV content")
        .fill("enrollment_number\nLIT26CSE001");
      await page.getByRole("button", { name: "Run preflight" }).click();
      await expect(page.getByText("Valid: 1", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Run import" }).click();
      await expect(
        page.getByText("Succeeded: 1", { exact: true }),
      ).toBeVisible();
    });

    await test.step("Flow 9 & 10: Curriculum Mapping (1 modal + Inline exact NULL) & Dual-Role TA", async () => {
      // Create 4 subjects on /subjects UI
      await page.goto("/subjects");
      for (const [code, title] of [
        ["CS101", "Algorithms"],
        ["CS102", "Operating Systems"],
        ["CS103", "Databases"],
        ["CS999", "Research Seminar"],
      ]) {
        await page.getByRole("button", { name: "Create subject" }).click();
        const dlg = page.getByRole("dialog", { name: "Create subject" });
        await dlg.locator("#subject-code").fill(code);
        await dlg.locator("#subject-title").fill(title);
        await dlg.getByRole("button", { name: "Save subject" }).click();
        await expect(dlg).toBeHidden();
      }

      // Flow 9 part 1: Map 3 subjects onto Basket S2 cohorts in 1 modal submission
      await page.goto("/groups");
      const basket = page.getByRole("complementary", {
        name: "Selection basket",
      });
      await basket.getByRole("button", { name: "Map subjects" }).click();
      const gateModal = page.getByRole("dialog");
      await expect(gateModal).toBeVisible();
      await gateModal.getByLabel(/CS101 — Algorithms/).check();
      await gateModal.getByLabel(/CS102 — Operating Systems/).check();
      await gateModal.getByLabel(/CS103 — Databases/).check();
      await gateModal
        .getByRole("button", { name: /Map 3 subjects to 7 groups/ })
        .click();
      await expect(gateModal).toBeHidden();

      // Flow 9 part 2: Inline Curriculum CSV (division="" -> exact IS NULL, zero wildcards)
      await page.goto("/imports");
      await page.getByRole("tab", { name: "Term Operations" }).click();
      await page
        .locator("article")
        .filter({ hasText: "Subject Context Assignment" })
        .getByRole("button", { name: /Select|Active/ })
        .click();
      await page.getByLabel("Inline Curriculum Columns").check();
      await page
        .getByLabel("Spreadsheet or CSV content")
        .fill(
          [
            "subject_code,subject_name,college,degree,branch,specialization,batch,semester,division",
            "CS999,Research Seminar,LIT,B.Tech,CSE,,2026-2030,S1,",
          ].join("\n"),
        );
      await page.getByRole("button", { name: "Run preflight" }).click();
      await expect(page.getByText("Valid: 1", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Run import" }).click();
      await expect(
        page.getByText("Succeeded: 1", { exact: true }),
      ).toBeVisible();

      const cs999GroupCount = await page.evaluate(async () => {
        const res = await fetch("/api/v1/subjects?include_group_ids=true");
        const data = (await res.json()) as {
          items: Array<{
            subject_code: string;
            academic_group_ids?: string[];
          }>;
        };
        const sub = data.items.find((s) => s.subject_code === "CS999");
        return sub?.academic_group_ids?.length ?? -1;
      });
      expect(cs999GroupCount).toBe(1);

      // Flow 10: EMPLOYEE_ONBOARDING attaching GUEST_INSTRUCTOR to existing STUDENT Aarav Mehta
      await page.getByRole("tab", { name: "Day-0 Setup" }).click();
      await page
        .locator("article")
        .filter({ hasText: "Employee Onboarding" })
        .getByRole("button", { name: /Select|Active/ })
        .click();
      await page
        .getByLabel("Spreadsheet or CSV content")
        .fill(
          [
            "name,email,role,employee_id",
            "Aarav Mehta,aarav.mehta@lit.edu,GUEST_INSTRUCTOR,TA-2026-001",
          ].join("\n"),
        );
      await page.getByRole("button", { name: "Run preflight" }).click();
      await expect(page.getByText("Valid: 1", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Run import" }).click();
      await expect(
        page.getByText("Succeeded: 1", { exact: true }),
      ).toBeVisible();

      const taRoles = await page.evaluate(async () => {
        const res = await fetch(
          "/api/v1/people?status=ACTIVE&role=GUEST_INSTRUCTOR",
        );
        const data = (await res.json()) as {
          items: Array<{
            email: string;
            roles: string[];
            enrollment_number?: string | null;
          }>;
        };
        return data.items.find((p) => p.email === "aarav.mehta@lit.edu");
      });
      expect(taRoles?.roles).toContain("STUDENT");
      expect(taRoles?.roles).toContain("GUEST_INSTRUCTOR");
      expect(taRoles?.enrollment_number).toBe("LIT26CSE001");

      // Assign TA to staged S2 cohorts via SummaryGateModal
      await page.goto("/groups");
      await basket
        .getByRole("button", { name: "Assign guest instructors" })
        .click();
      await expect(gateModal).toBeVisible();
      await gateModal.getByLabel(/Aarav Mehta/).check();
      await gateModal
        .getByRole("button", { name: /Assign to 7 groups/ })
        .click();
      await expect(gateModal).toBeHidden();

      // Navigate to a staged S2 GroupDetailPage (/groups/{slug}) and verify Roster, Instructors & ?role=GUEST_INSTRUCTOR picker
      await page.getByLabel("Search groups").fill("S2");
      const s2GroupLink = page
        .locator('main a[href^="/groups/"]')
        .filter({ hasText: "/ S2 /" })
        .first();
      await expect(s2GroupLink).toBeVisible();
      await s2GroupLink.click();
      await expect(page).toHaveURL(/\/groups\/.+/);
      await page.getByRole("tab", { name: /^Roster/ }).click();
      await expect(
        page.getByRole("button", { name: "Export active roster CSV" }),
      ).toBeVisible();
      await expect(
        page.getByRole("button", { name: "Promote this cohort" }),
      ).toBeVisible();

      const guestInstructorReq = page.waitForResponse(
        (res) =>
          res.url().includes("/api/v1/people") &&
          res.url().includes("role=GUEST_INSTRUCTOR") &&
          res.request().method() === "GET",
      );
      await page.getByRole("tab", { name: /^Instructors/ }).click();
      await expect(page.getByText("Aarav Mehta")).toBeVisible();
      await page
        .getByRole("button", { name: "Assign guest instructor" })
        .click();
      await guestInstructorReq;
      const assignDialog = page.getByRole("dialog", {
        name: "Assign guest instructor",
      });
      await expect(assignDialog).toBeVisible();
      await assignDialog.getByRole("button", { name: "Cancel" }).click();
      await expect(assignDialog).toBeHidden();
    });

    await test.step("Flow 11 & Mobile 375px + WCAG 2.1 AA: AI & ML Search, Basket 340px, Combined Session, Role-Adaptive Collapse, Mobile <= 320px", async () => {
      await page.goto("/groups");
      const basket = page.getByRole("complementary", {
        name: "Selection basket",
      });
      await basket.getByRole("button", { name: "Clear basket" }).click();

      // Search "AI & ML" with & encoding
      await page.getByLabel("Search groups").fill("AI & ML");
      await expect(page.getByText("12 groups", { exact: true })).toBeVisible();

      // Stage first AI & ML cohort and inspect Basket at 340px width
      await page.locator('tbody input[type="checkbox"]').first().click();
      const basketBox = await basket.boundingBox();
      expect(basketBox).not.toBeNull();
      expect(Math.round(basketBox?.width ?? 0)).toBe(340);
      await expect(basket.getByText("S1 / A", { exact: true })).toBeVisible();
      await expect(
        basket.getByText("2026-2030", { exact: true }),
      ).toBeVisible();

      // Desktop 1440px WCAG 2.1 AA check on /groups
      const groupsDesktopAxe = await new AxeBuilder({ page })
        .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
        .analyze();
      expect(groupsDesktopAxe.violations).toEqual([]);

      // Grant MANAGEMENT, FACULTY, STUDENT roles to E2E Admin and place in 1 OPEN S2 cohort
      await page.goto("/manage/people");
      const adminRow = page
        .locator("tbody tr")
        .filter({ hasText: ADMIN_EMAIL });
      for (const roleToAdd of [
        { role: "MANAGEMENT", fieldId: null, value: null },
        {
          role: "FACULTY",
          fieldId: "#grant-role-employee-id",
          value: "EMP-ADM-01",
        },
        {
          role: "STUDENT",
          fieldId: "#grant-role-enrollment",
          value: "ENR-ADM-01",
        },
      ]) {
        await adminRow.getByRole("button", { name: "Add role" }).click();
        const roleDlg = page.getByRole("dialog", { name: /Add role/i });
        await roleDlg.getByLabel("Role").selectOption(roleToAdd.role);
        if (roleToAdd.fieldId && roleToAdd.value) {
          await roleDlg.locator(roleToAdd.fieldId).fill(roleToAdd.value);
        }
        await roleDlg.getByRole("button", { name: "Grant role" }).click();
        await expect(roleDlg).toBeHidden();
      }

      // Place E2E Admin (as STUDENT) into 1 OPEN S2 cohort
      const placementStatus = await page.evaluate(async () => {
        const csrfMatch = document.cookie.match(/elearning_csrf=([^;]+)/);
        const csrf = csrfMatch ? decodeURIComponent(csrfMatch[1]) : "";
        const meRes = await fetch("/api/v1/persons/me");
        const me = (await meRes.json()) as { id: string };
        const grpRes = await fetch(
          "/api/v1/academic-groups?tier=college:LIT&tier=degree:B.Tech&tier=branch:CSE&tier=specialization:Core&tier=semester:S2&tier=division:A",
        );
        const grps = (await grpRes.json()) as { items: Array<{ id: string }> };
        const placeRes = await fetch("/api/v1/academic-groups/placements", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-CSRF-Token": csrf,
          },
          body: JSON.stringify({
            student_id: me.id,
            academic_group_id: grps.items[0].id,
            started_at: new Date().toISOString(),
          }),
        });
        return placeRes.status;
      });
      expect(placementStatus).toBe(201);

      await page.reload();

      // MANAGEMENT: combobox grid NEVER collapses
      await switchRole(page, "MANAGEMENT");
      await page.goto("/groups");
      await expect(page.locator("#tier-filter-college")).toBeVisible();

      // FACULTY: StartSessionDialog embeds compact PrefixFilterBar and starts combined session
      await switchRole(page, "FACULTY");
      await page.goto("/sessions");
      await page.getByRole("button", { name: "Start session" }).click();
      const sessionDlg = page.getByRole("dialog", { name: "Start session" });
      await expect(sessionDlg).toBeVisible();
      await expect(sessionDlg.locator("#tier-filter-college")).toBeVisible();
      await expect(sessionDlg.locator("#groups-search")).toHaveCount(0);

      await sessionDlg
        .locator("#start-session-title")
        .fill("Combined Algorithms Lecture");
      await sessionDlg
        .getByRole("button", { name: /All tiers \(\d+\)/ })
        .click();
      const sessionAllTiers = sessionDlg.getByRole("dialog", {
        name: /All tiers \(\d+\)/,
      });
      await expect(sessionAllTiers).toBeVisible();
      await selectComboboxOption(
        page,
        "all-tiers-filter-semester",
        "Semester options",
        /^S2\b/,
      );
      await sessionAllTiers.getByRole("button", { name: "Done" }).click();
      await expect(sessionAllTiers).toBeHidden();
      await selectComboboxOption(
        page,
        "start-session-group-picker",
        "Participating OPEN academic groups options",
        /S2 \/ A/,
      );
      await selectComboboxOption(
        page,
        "start-session-group-picker",
        "Participating OPEN academic groups options",
        /S2 \/ B/,
      );
      await selectComboboxOption(
        page,
        "start-session-subject",
        "Subject options",
        /CS101/,
      );
      await sessionDlg.getByRole("button", { name: "Start session" }).click();
      await expect(page).toHaveURL(/\/sessions\/.+/);

      // STUDENT with 1 (<= 8) cohort: combobox grid auto-collapses
      await switchRole(page, "STUDENT");
      await page.goto("/groups");
      await expect(page.getByText("1 group", { exact: true })).toBeVisible();
      await expect(page.locator('[id^="tier-filter-"]')).toHaveCount(0);
      await expect(page.getByLabel("Search groups")).toBeVisible();

      // Switch back to ADMIN and verify 375x812 mobile /groups layout + WCAG 2.1 AA
      await switchRole(page, "ADMIN");
      await page.setViewportSize({ width: 375, height: 812 });
      await page.goto("/groups");
      await expect(
        page.getByRole("heading", { name: "Academic groups" }),
      ).toBeVisible();

      const mobileFilterToggle = page.getByRole("button", {
        name: /Filters \(\d+\)/,
      });
      await expect(mobileFilterToggle).toBeVisible();
      await expect(mobileFilterToggle).toHaveAttribute(
        "aria-expanded",
        "false",
      );

      const firstRowTop = await page
        .locator("tbody tr")
        .first()
        .evaluate((el) => el.getBoundingClientRect().top);
      expect(firstRowTop).toBeLessThanOrEqual(320);

      // Mobile sticky Selection Basket bar must sit cleanly above Mobile quick navigation
      const openBasketBtn = page.getByRole("button", { name: "Open basket" });
      await expect(openBasketBtn).toBeVisible();
      const [mobileBasketBox, mobileNavBox] = await Promise.all([
        openBasketBtn.boundingBox(),
        page
          .getByRole("navigation", { name: "Mobile quick navigation" })
          .boundingBox(),
      ]);
      expect(mobileBasketBox).not.toBeNull();
      expect(mobileNavBox).not.toBeNull();
      expect(
        (mobileBasketBox?.y ?? 0) + (mobileBasketBox?.height ?? 0),
      ).toBeLessThanOrEqual((mobileNavBox?.y ?? 0) + 1);

      const mobileOverflow = await page.evaluate(
        () => document.documentElement.scrollWidth - window.innerWidth,
      );
      expect(mobileOverflow).toBeLessThanOrEqual(2);

      const groupsMobileAxe = await new AxeBuilder({ page })
        .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
        .analyze();
      expect(groupsMobileAxe.violations).toEqual([]);
    });
  });
});
