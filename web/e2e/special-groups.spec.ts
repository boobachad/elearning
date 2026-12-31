import { expect, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  ensureCurrentPersonHasRole,
  signInWithPassword,
  switchRole,
} from "./helpers/auth";

test.describe("Special groups lifecycle, members, and /special-groups/:slug/overhaul", () => {
  test("creates special group, assigns instructor, runs preview/apply overhaul, verifies /special-groups/:slug/overhaul route, and starts SPECIAL session", async ({
    page,
  }) => {
    test.setTimeout(180_000);
    const suffix = Date.now().toString(36);
    const specialName = `Robotics ${suffix}`;
    const subjectCode = `SPG${suffix.slice(-4).toUpperCase()}`;
    const subjectName = `Special Group Systems ${suffix}`;
    const memberEmail = `sg.member.${suffix}@lit.edu`;

    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await ensureCurrentPersonHasRole(page, "FACULTY");

    // Seed member and subject for special group roster & session assertions
    await page.goto("/people");
    await expect(
      page.getByRole("heading", { name: "People", exact: true }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Create person" }).click();
    const createPersonDlg = page.getByRole("dialog", {
      name: /Create person/i,
    });
    await expect(createPersonDlg).toBeVisible();
    await createPersonDlg.getByLabel("Name").fill(`SG Member ${suffix}`);
    await createPersonDlg.getByLabel("Email").fill(memberEmail);
    await createPersonDlg
      .getByRole("group", { name: "Roles" })
      .getByLabel("STUDENT")
      .check();
    await createPersonDlg.getByLabel("Enrollment number").fill(`SG-${suffix}`);
    await createPersonDlg.getByRole("button", { name: /Create|Save/i }).click();
    await expect(createPersonDlg).toBeHidden();

    await page.goto("/subjects");
    await page.getByRole("button", { name: "Create subject" }).click();
    const subjectDlg = page.getByRole("dialog", { name: "Create subject" });
    await subjectDlg.locator("#subject-code").fill(subjectCode);
    await subjectDlg.locator("#subject-title").fill(subjectName);
    await subjectDlg.getByRole("button", { name: "Save subject" }).click();
    await expect(subjectDlg).toBeHidden();

    // Create special group and assign instructor
    await page.goto("/special-groups");
    await page.getByRole("button", { name: "Create special group" }).click();
    const sgDlg = page.getByRole("dialog", { name: "Create special group" });
    await sgDlg.locator("#special-group-name").fill(specialName);
    await sgDlg.getByRole("button", { name: "Save special group" }).click();
    await expect(sgDlg).toBeHidden();

    await page.getByRole("link", { name: specialName }).click();
    await expect(page).toHaveURL(/\/special-groups\/.+/);
    const specialSlug =
      new URL(page.url()).pathname.split("/").filter(Boolean).pop() ?? "";
    expect(specialSlug.length).toBeGreaterThan(0);

    await page.getByRole("button", { name: "Assign instructor" }).click();
    const assignSgDlg = page.getByRole("dialog", { name: "Assign instructor" });
    await assignSgDlg.locator("#sg-picker-instructors").click();
    await page
      .getByRole("option", { name: new RegExp(ADMIN_EMAIL) })
      .first()
      .click();
    await assignSgDlg
      .getByRole("button", { name: "Assign instructor" })
      .click();
    await expect(assignSgDlg).toBeHidden();

    // Dedicated /special-groups/:slug/overhaul route renders cleanly
    await page.goto(`/special-groups/${specialSlug}/overhaul`);
    await expect(
      page.getByRole("heading", {
        name: new RegExp(`Roster overhaul.*${specialName}`),
      }),
    ).toBeVisible();

    // Preview -> Apply overhaul flow
    const overhaulIdentifiers = page.locator(
      'textarea[id^="overhaul-identifiers-"]',
    );
    await expect(overhaulIdentifiers).toBeVisible();
    await overhaulIdentifiers.fill(memberEmail);
    await page.getByRole("button", { name: "Preview overhaul" }).click();
    await expect(
      page.getByRole("heading", { name: "Preview diff summary" }),
    ).toBeVisible();
    await expect(page.getByText("+1").first()).toBeVisible();
    await page.getByRole("button", { name: "Apply overhaul" }).click();
    const confirmDialog = page.getByRole("alertdialog", {
      name: "Apply roster overhaul?",
    });
    await expect(confirmDialog).toBeVisible();
    await confirmDialog.getByRole("button", { name: "Apply overhaul" }).click();
    await expect(page).toHaveURL(new RegExp(`/special-groups/${specialSlug}$`));
    await expect(page.getByText(`SG Member ${suffix}`)).toBeVisible();

    // Start SPECIAL session as FACULTY with optional subject picker
    await switchRole(page, "FACULTY");
    await page.goto("/sessions");
    await page
      .getByRole("main")
      .getByRole("link", { name: "Start session" })
      .click();
    await expect(page).toHaveURL(/\/sessions\/new/);
    await page.locator("#new-session-group-type").selectOption("SPECIAL");
    await page.locator("#new-session-title").fill(`Special Robotics ${suffix}`);
    await page.locator("#new-session-group-picker").click();
    await page
      .getByRole("option", { name: new RegExp(specialName) })
      .first()
      .click();
    await page.locator("#new-session-subject").click();
    await page
      .getByRole("option", { name: new RegExp(subjectCode) })
      .first()
      .click();
    await page.getByRole("button", { name: "Start session" }).click();
    await expect(page).toHaveURL(/\/sessions\/.+/);
    await expect(page.getByText(subjectCode).first()).toBeVisible();
  });
});
