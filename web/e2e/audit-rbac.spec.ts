import { expect, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  ensureCurrentPersonHasRole,
  signInWithPassword,
  switchRole,
} from "./helpers/auth";

test.describe("Audit logs, RBAC 403 isolation, unified /people, and /persons/:id privacy", () => {
  test("verifies /audit-logs filters & inspector, hard 403 RBAC isolation, unified /people governance, and Sign-in activity moved to /settings", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    const sidebar = page.getByRole("complementary", {
      name: "Primary navigation",
    });

    // Unified /people route renders cleanly
    await page.goto("/people");
    await expect(
      page.getByRole("heading", { name: "People", exact: true }),
    ).toBeVisible();
    const adminRow = page.locator("tbody tr").filter({ hasText: ADMIN_EMAIL });
    await expect(adminRow).toBeVisible();

    // Verify "Sign-in activity" appears on /settings and is omitted from /persons/:id
    const [meId, otherPersonId] = await page.evaluate(async () => {
      const meRes = await fetch("/api/v1/persons/me");
      const me = (await meRes.json()) as { id: string };
      const listRes = await fetch("/api/v1/people?limit=20");
      const list = (await listRes.json()) as {
        items: Array<{ id: string }>;
      };
      const other = list.items.find((p) => p.id !== me.id)?.id ?? null;
      return [me.id, other] as const;
    });

    await page.goto("/settings");
    await expect(
      page.getByRole("heading", { name: "Sign-in activity" }),
    ).toBeVisible();
    await page.goto(`/persons/${meId}`);
    await expect(
      page.getByRole("heading", { name: "Sign-in activity" }),
    ).toHaveCount(0);

    if (otherPersonId) {
      await page.goto(`/persons/${otherPersonId}`);
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      await expect(
        page.getByRole("heading", { name: "Sign-in activity" }),
      ).toHaveCount(0);
    }

    // Direct /people navigation remains on /people for ADMIN
    await page.goto("/people");
    await expect(page).toHaveURL(/\/people$/);

    // Audit Logs filtering and inspector
    await page.goto("/audit-logs");
    await expect(
      page.getByRole("heading", { name: "Audit logs" }),
    ).toBeVisible();
    await page.getByLabel("Outcome").selectOption("SUCCESS");
    await page.getByLabel("Operation prefix").fill("session.");
    await page.getByLabel("Search actor or target").fill(ADMIN_EMAIL);
    const filterClearBtn = page
      .getByRole("region", { name: "Filter audit logs" })
      .getByRole("button", { name: "Clear filters" });
    await expect(filterClearBtn).toBeVisible();
    await filterClearBtn.click();
    await expect(page.getByLabel("Outcome")).toHaveValue("ALL");

    const inspectBtn = page.getByRole("button", { name: /Inspect/i }).first();
    await expect(inspectBtn).toBeVisible();
    await inspectBtn.click();
    const inspector = page.getByRole("dialog", { name: /Audit record/i });
    await expect(inspector).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(inspector).toBeHidden();

    // Hard 403 RBAC assertions after switching to non-elevated STUDENT role
    await ensureCurrentPersonHasRole(page, "STUDENT");
    await switchRole(page, "STUDENT");
    await expect(sidebar.getByRole("link", { name: "Audit Logs" })).toHaveCount(
      0,
    );
    await expect(
      sidebar.getByRole("link", { name: "Bulk Imports" }),
    ).toHaveCount(0);

    const auditApiStatus = await page.evaluate(async () => {
      const resp = await fetch("/api/v1/audit-logs");
      return resp.status;
    });
    expect(auditApiStatus).toBe(403);

    await page.goto("/audit-logs");
    await expect(page).toHaveURL("/");

    await page.goto("/imports");
    await expect(page).toHaveURL("/");

    await page.goto("/people");
    await expect(page).toHaveURL("/");

    await switchRole(page, "ADMIN");
    await expect(
      sidebar.getByRole("link", { name: "Audit Logs" }),
    ).toBeVisible();
  });
});
