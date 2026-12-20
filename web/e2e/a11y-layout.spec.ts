import AxeBuilder from "@axe-core/playwright";
import { expect, type Page, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  ensureCurrentPersonHasRole,
  ensureHierarchyConfigured,
  ensureMinimumAcademicGroups,
  signInWithPassword,
  switchRole,
} from "./helpers/auth";

async function measureCls(page: Page): Promise<number> {
  return page.evaluate(
    () =>
      new Promise<number>((resolve) => {
        let cls = 0;
        if (typeof PerformanceObserver === "undefined") {
          resolve(0);
          return;
        }
        const accumulateShift = (entry: PerformanceEntry) => {
          if (
            "hadRecentInput" in entry &&
            "value" in entry &&
            !entry.hadRecentInput &&
            typeof entry.value === "number"
          ) {
            cls += entry.value;
          }
        };
        const observer = new PerformanceObserver((list) => {
          for (const entry of list.getEntries()) {
            accumulateShift(entry);
          }
        });
        observer.observe({ type: "layout-shift", buffered: true });
        requestAnimationFrame(() => {
          requestAnimationFrame(() => {
            for (const entry of observer.takeRecords()) {
              accumulateShift(entry);
            }
            observer.disconnect();
            resolve(Number(cls.toFixed(4)));
          });
        });
      }),
  );
}

test.describe("Accessibility, layout, and shell interaction gates", () => {
  test("1440px desktop: Launchpad WCAG 2.1 AA, CLS === 0, rail toggle, Cmd+K palette, GroupsPage density + Shift+Click, and AuditLogs inspector", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    await expect(
      page.getByRole("heading", { name: /^Welcome,/ }),
    ).toBeVisible();
    await expect(
      page.getByRole("link", { name: "View profile" }),
    ).toBeVisible();
    await expect(
      page.getByRole("navigation", { name: "Workspace", exact: true }),
    ).toBeVisible();

    const homeCls = await measureCls(page);
    expect(homeCls).toBe(0);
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

    // Command Palette opens with Control+k and closes with Escape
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

    // Seed hierarchy + 2 academic groups so clean-slate DBs exercise multi-row selection & audit inspection
    await ensureHierarchyConfigured(page);
    await ensureMinimumAcademicGroups(page, 2);

    // Virtualized GroupsPage + density toggle + Shift+Click + WCAG 2.1 AA
    await page.goto("/groups");
    await expect(
      page.getByRole("heading", { name: "Academic groups" }),
    ).toBeVisible();
    const groupsCls = await measureCls(page);
    expect(groupsCls).toBe(0);
    const domRows = await page.locator("tbody tr").count();
    expect(domRows).toBeLessThan(800);

    const compactBtn = page.getByRole("button", { name: "Compact" });
    await compactBtn.click();
    await expect(compactBtn).toHaveAttribute("aria-pressed", "true");

    const checkboxes = page.locator('tbody input[type="checkbox"]');
    await expect(checkboxes.nth(1)).toBeVisible();
    await checkboxes.first().click();
    await checkboxes.nth(1).click({ modifiers: ["Shift"] });
    const selectionBar = page.getByRole("complementary", {
      name: "Selected groups",
    });
    await expect(
      selectionBar.getByRole("button", { name: "Clear selection" }),
    ).toBeVisible();
    await selectionBar.getByRole("button", { name: "Review" }).click();
    const reviewDialog = page.getByRole("dialog", {
      name: "Selected groups",
    });
    await expect(reviewDialog).toBeVisible();
    await expect(
      reviewDialog.getByRole("button", { name: /Remove/i }).first(),
    ).toBeVisible();
    await reviewDialog
      .getByRole("button", { name: "Close selected groups" })
      .click();
    await expect(reviewDialog).not.toBeVisible();

    const groupsAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(groupsAxe.violations).toEqual([]);

    // AuditLogsPage Slide-Over inspector (`J`/`K` stepping + `Escape`)
    await page.goto("/audit-logs");
    await expect(
      page.getByRole("heading", { name: "Audit logs" }),
    ).toBeVisible();
    const inspectBtns = page.getByRole("button", { name: /Inspect/i });
    await expect(inspectBtns.nth(1)).toBeVisible();
    await inspectBtns.first().click();
    const inspector = page.getByRole("dialog", { name: /Audit record/i });
    await expect(inspector).toBeVisible();
    await page.keyboard.press("j");
    await page.keyboard.press("k");
    await page.keyboard.press("Escape");
    await expect(inspector).toBeHidden();
    const auditAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(auditAxe.violations).toEqual([]);
  });

  test("375px mobile: zero horizontal overflow, navigation drawer, WCAG 2.1 AA, and hard STUDENT role gate", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    const homeOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(homeOverflow).toBeLessThanOrEqual(2);

    const homeMobileAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(homeMobileAxe.violations).toEqual([]);

    // Mobile drawer navigation to Audit Logs
    await page.getByRole("button", { name: "Open navigation" }).click();
    const mobileNav = page.getByRole("dialog", { name: "Mobile navigation" });
    await expect(mobileNav).toBeVisible();
    await mobileNav.getByRole("link", { name: "Audit Logs" }).click();
    await expect(page).toHaveURL("/audit-logs");
    await expect(
      page.getByRole("heading", { name: "Audit logs" }),
    ).toBeVisible();

    const auditOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(auditOverflow).toBeLessThanOrEqual(2);

    const auditMobileAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(auditMobileAxe.violations).toEqual([]);

    await ensureCurrentPersonHasRole(page, "STUDENT");

    // Hard assertions on role switching & guarded routes (no silent skips)
    await switchRole(page, "STUDENT");
    await expect(page).toHaveURL("/");
    await page.goto("/audit-logs");
    await expect(page).toHaveURL("/");
    await page.goto("/imports");
    await expect(page).toHaveURL("/");

    await switchRole(page, "ADMIN");
    await page.goto("/people");
    await expect(
      page.getByRole("heading", { name: "People", exact: true }),
    ).toBeVisible();
  });
});
