import AxeBuilder from "@axe-core/playwright";
import { expect, type Page, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  signInWithPassword,
} from "./helpers/auth";

async function selectTheme(page: Page, option: "Light" | "Dark" | "System") {
  await page.getByRole("button", { name: /^Theme:/ }).click();
  const menu = page.getByRole("menu", { name: "Color theme" });
  await expect(menu).toBeVisible();
  await menu
    .getByRole("menuitemradio", { name: new RegExp(`^${option}`) })
    .click();
  await expect(menu).toBeHidden();
}

test.describe("Dark mode, CSP-safe pre-paint init, and redesigned empty states", () => {
  test("1440px desktop: /login interactions, neutral dark mode (zero blue cast & zero white button highlight), persistence, cross-tab sync, empty Launchpad, and dark-mode WCAG 2.1 AA", async ({
    browser,
  }) => {
    const context = await browser.newContext({
      viewport: { width: 1440, height: 900 },
      colorScheme: "light",
    });
    const page = await context.newPage();

    const pageErrors: string[] = [];
    const consoleErrors: string[] = [];
    page.on("pageerror", (err) => pageErrors.push(err.message));
    page.on("console", (msg) => {
      if (msg.type() === "error") {
        consoleErrors.push(msg.text());
      }
    });

    await page.goto("/login");
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();

    // Password visibility toggle works via accessible control
    const passwordInput = page.getByLabel("Password", { exact: true });
    await expect(passwordInput).toHaveAttribute("type", "password");
    await page.getByRole("button", { name: "Show password" }).click();
    await expect(passwordInput).toHaveAttribute("type", "text");
    await page.getByRole("button", { name: "Hide password" }).click();
    await expect(passwordInput).toHaveAttribute("type", "password");

    // Invalid credentials surface an accessible alert
    await page.getByLabel("Email", { exact: true }).fill(ADMIN_EMAIL);
    await passwordInput.fill("wrong-password-for-test");
    await page.getByRole("button", { name: "Sign in" }).click();
    await expect(page.getByRole("alert")).toBeVisible();

    // Switch to Dark Mode via Popover ThemeToggle and confirm neutral charcoal (zero blue cast) + reload persistence
    await selectTheme(page, "Dark");
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(
      page.evaluate(() => document.documentElement.style.colorScheme),
    ).resolves.toBe("dark");

    const darkTokens = await page.evaluate(() => {
      const bodyBg = getComputedStyle(document.body).backgroundColor;
      const card = document.querySelector("main");
      const cardBg = card ? getComputedStyle(card).backgroundColor : "";
      const toggleBtn = document.querySelector('button[aria-label^="Theme:"]');
      const toggleShadow = toggleBtn
        ? getComputedStyle(toggleBtn).boxShadow
        : "";
      return { bodyBg, cardBg, toggleShadow };
    });
    // Pure neutral charcoal (#0a0a0a canvas, #141414 surface) — zero blue tint and zero white inset highlight
    expect(darkTokens.bodyBg).toBe("rgb(10, 10, 10)");
    expect(darkTokens.cardBg).toBe("rgb(20, 20, 20)");
    expect(darkTokens.toggleShadow).not.toContain("255, 255, 255");

    await page.reload();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();

    // Dark-mode WCAG 2.1 AA on /login
    const loginDarkAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(loginDarkAxe.violations).toEqual([]);

    // Sign in and verify focused empty-DB Launchpad (/) in Dark Mode
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(
      page.getByRole("heading", { name: /^Welcome,/ }),
    ).toBeVisible();
    await expect(
      page.getByRole("region", { name: "Workspace metrics" }),
    ).toBeVisible();
    await expect(page.locator("#day-zero-heading")).toBeVisible();

    const homeDarkAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(homeDarkAxe.violations).toEqual([]);

    // Cross-tab storage sync: toggling theme in a second tab updates tab 1 live
    const secondTab = await context.newPage();
    await secondTab.goto("/");
    await expect(secondTab.locator("html")).toHaveAttribute(
      "data-theme",
      "dark",
    );
    await selectTheme(secondTab, "Light");
    await expect(secondTab.locator("html")).toHaveAttribute(
      "data-theme",
      "light",
    );
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await selectTheme(secondTab, "Dark");
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await secondTab.close();

    // Navigate to PersonDashboardPage (/persons/:id) and verify clean empty-state layout + Dark Mode WCAG 2.1 AA
    await page.getByRole("link", { name: "View profile" }).click();
    await expect(page).toHaveURL(/\/persons\/[^/]+$/);
    await expect(page.locator("#academic-groups-heading")).toBeVisible();
    await expect(page.locator("#special-groups-heading")).toBeVisible();
    await expect(page.locator("#session-activity-heading")).toHaveCount(0);

    // Sign-in activity moved to /settings (Track 6)
    await page.goto("/settings");
    await expect(page.locator("#sign-in-activity-heading")).toBeVisible();

    const profileDarkAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(profileDarkAxe.violations).toEqual([]);

    // Zero uncaught page errors or CSP violations across the entire flow
    expect(pageErrors).toEqual([]);
    expect(
      consoleErrors.filter((entry) =>
        /Content Security Policy|CSP/i.test(entry),
      ),
    ).toEqual([]);

    await context.close();
  });

  test("375px mobile: Dark Mode /login and empty Launchpad have zero horizontal overflow and pass WCAG 2.1 AA", async ({
    browser,
  }) => {
    const context = await browser.newContext({
      viewport: { width: 375, height: 812 },
      colorScheme: "dark",
    });
    const page = await context.newPage();

    await page.goto("/login");
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();

    const loginOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(loginOverflow).toBeLessThanOrEqual(2);

    const loginMobileAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(loginMobileAxe.violations).toEqual([]);

    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(
      page.getByRole("heading", { name: /^Welcome,/ }),
    ).toBeVisible();

    const homeOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(homeOverflow).toBeLessThanOrEqual(2);

    const homeMobileAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(homeMobileAxe.violations).toEqual([]);

    await context.close();
  });
});
