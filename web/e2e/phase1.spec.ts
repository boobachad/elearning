import AxeBuilder from "@axe-core/playwright";
import { expect, type Page, test } from "@playwright/test";

declare const process: {
  env: Record<string, string | undefined>;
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

test.describe("Phase 1 end-to-end smoke flow", () => {
  test("signs in, verifies Launchpad and role-filtered navigation across Phase 1 routes, and inspects groups and sessions", async ({
    page,
  }) => {
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    await expect(
      page.getByRole("heading", { name: /^Welcome,/ }),
    ).toBeVisible();
    await expect(
      page.getByRole("link", { name: "View profile" }),
    ).toBeVisible();
    await expect(
      page.getByRole("region", { name: "Workspace", exact: true }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    const liveBanner = page.getByRole("region", { name: "Live now" });
    if ((await liveBanner.count()) > 0) {
      await expect(liveBanner).toBeVisible();
    }

    const homeAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(homeAxe.violations).toEqual([]);

    // Explicit `[` rail toggle collapses and expands Primary navigation without hover reflow
    await page.keyboard.press("[");
    await expect(
      page.getByRole("button", { name: "Expand navigation" }),
    ).toBeVisible();
    await page.keyboard.press("[");
    await expect(
      page.getByRole("button", { name: "Collapse navigation" }),
    ).toBeVisible();

    // Command Palette opens with Control+k / Meta+k and closes with Escape
    await page.keyboard.press("Control+k");
    const palette = page.getByRole("dialog", { name: /Command palette/i });
    await expect(palette).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(palette).toBeHidden();

    const sidebar = page.getByRole("complementary", {
      name: "Primary navigation",
    });
    await expect(
      sidebar.getByRole("link", { name: "Home", exact: true }),
    ).toBeVisible();
    await expect(
      sidebar.getByRole("link", { name: "Academic Groups" }),
    ).toBeVisible();
    await expect(sidebar.getByRole("link", { name: "Sessions" })).toBeVisible();

    await page.goto("/groups");
    await expect(
      page.getByRole("heading", { name: "Academic groups" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    await page.goto("/sessions");
    await expect(
      page.getByRole("heading", { name: "Teaching sessions" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    const firstSessionLink = page.locator('main a[href^="/sessions/"]').first();
    if ((await firstSessionLink.count()) > 0) {
      await firstSessionLink.click();
      await expect(page).toHaveURL(/\/sessions\/.+/);
      await expect(
        page.getByRole("link", { name: "Back to Sessions" }),
      ).toBeVisible();
      await assertNoPlaceholderCopy(page);
    }

    await page.goto("/manage/people");
    await expect(
      page.getByRole("heading", { name: "Manage people" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    const switchRoleBtn = page.getByRole("button", { name: /Switch role/i });
    if ((await switchRoleBtn.count()) > 0) {
      await switchRoleBtn.click();
      const nonAdminRole = page
        .getByRole("menuitemradio")
        .filter({ hasNotText: /^(ADMIN|MANAGEMENT)$/ })
        .first();

      if ((await nonAdminRole.count()) > 0) {
        const targetRoleName = (
          (await nonAdminRole.textContent()) ?? ""
        ).trim();
        await nonAdminRole.click();
        await expect(
          page.getByRole("heading", { name: /^Welcome,/ }),
        ).toBeVisible();
        await expect(page).toHaveURL("/");
        await expect(
          sidebar.getByRole("link", { name: "Manage People" }),
        ).toHaveCount(0);

        await switchRoleBtn.click();
        await page.getByRole("menuitemradio", { name: "ADMIN" }).click();
        await expect(
          sidebar.getByRole("link", { name: "Manage People" }),
        ).toBeVisible();
        expect(targetRoleName.length).toBeGreaterThan(0);
      } else {
        await page.keyboard.press("Escape");
      }
    }
  });
});
