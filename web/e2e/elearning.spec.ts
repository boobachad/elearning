import AxeBuilder from "@axe-core/playwright";
import { expect, type Locator, type Page, test } from "@playwright/test";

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

const ADMIN_EMAIL = process.env.E2E_ADMIN_EMAIL ?? "admin@inst.edu";
const ADMIN_PASSWORD =
  process.env.E2E_ADMIN_PASSWORD ?? "correct-horse-battery-staple";

async function assertNoPlaceholderCopy(page: Page) {
  const bodyText = (await page.locator("body").textContent()) ?? "";
  expect(bodyText).not.toMatch(/Placeholder|Coming soon/i);
}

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

test.describe("elearning desktop and mobile end-to-end suite", () => {
  test("desktop 1440x900: Launchpad, Academic Groups + Prefix Filter + Basket, CSV Imports 5-stage, Sessions + GFM + Upload + Canonical Slug + End, and Audit Logs + 403 isolation", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    const uniqueSuffix = Date.now().toString(36);
    const sidebar = page.getByRole("complementary", {
      name: "Primary navigation",
    });
    await expect(
      sidebar.getByRole("link", { name: "Audit Logs" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    await page.goto("/groups");
    await expect(
      page.getByRole("heading", { name: "Academic groups" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    const configureBtn = page.getByRole("button", {
      name: "Configure hierarchy",
    });
    if (await configureBtn.isEnabled()) {
      await configureBtn.click();
      const hierDialog = page.getByRole("dialog", {
        name: "Configure academic hierarchy",
      });
      await expect(hierDialog).toBeVisible();
      if ((await hierDialog.locator("#hier-key-0").count()) === 0) {
        await hierDialog
          .getByRole("button", { name: "Add tier level" })
          .click();
        await hierDialog.locator("#hier-req-0").check();
        await hierDialog.locator("#hier-key-0").fill("batch");
        await hierDialog.locator("#hier-label-0").fill("Batch");
        await hierDialog
          .getByRole("button", { name: "Save hierarchy" })
          .click();
      } else {
        await hierDialog.getByRole("button", { name: "Cancel" }).click();
      }
      await expect(hierDialog).toBeHidden();
    }

    await page.getByRole("button", { name: "Create group" }).click();
    const createGroupDialog = page.getByRole("dialog", {
      name: "Create academic group",
    });
    await expect(createGroupDialog).toBeVisible();

    const batchValue = `E2E-${uniqueSuffix}`;
    const tierInputs = createGroupDialog.locator('input[type="text"]');
    const tierCount = await tierInputs.count();
    for (let i = 0; i < tierCount; i++) {
      const input = tierInputs.nth(i);
      const id = (await input.getAttribute("id")) ?? "";
      if (id.includes("batch")) {
        await input.fill(batchValue);
      } else if ((await input.getAttribute("required")) !== null) {
        await input.fill(`Tier-${uniqueSuffix}`);
      }
    }
    await createGroupDialog.getByRole("button", { name: "Save group" }).click();
    await expect(createGroupDialog).toBeHidden();

    // Filter by search & add matching group to Selection Basket.
    const filterSearch = page.getByLabel("Search groups");
    await filterSearch.fill(batchValue);
    const addBasketBtn = page
      .locator(`button[aria-label*="Add"][aria-label*="to basket"]`)
      .first();
    await expect(addBasketBtn).toBeVisible();
    await addBasketBtn.click();

    const basket = page.getByRole("complementary", {
      name: "Selection basket",
    });
    await expect(basket).toContainText(batchValue);

    const subjectCode = `E2E${uniqueSuffix.slice(-4).toUpperCase()}`;
    const subjectName = `E2E Systems ${uniqueSuffix}`;
    await basket.getByRole("link", { name: "Subject CSV assignment" }).click();
    await expect(page).toHaveURL(/\/imports/);
    await expect(
      page.getByRole("heading", { name: "CSV imports" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    await page
      .getByLabel("CSV content")
      .fill(`subject_code,subject_name\n${subjectCode},${subjectName}`);
    await page.getByRole("button", { name: "Run preflight" }).click();
    await expect(
      page.getByRole("heading", { name: /Review preflight/i }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Run import" }).click();
    await expect(
      page.getByRole("heading", { name: /Import results/i }),
    ).toBeVisible();

    await page.goto("/groups");
    await page.getByLabel("Search groups").fill(batchValue);
    const groupLink = page.locator('main a[href^="/groups/"]').first();
    await expect(groupLink).toBeVisible();
    const groupHref = (await groupLink.getAttribute("href")) ?? "";
    const groupAnchor = groupHref.split("-").pop() ?? "";
    if (groupAnchor.length === 8) {
      await page.goto(`/groups/stale-e2e-prefix-${groupAnchor}`);
    } else {
      await groupLink.click();
    }
    await expect(page.getByRole("heading", { level: 1 })).toContainText(
      batchValue,
    );

    await page.getByRole("link", { name: "Start session" }).click();
    await expect(page).toHaveURL(/\/sessions/);
    const startDialog = page.getByRole("dialog", { name: "Start session" });
    await expect(startDialog).toBeVisible();
    await startDialog
      .getByLabel("Session title")
      .fill(`E2E Live ${uniqueSuffix}`);
    await startDialog.getByRole("combobox", { name: "Subject" }).click();
    await page.getByRole("option", { name: new RegExp(subjectCode) }).click();
    await startDialog.getByRole("button", { name: "Start session" }).click();
    await expect(page).toHaveURL(/\/sessions\/.+/);

    const sessionPath = new URL(page.url()).pathname;
    const sessionAnchor = sessionPath.split("-").pop() ?? "";

    // Add GFM Text Block
    await page.getByRole("button", { name: "Add text block" }).click();
    await page
      .getByLabel("Markdown note")
      .fill(`## E2E Verified Block ${uniqueSuffix}`);
    await page.getByRole("button", { name: "Save block" }).click();
    await expect(
      page.getByText(`E2E Verified Block ${uniqueSuffix}`),
    ).toBeVisible();

    // Create a MaterialSection and upload a flat PDF file via PreflightUploader
    await page.getByRole("button", { name: "New section" }).click();
    await page.getByLabel("Section name").fill("Lecture_Slides");
    await page.getByRole("button", { name: "Create section" }).click();
    await expect(
      page.getByRole("button", { name: "Lecture_Slides", exact: true }),
    ).toBeVisible();

    await page.getByRole("button", { name: /\+ Add Files/i }).click();
    const fileInput = page.locator('input[type="file"]').first();
    await fileInput.setInputFiles({
      name: `notes-${uniqueSuffix}.pdf`,
      mimeType: "application/pdf",
      buffer: Buffer.from("%PDF-1.4\n%e2e-test-payload\n"),
    });
    await page.getByRole("button", { name: "Upload 1 file" }).click();
    await expect(
      page.getByText(`notes-${uniqueSuffix}.pdf`).first(),
    ).toBeVisible();

    // Edit session title & verify canonical {stale-slug}-{anchor-id} resolution
    await page.getByRole("button", { name: "Edit session title" }).click();
    await page.getByLabel("Session title").fill(`Renamed E2E ${uniqueSuffix}`);
    await page.getByRole("button", { name: "Save title" }).click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText(
      `Renamed E2E ${uniqueSuffix}`,
    );

    if (sessionAnchor.length === 8) {
      await page.goto(`/sessions/old-stale-title-${sessionAnchor}`);
      await expect(page.getByRole("heading", { level: 1 })).toContainText(
        `Renamed E2E ${uniqueSuffix}`,
      );
    }

    // End session -> transitions to ENDED with 24h countdown and Delete session action
    await page.getByRole("button", { name: "End session" }).click();
    await expect(
      page.getByText("ENDED", { exact: true }).first(),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Delete session" }),
    ).toBeVisible();

    await page.goto("/audit-logs");
    await expect(
      page.getByRole("heading", { name: "Audit logs" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    await page.getByLabel("Outcome").selectOption("SUCCESS");
    await page.getByLabel("Operation prefix").fill("session.");
    await page.getByLabel("Search actor or target").fill(ADMIN_EMAIL);
    await expect(
      page.getByRole("button", { name: "Clear filters" }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Clear filters" }).click();
    await expect(page.getByLabel("Outcome")).toHaveValue("ALL");

    const inspectBtn = page.getByRole("button", { name: /Inspect/i }).first();
    if ((await inspectBtn.count()) > 0) {
      await inspectBtn.click();
      const inspector = page.getByRole("dialog", { name: /Audit record/i });
      await expect(inspector).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(inspector).toBeHidden();
    }

    const desktopAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(desktopAxe.violations).toEqual([]);

    const switchRoleBtn = page.getByRole("button", { name: /Switch role/i });
    if ((await switchRoleBtn.count()) > 0) {
      await switchRoleBtn.click();
      const nonElevated = page
        .getByRole("menuitemradio")
        .filter({ hasNotText: /^(ADMIN|MANAGEMENT)$/ })
        .first();
      if ((await nonElevated.count()) > 0) {
        await nonElevated.click();
        await expect(
          page.getByRole("heading", { name: /^Welcome,/ }),
        ).toBeVisible();
        await expect(
          sidebar.getByRole("link", { name: "Audit Logs" }),
        ).toHaveCount(0);

        const apiStatus = await page.evaluate(async () => {
          const resp = await fetch("/api/v1/audit-logs");
          return resp.status;
        });
        expect(apiStatus).toBe(403);

        await page.goto("/audit-logs");
        await expect(page).toHaveURL("/");

        await switchRoleBtn.click();
        await page.getByRole("menuitemradio", { name: "ADMIN" }).click();
        await expect(
          sidebar.getByRole("link", { name: "Audit Logs" }),
        ).toBeVisible();
      } else {
        await page.keyboard.press("Escape");
      }
    }
  });

  test("mobile 375x812: mobile navigation drawer, Launchpad, Audit Logs, and zero horizontal overflow", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    await page.getByRole("button", { name: "Open navigation" }).click();
    const mobileNav = page.getByRole("dialog", { name: "Mobile navigation" });
    await expect(mobileNav).toBeVisible();
    await mobileNav.getByRole("link", { name: "Audit Logs" }).click();

    await expect(page).toHaveURL("/audit-logs");
    await expect(
      page.getByRole("heading", { name: "Audit logs" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    const overflow = await page.evaluate(() => {
      return document.documentElement.scrollWidth - window.innerWidth;
    });
    expect(overflow).toBeLessThanOrEqual(2);

    const mobileAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(mobileAxe.violations).toEqual([]);
  });
});
