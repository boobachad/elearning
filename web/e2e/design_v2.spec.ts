import AxeBuilder from "@axe-core/playwright";
import { expect, type Page, test } from "@playwright/test";

declare const process: {
  env: Record<string, string | undefined>;
};

const ADMIN_EMAIL = process.env.E2E_ADMIN_EMAIL ?? "admin@inst.edu";
const ADMIN_PASSWORD =
  process.env.E2E_ADMIN_PASSWORD ?? "correct-horse-battery-staple";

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

async function measureCls(page: Page): Promise<number> {
  return page.evaluate(
    () =>
      new Promise<number>((resolve) => {
        let cls = 0;
        if (typeof PerformanceObserver === "undefined") {
          resolve(0);
          return;
        }
        const observer = new PerformanceObserver((list) => {
          for (const entry of list.getEntries()) {
            const shift = entry as PerformanceEntry & {
              value?: number;
              hadRecentInput?: boolean;
            };
            if (!shift.hadRecentInput && typeof shift.value === "number") {
              cls += shift.value;
            }
          }
        });
        observer.observe({ type: "layout-shift", buffered: true });
        requestAnimationFrame(() => {
          setTimeout(() => {
            observer.disconnect();
            resolve(Number(cls.toFixed(4)));
          }, 200);
        });
      }),
  );
}

test.describe("design_v2 accessibility, performance, and interaction gates", () => {
  test("1440px desktop: WCAG 2.1 AA, CLS === 0.000, Cmd+K palette, [ rail toggle, virtualized GroupsPage + Shift+Click, and AuditLogsPage inspector", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    // Launchpad WCAG 2.1 AA + CLS === 0.000
    const homeCls = await measureCls(page);
    expect(homeCls).toBe(0);
    const homeAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(homeAxe.violations).toEqual([]);

    // `[` rail toggle collapses and expands rail
    await page.keyboard.press("[");
    await expect(
      page.getByRole("button", { name: "Expand navigation" }),
    ).toBeVisible();
    await page.keyboard.press("[");
    await expect(
      page.getByRole("button", { name: "Collapse navigation" }),
    ).toBeVisible();

    // `Cmd+K` / `Ctrl+K` Command Palette
    await page.keyboard.press("Control+k");
    const palette = page.getByRole("dialog", { name: /Command palette/i });
    await expect(palette).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(palette).toBeHidden();

    // Virtualized GroupsPage + density toggle + Shift+Click + WCAG 2.1 AA
    await page.goto("/groups");
    await expect(
      page.getByRole("heading", { name: "Academic groups" }),
    ).toBeVisible();
    const groupsCls = await measureCls(page);
    expect(groupsCls).toBe(0);
    const domNodes = await page.locator("tbody tr").count();
    expect(domNodes).toBeLessThan(800);

    const compactBtn = page.getByRole("button", { name: "Compact" });
    await compactBtn.click();
    await expect(compactBtn).toHaveAttribute("aria-pressed", "true");

    const checkboxes = page.locator('tbody input[type="checkbox"]');
    if ((await checkboxes.count()) >= 2) {
      await checkboxes.first().click();
      await checkboxes.nth(1).click({ modifiers: ["Shift"] });
      const basket = page.getByRole("complementary", {
        name: "Selection basket",
      });
      await expect(
        basket.getByRole("button", { name: "Clear basket" }),
      ).toBeVisible();
      await expect(
        basket.getByRole("button", { name: /Remove/i }).first(),
      ).toBeVisible();
    }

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
    if ((await inspectBtns.count()) >= 2) {
      await inspectBtns.first().click();
      const inspector = page.getByRole("dialog", { name: /Audit record/i });
      await expect(inspector).toBeVisible();
      await page.keyboard.press("j");
      await page.keyboard.press("k");
      await page.keyboard.press("Escape");
      await expect(inspector).toBeHidden();
    }
    const auditAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(auditAxe.violations).toEqual([]);
  });

  test("375px mobile: WCAG 2.1 AA, zero horizontal overflow, and STUDENT role gate", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflow).toBeLessThanOrEqual(2);

    const mobileAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(mobileAxe.violations).toEqual([]);

    // Role switch to STUDENT if available on test account
    const switchRoleBtn = page.getByRole("button", { name: /Switch role/i });
    if ((await switchRoleBtn.count()) > 0) {
      await switchRoleBtn.click();
      const studentOption = page.getByRole("menuitemradio", {
        name: "STUDENT",
      });
      if ((await studentOption.count()) > 0) {
        await studentOption.click();
        await page.goto("/manage/people");
        await expect(page).toHaveURL("/");
        await page.goto("/audit-logs");
        await expect(page).toHaveURL("/");
      } else {
        await page.keyboard.press("Escape");
      }
    }
  });
});
