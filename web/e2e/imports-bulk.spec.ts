import { expect, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  ensureHierarchyConfigured,
  fillCustomCombobox,
  readDownloadText,
  signInWithPassword,
} from "./helpers/auth";
import { buildStoreXlsx, toUploadBuffer } from "./helpers/fixtures";

test.describe("Bulk imports: multi-sheet XLSX picker and error CSV round-trip", () => {
  test("downloads XLSX template, picks sheet from multi-sheet workbook, imports, and round-trips error CSV with phone formula-injection preservation", async ({
    page,
  }) => {
    test.setTimeout(180_000);
    const suffix = Date.now().toString(36);
    const cohortBatch = `IMP-${suffix}`;
    const aliceEmail = `alice.imp.${suffix}@lit.edu`;
    const bobEmail = `bob.imp.${suffix}@lit.edu`;
    const validPhoneEmail = `vikram.imp.${suffix}@lit.edu`;
    const fixedEmail = `neha.imp.${suffix}@lit.edu`;

    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await ensureHierarchyConfigured(page);

    // Ensure target cohort exists for onboarding imports
    await page.goto("/groups");
    await page.getByRole("button", { name: "Create group" }).click();
    const createGroupDialog = page.getByRole("dialog", {
      name: "Create academic group",
    });
    await expect(createGroupDialog).toBeVisible();
    const cohortCollege = `LIT-${suffix}`;
    const cohortDegree = `BTech-${suffix}`;
    const tierInputs = createGroupDialog.locator('[role="combobox"]');
    const tierCount = await tierInputs.count();
    for (let i = 0; i < tierCount; i++) {
      const id = (await tierInputs.nth(i).getAttribute("id")) ?? "";
      if (!id) continue;
      if (id.includes("college")) {
        await fillCustomCombobox(page, id, cohortCollege);
      } else if (id.includes("degree")) {
        await fillCustomCombobox(page, id, cohortDegree);
      } else if (id.includes("batch")) {
        await fillCustomCombobox(page, id, cohortBatch);
      }
    }
    await createGroupDialog.getByRole("button", { name: "Save group" }).click();
    await expect(createGroupDialog).toBeHidden();

    // XLSX template download & multi-sheet workbook sheet picker
    await page.goto("/imports");
    await expect(
      page.getByRole("heading", { name: "Bulk imports" }),
    ).toBeVisible();

    const formatGroup = page.getByRole("group", {
      name: "Template download format",
    });
    await formatGroup
      .getByRole("button", { name: "XLSX", exact: true })
      .click();
    const studentCard = page
      .locator("article")
      .filter({ hasText: "Student Onboarding" });
    await studentCard.getByRole("button", { name: /Select|Active/ }).click();
    const [xlsxTemplateDl] = await Promise.all([
      page.waitForEvent("download"),
      studentCard
        .getByRole("button", { name: "Download XLSX template" })
        .click(),
    ]);
    expect(xlsxTemplateDl.suggestedFilename()).toMatch(/\.xlsx$/);

    const xlsxBytes = buildStoreXlsx([
      {
        name: "Roster",
        rows: [
          ["name", "email", "enrollment_number", "college", "degree", "batch"],
          [
            "Alice Workbook",
            aliceEmail,
            `IMP26A${suffix}`,
            cohortCollege,
            cohortDegree,
            cohortBatch,
          ],
          [
            "Bob Workbook",
            bobEmail,
            `IMP26B${suffix}`,
            cohortCollege,
            cohortDegree,
            cohortBatch,
          ],
        ],
      },
      {
        name: "Notes",
        rows: [["note"], ["ignored secondary sheet"]],
      },
    ]);

    await page.locator("#csv-file-input").setInputFiles({
      name: `roster-${suffix}.xlsx`,
      mimeType:
        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      buffer: toUploadBuffer(xlsxBytes),
    });

    const sheetDialog = page.getByRole("dialog", {
      name: "Select worksheet to import",
    });
    await expect(sheetDialog).toBeVisible();
    await sheetDialog.getByLabel("Roster").check();
    await sheetDialog.getByRole("button", { name: "Import sheet" }).click();
    await expect(sheetDialog).toBeHidden();

    await expect(
      page.getByRole("region", { name: "Uploaded file sample preview" }),
    ).toContainText(aliceEmail);
    await page.getByRole("button", { name: "Run preflight" }).click();
    await expect(page.getByText("Valid: 2", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Run import" }).click();
    await expect(page.getByText("Succeeded: 2", { exact: true })).toBeVisible();

    // Error CSV round-trip: download failed row with escaped '+91-9876543210, fix email, re-import
    await page.getByRole("button", { name: "Start new import" }).click();
    await page
      .getByLabel("Spreadsheet or CSV content")
      .fill(
        [
          "name,email,enrollment_number,college,degree,batch,phone",
          `Vikram Joshi,${validPhoneEmail},IMP26C${suffix},${cohortCollege},${cohortDegree},${cohortBatch},+91-9876543210`,
          `Neha Gupta,bad-email,IMP26D${suffix},${cohortCollege},${cohortDegree},${cohortBatch},+91-9876543210`,
        ].join("\n"),
      );
    await page.getByRole("button", { name: "Run preflight" }).click();
    await page.getByRole("button", { name: "Run import" }).click();
    await expect(page.getByText("Succeeded: 1", { exact: true })).toBeVisible();
    await expect(page.getByText("Failed: 1", { exact: true })).toBeVisible();

    const [errorDl] = await Promise.all([
      page.waitForEvent("download"),
      page.getByRole("button", { name: "Download error CSV" }).click(),
    ]);
    const rawErrorCsv = await readDownloadText(errorDl);
    expect(rawErrorCsv).toContain("'+91-9876543210");
    expect(rawErrorCsv).toContain("error_code");
    expect(rawErrorCsv).toContain("error_message");

    const fixedErrorCsv = rawErrorCsv.replace("bad-email", fixedEmail);
    await page.getByRole("button", { name: "Start new import" }).click();
    await page.getByLabel("Spreadsheet or CSV content").fill(fixedErrorCsv);
    await page.getByRole("button", { name: "Run preflight" }).click();
    await expect(
      page.getByText(/Ignored columns:.*error_code.*error_message/),
    ).toBeVisible();
    await expect(page.getByText("Valid: 1", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Run import" }).click();
    await expect(page.getByText("Succeeded: 1", { exact: true })).toBeVisible();

    const nehaPhone = await page.evaluate(async (email) => {
      const res = await fetch(`/api/v1/people?q=${encodeURIComponent(email)}`);
      const data = (await res.json()) as {
        items: Array<{ phone?: string | null }>;
      };
      return data.items[0]?.phone ?? null;
    }, fixedEmail);
    expect(nehaPhone).toBe("+91-9876543210");
  });
});
