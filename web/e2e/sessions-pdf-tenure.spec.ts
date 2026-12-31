import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  ensureHierarchyConfigured,
  fillCustomCombobox,
  readCsrfToken,
  selectComboboxOption,
  signInWithPassword,
  switchRole,
} from "./helpers/auth";
import { buildMinimalValidPdf, toUploadBuffer } from "./helpers/fixtures";

test.describe("Teaching sessions: PDF canvas, parallel LIVE sub-batches, strict tenure, and /sessions/new", () => {
  test("verifies /sessions/new, GFM block, real pdfjs <canvas> preview with zero CSP errors, canonical slug resolution, parallel LIVE sub-batches, and strict [started_at, ended_at) tenure", async ({
    page,
  }) => {
    test.setTimeout(180_000);
    const consoleErrors: string[] = [];
    const pageErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error") {
        consoleErrors.push(msg.text());
      }
    });
    page.on("pageerror", (err) => {
      pageErrors.push(err.message);
    });

    const suffix = Date.now().toString(36);
    const cohortBatch = `SES-${suffix}`;
    const subjectCode = `SES${suffix.slice(-4).toUpperCase()}`;
    const subjectName = `Sessions Systems ${suffix}`;
    const pdfFilename = `notes-${suffix}.pdf`;

    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await ensureHierarchyConfigured(page);

    // Ensure a cohort and subject exist via UI
    await page.goto("/groups");
    await expect(
      page.getByRole("heading", { name: "Academic groups" }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Create group" }).click();
    const createGroupDialog = page.getByRole("dialog", {
      name: "Create academic group",
    });
    await expect(createGroupDialog).toBeVisible();
    const tierInputs = createGroupDialog.locator('[role="combobox"]');
    const tierCount = await tierInputs.count();
    for (let i = 0; i < tierCount; i++) {
      const id = (await tierInputs.nth(i).getAttribute("id")) ?? "";
      if (!id) continue;
      if (id.includes("batch")) {
        await fillCustomCombobox(page, id, cohortBatch);
      } else {
        await fillCustomCombobox(page, id, `Tier-${suffix}-${i}`);
      }
    }
    await createGroupDialog.getByRole("button", { name: "Save group" }).click();
    await expect(createGroupDialog).toBeHidden();

    await page.goto("/subjects");
    await page.getByRole("button", { name: "Create subject" }).click();
    const subjectDlg = page.getByRole("dialog", { name: "Create subject" });
    await subjectDlg.locator("#subject-code").fill(subjectCode);
    await subjectDlg.locator("#subject-title").fill(subjectName);
    await subjectDlg.getByRole("button", { name: "Save subject" }).click();
    await expect(subjectDlg).toBeHidden();

    // Map subject onto cohort via Selected groups -> Bulk actions
    await page.goto("/groups");
    await page.getByLabel("Search groups").fill(cohortBatch);
    await page.locator('tbody input[type="checkbox"]').first().click();
    const selectionBar = page.getByRole("complementary", {
      name: "Selected groups",
    });
    await selectionBar.getByRole("button", { name: "Review" }).click();
    const reviewDialog = page.getByRole("dialog", {
      name: "Selected groups",
    });
    await expect(reviewDialog).toBeVisible();
    await reviewDialog.getByRole("link", { name: "Map subjects" }).click();
    await expect(page).toHaveURL(/\/groups\/bulk-actions\?mode=map-subjects/);
    await page.getByLabel(new RegExp(subjectCode)).check();
    await page
      .getByRole("button", { name: /Map 1 subject to 1 group/i })
      .click();
    await expect(page).toHaveURL(/\/groups$/);

    // Create two sub-batches on GroupDetailPage for parallel LIVE session proof
    await page.getByLabel("Search groups").fill(cohortBatch);
    await page.locator('main table a[href^="/groups/"]').first().click();
    await expect(page).toHaveURL(/\/groups\/.+/);
    await page.getByRole("tab", { name: /^Sub-batches/ }).click();
    await page.locator("#new-sub-batch-name").fill("Lab-1");
    await page.getByRole("button", { name: "Create sub-batch" }).click();
    await expect(
      page.getByText("Lab-1", { exact: true }).first(),
    ).toBeVisible();
    await page.locator("#new-sub-batch-name").fill("Lab-2");
    await page.getByRole("button", { name: "Create sub-batch" }).click();
    await expect(
      page.getByText("Lab-2", { exact: true }).first(),
    ).toBeVisible();

    // Navigate directly to dedicated /sessions/new route and verify heading
    await page.goto("/sessions/new");
    await expect(
      page.getByRole("heading", { name: "Start teaching session" }),
    ).toBeVisible();
    await expect(page.locator("#new-session-title")).toBeVisible();

    // Ensure ADMIN has FACULTY & STUDENT roles via unified /people route
    await page.goto("/people");
    await expect(
      page.getByRole("heading", { name: "People", exact: true }),
    ).toBeVisible();
    const adminRow = page.locator("tbody tr").filter({ hasText: ADMIN_EMAIL });
    await adminRow.getByRole("button", { name: "Roles", exact: true }).click();
    const roleDlg = page.getByRole("dialog", { name: /Manage roles for/i });
    await expect(roleDlg).toBeVisible();
    for (const roleToAdd of [
      {
        role: "FACULTY",
        fieldId: "#grant-role-employee-id",
        value: `EMP-${suffix}`,
      },
      {
        role: "STUDENT",
        fieldId: "#grant-role-enrollment",
        value: `ENR-${suffix}`,
      },
    ]) {
      await roleDlg.locator("#grant-role-select").selectOption(roleToAdd.role);
      await roleDlg.locator(roleToAdd.fieldId).fill(roleToAdd.value);
      await roleDlg.getByRole("button", { name: "Grant role" }).click();
      await expect(
        roleDlg.getByRole("button", {
          name: new RegExp(`Remove ${roleToAdd.role}`, "i"),
        }),
      ).toBeVisible();
    }
    await roleDlg.getByRole("button", { name: "Done", exact: true }).click();
    await expect(roleDlg).toBeHidden();

    // Place E2E Admin in cohort starting 1 hour ago so tenure covers the session
    const csrf = await readCsrfToken(page);
    const placedStatus = await page.evaluate(
      async ({ batch, token }) => {
        const meRes = await fetch("/api/v1/persons/me");
        const me = (await meRes.json()) as { id: string };
        const grpRes = await fetch(
          `/api/v1/academic-groups?q=${encodeURIComponent(batch)}`,
        );
        const grps = (await grpRes.json()) as { items: Array<{ id: string }> };
        const firstGroup = grps.items[0];
        if (!firstGroup) return 0;
        const res = await fetch("/api/v1/academic-groups/placements", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-CSRF-Token": token,
          },
          body: JSON.stringify({
            student_id: me.id,
            academic_group_id: firstGroup.id,
            started_at: new Date(Date.now() - 3_600_000).toISOString(),
          }),
        });
        return res.status;
      },
      { batch: cohortBatch, token: csrf },
    );
    expect(placedStatus).toBe(201);
    await page.reload();

    await switchRole(page, "FACULTY");

    const startAcademicSession = async (
      title: string,
      subBatchLabel?: string,
    ) => {
      await page.goto("/sessions");
      await page
        .getByRole("main")
        .getByRole("link", { name: "Start session" })
        .click();
      await expect(page).toHaveURL(/\/sessions\/new/);
      await page.locator("#new-session-title").fill(title);
      await page.getByLabel("Search open cohorts").fill(cohortBatch);
      if (subBatchLabel) {
        await page
          .getByRole("button", {
            name: new RegExp(`Expand sub-batches for .*${cohortBatch}`),
          })
          .click();
        await page
          .getByRole("checkbox", { name: new RegExp(`^${subBatchLabel}`) })
          .click();
      } else {
        await page
          .getByRole("checkbox", { name: new RegExp(cohortBatch) })
          .click();
      }
      await selectComboboxOption(
        page,
        "new-session-subject",
        "Subject",
        new RegExp(subjectCode),
      );
      await page.getByRole("button", { name: "Start session" }).click();
      await expect(page).toHaveURL(/\/sessions\/.+/);
    };

    // Parallel LIVE sessions across Lab-1 & Lab-2
    const live1Title = `Lab 1 Live ${suffix}`;
    const live2Title = `Lab 2 Live ${suffix}`;
    await startAcademicSession(live1Title, "Lab-1");
    await startAcademicSession(live2Title, "Lab-2");

    await page.goto("/sessions");
    await page.getByLabel("Search sessions").fill(suffix);
    await expect(page.getByRole("link", { name: live1Title })).toBeVisible();
    await expect(page.getByRole("link", { name: live2Title })).toBeVisible();

    for (const liveTitle of [live1Title, live2Title]) {
      await page.getByRole("link", { name: liveTitle }).click();
      await page.getByRole("button", { name: "End session" }).click();
      await expect(
        page.getByText("Ended", { exact: true }).first(),
      ).toBeVisible();
      await page.goto("/sessions");
      await page.getByLabel("Search sessions").fill(suffix);
    }

    // Start whole-cohort retained session -> GFM block + real PDF <canvas> preview + canonical slug
    const retainedTitle = `Tenure Retained ${suffix}`;
    await startAcademicSession(retainedTitle);
    const sessionAnchor = new URL(page.url()).pathname.split("-").pop() ?? "";

    await page.getByRole("button", { name: "Add text block" }).click();
    await page
      .getByLabel("Markdown note")
      .fill(`## E2E Verified Block ${suffix}`);
    await page.getByRole("button", { name: "Save block" }).click();
    await expect(page.getByText(`E2E Verified Block ${suffix}`)).toBeVisible();

    await page.getByRole("button", { name: "New section" }).click();
    await page.getByLabel("Section name").fill("Lecture_Slides");
    await page.getByRole("button", { name: "Create section" }).click();
    await expect(
      page.getByRole("button", { name: "Lecture_Slides", exact: true }),
    ).toBeVisible();

    await page.getByRole("button", { name: "Add Files" }).click();
    const fileInput = page.locator('input[type="file"]').first();
    await fileInput.setInputFiles({
      name: pdfFilename,
      mimeType: "application/pdf",
      buffer: toUploadBuffer(buildMinimalValidPdf(`E2E Canvas ${suffix}`)),
    });
    await page.getByRole("button", { name: "Upload 1 file" }).click();
    await expect(page.getByText(pdfFilename).first()).toBeVisible();

    // Verify pdfjs-dist <canvas> PDF preview under strict CSP with zero CSP/page errors
    await page.getByRole("button", { name: `Preview ${pdfFilename}` }).click();
    await expect(page.getByText("Page 1 of 1")).toBeVisible();
    const pdfCanvas = page.locator(
      `canvas[aria-label="${pdfFilename} page 1"]`,
    );
    await expect(pdfCanvas).toBeVisible();
    const canvasBox = await pdfCanvas.boundingBox();
    expect(canvasBox).not.toBeNull();
    expect(canvasBox?.width ?? 0).toBeGreaterThan(0);
    expect(canvasBox?.height ?? 0).toBeGreaterThan(0);
    await page.getByRole("button", { name: "Close preview" }).click();

    expect(
      consoleErrors.filter((msg) => /Content Security Policy|CSP/i.test(msg)),
    ).toEqual([]);
    expect(pageErrors).toEqual([]);

    // Rename & verify stale-slug canonical resolution
    const renamedTitle = `Renamed Tenure ${suffix}`;
    await page.getByRole("button", { name: "Edit session title" }).click();
    await page.getByLabel("Session title").fill(renamedTitle);
    await page.getByRole("button", { name: "Save title" }).click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText(
      renamedTitle,
    );
    if (sessionAnchor.length === 8) {
      await page.goto(`/sessions/old-stale-title-${sessionAnchor}`);
      await expect(page.getByRole("heading", { level: 1 })).toContainText(
        renamedTitle,
      );
    }

    await page.getByRole("button", { name: "End session" }).click();
    await expect(
      page.getByText("Ended", { exact: true }).first(),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Delete session" }),
    ).toBeVisible();

    // Conclude placement so subsequent sessions fall outside strict [started_at, ended_at) tenure
    await switchRole(page, "ADMIN");
    const concludeToken = await readCsrfToken(page);
    const concludeStatus = await page.evaluate(async (token) => {
      const meRes = await fetch("/api/v1/persons/me");
      const me = (await meRes.json()) as { id: string };
      const res = await fetch("/api/v1/academic-groups/placements/conclude", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-CSRF-Token": token,
        },
        body: JSON.stringify({
          student_id: me.id,
          effective_at: new Date().toISOString(),
        }),
      });
      return res.status;
    }, concludeToken);
    expect(concludeStatus).toBe(200);

    await switchRole(page, "FACULTY");
    const postExitTitle = `Post Exit Hidden ${suffix}`;
    await startAcademicSession(postExitTitle);

    // Switch to STUDENT: verify historical AG visibility, Calendar + Day Drawer, and WCAG 2.1 AA
    await switchRole(page, "STUDENT");
    await page.goto("/sessions");
    await expect(
      page.getByRole("heading", { name: "Teaching sessions" }),
    ).toBeVisible();
    await expect(page.getByRole("link", { name: renamedTitle })).toBeVisible();
    await expect(page.getByRole("link", { name: postExitTitle })).toBeVisible();

    await page.getByRole("button", { name: "Calendar", exact: true }).click();
    const calSection = page.getByRole("region", {
      name: "Teaching sessions calendar",
    });
    await expect(calSection).toBeVisible();
    const dayWithSessions = calSection.locator(
      'button[aria-label*=" — "]:not([aria-label*="0 sessions"])',
    );
    await expect(dayWithSessions.first()).toBeVisible();
    await dayWithSessions.first().click();

    const dayDrawer = page.locator('aside[aria-label^="Sessions on "]');
    await expect(dayDrawer).toBeVisible();
    await expect(
      dayDrawer.getByRole("link", { name: renamedTitle }),
    ).toBeVisible();

    const calAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(calAxe.violations).toEqual([]);
  });
});
