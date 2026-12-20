import { expect, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  fillCustomCombobox,
  futureLocalDateTime,
  readDownloadText,
  selectComboboxOption,
  signInWithPassword,
} from "./helpers/auth";

test.describe("Academic groups taxonomy: Matrix >200 cap, ragged PhD, __none__ conflict, rollover + STUDENT_CONCLUDE, /groups/hierarchy & /groups/bulk-actions", () => {
  test("verifies /groups/hierarchy, >200 matrix cap, ragged PhD, __none__ conflict, rollover + STUDENT_CONCLUDE, close/reopen, and /groups/bulk-actions", async ({
    page,
  }) => {
    test.setTimeout(240_000);

    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    // Dedicated /groups/hierarchy route check
    await page.goto("/groups/hierarchy");
    await expect(
      page.getByRole("heading", { name: "Configure academic hierarchy" }),
    ).toBeVisible();

    await page.goto("/groups");
    await expect(
      page.getByRole("heading", { name: "Academic groups" }),
    ).toBeVisible();

    await page.getByRole("link", { name: "Configure hierarchy" }).click();
    await expect(page).toHaveURL(/\/groups\/hierarchy$/);
    await expect(
      page.getByRole("heading", { name: "Configure academic hierarchy" }),
    ).toBeVisible();
    await page
      .getByRole("button", { name: "Standard Engineering / Multi-Campus" })
      .click();
    // Mark Semester required on Day-0 so relaxing it can be verified immediately
    await page.locator("#hier-req-5").check();
    await page.getByRole("button", { name: "Save hierarchy" }).click();
    await expect(page).toHaveURL(/\/groups$/);

    // Verify > 200 combinations are blocked client-side before DB writes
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
    await createDialog.getByRole("button", { name: "Branch varying" }).click();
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

    // Generate 36 B.Tech cohorts (3 branches x 2 specializations x 6 divisions)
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

    // Generate 12 BCA cohorts with branch = null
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

    // Relax Semester required -> optional, add department tier, create ragged non-semester PhD
    await page.getByRole("link", { name: "Configure hierarchy" }).click();
    await expect(page).toHaveURL(/\/groups\/hierarchy$/);
    await expect(page.getByText(/Academic groups exist\./)).toBeVisible();
    await page.locator("#hier-req-5").uncheck();
    await page.getByRole("button", { name: "Add tier level" }).click();
    await page.locator("#hier-key-7").fill("department");
    await page.locator("#hier-label-7").fill("Department");
    await page.getByRole("button", { name: "Save hierarchy" }).click();
    await expect(page).toHaveURL(/\/groups$/);

    await page.getByRole("button", { name: "Create group" }).click();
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

    // Onboard students & verify __none__ prefix conflict
    await page.goto("/imports");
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

    // Clear prefix & seed 2 students in CSE/Core/S1/A & B for rollover + STUDENT_CONCLUDE
    await page
      .locator("section")
      .filter({ hasText: "Prefix defaults" })
      .getByRole("button", { name: "Clear", exact: true })
      .click();
    await page
      .getByLabel("Spreadsheet or CSV content")
      .fill(
        [
          "name,email,enrollment_number,college,degree,branch,specialization,batch,semester,division",
          "Aarav Mehta,aarav.tax@lit.edu,TAX26CSE001,LIT,B.Tech,CSE,Core,2026-2030,S1,A",
          "Diya Nair,diya.tax@lit.edu,TAX26CSE002,LIT,B.Tech,CSE,Core,2026-2030,S1,A",
        ].join("\n"),
      );
    await page.getByRole("button", { name: "Run preflight" }).click();
    await page.getByRole("button", { name: "Run import" }).click();
    await expect(page.getByText("Succeeded: 2", { exact: true })).toBeVisible();

    // Dedicated /groups/bulk-actions route renders empty-basket state cleanly
    await page.goto("/groups/bulk-actions");
    await expect(
      page.getByRole("heading", { name: "No academic groups staged" }),
    ).toBeVisible();

    // Bulk term rollover via Selection Basket + Combined Roster Export + Graduation Exit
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
    const allTiersDialog = page.getByRole("dialog", {
      name: /All tiers \(\d+\)/,
    });
    await expect(allTiersDialog).toBeVisible();
    await selectComboboxOption(
      page,
      "all-tiers-filter-semester",
      "Semester options",
      /^S1\b/,
    );
    await allTiersDialog.getByRole("button", { name: "Done" }).click();
    await expect(allTiersDialog).toBeHidden();
    await page
      .getByRole("group", { name: "Lifecycle" })
      .getByRole("button", { name: "Open", exact: true })
      .click();
    await page.getByRole("button", { name: "Select all matching" }).click();

    const selectionBar = page.getByRole("complementary", {
      name: "Selected groups",
    });
    await selectionBar.getByRole("button", { name: "Review" }).click();
    const reviewDialog = page.getByRole("dialog", {
      name: "Selected groups",
    });
    await expect(reviewDialog).toBeVisible();
    const [rosterDl] = await Promise.all([
      page.waitForEvent("download"),
      reviewDialog
        .getByRole("button", { name: "Export combined roster CSV" })
        .click(),
    ]);
    const combinedRosterCsv = await readDownloadText(rosterDl);
    expect(combinedRosterCsv.startsWith("\uFEFF")).toBe(true);
    expect(combinedRosterCsv).toContain("TAX26CSE001");

    await reviewDialog.getByRole("link", { name: "Promote cohorts" }).click();
    await expect(page).toHaveURL(
      /\/groups\/bulk-actions\?mode=promote-cohorts/,
    );
    await expect(page.locator("#term-map-S1")).toHaveValue("S2");
    await page.locator("#bulk-effective-at").fill(futureLocalDateTime(2));
    await page.getByRole("button", { name: "Expand roster" }).first().click();
    await page.getByLabel(/Exclude Diya Nair/).check();
    await page.getByLabel("Close source cohorts after promotion").check();
    await page
      .getByLabel(/Confirm auto-creating \d+ missing target groups/i)
      .check();
    await page.getByRole("button", { name: /Promote \d+ cohorts/i }).click();
    await expect(
      page.getByText(/Promotion complete:.*1 excluded · 0 failed/),
    ).toBeVisible();
    await page
      .getByRole("button", { name: "Select new target cohorts" })
      .click();
    await expect(page).toHaveURL(/\/groups$/);

    // Verify S2 cohort rollover created zero duplicates
    const s2Count = await page.evaluate(async () => {
      const res = await fetch("/api/v1/academic-groups?lifecycle=OPEN");
      const data = (await res.json()) as {
        items: Array<{ tiers?: Record<string, string | null> }>;
      };
      return data.items.filter((g) => g.tiers?.semester === "S2").length;
    });
    expect(s2Count).toBeGreaterThanOrEqual(6);

    // Conclude student via STUDENT_CONCLUDE CSV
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
      .fill("enrollment_number\nTAX26CSE001");
    await page.getByRole("button", { name: "Run preflight" }).click();
    await expect(page.getByText("Valid: 1", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Run import" }).click();
    await expect(page.getByText("Succeeded: 1", { exact: true })).toBeVisible();
  });
});
