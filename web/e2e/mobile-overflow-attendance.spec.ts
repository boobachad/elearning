import { expect, type Page, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  ensureCurrentPersonHasRole,
  signInWithPassword,
  switchRole,
} from "./helpers/auth";

async function assertZeroOverflowAndNoTouchHints(
  page: Page,
  routeLabel: string,
): Promise<void> {
  const report = await page.evaluate(() => {
    const doc = document.documentElement;
    const innerWidth = window.innerWidth;
    const culprits: string[] = [];
    if (doc.scrollWidth > innerWidth) {
      for (const el of Array.from(document.querySelectorAll("main *"))) {
        const rect = el.getBoundingClientRect();
        if (rect.right > innerWidth + 1 && rect.width > 0 && rect.height > 0) {
          culprits.push(
            `${el.tagName.toLowerCase()}.${Array.from(el.classList).slice(0, 3).join(".")} (right=${Math.round(rect.right)}px > ${innerWidth}px)`,
          );
          if (culprits.length >= 8) break;
        }
      }
    }

    const visibleKbdCount = Array.from(document.querySelectorAll("kbd")).filter(
      (el) => {
        const style = window.getComputedStyle(el);
        const rect = el.getBoundingClientRect();
        return (
          style.display !== "none" &&
          style.visibility !== "hidden" &&
          rect.width > 0 &&
          rect.height > 0
        );
      },
    ).length;

    const walker = document.createTreeWalker(
      document.body,
      NodeFilter.SHOW_TEXT,
    );
    const visibleChunks: string[] = [];
    let node = walker.nextNode();
    while (node) {
      const parent = node.parentElement;
      if (parent) {
        const style = window.getComputedStyle(parent);
        const rect = parent.getBoundingClientRect();
        if (
          style.display !== "none" &&
          style.visibility !== "hidden" &&
          rect.width > 0 &&
          rect.height > 0
        ) {
          visibleChunks.push(node.textContent ?? "");
        }
      }
      node = walker.nextNode();
    }
    const visibleText = visibleChunks.join(" ").trim();
    const leakedShortcuts = [
      "Cmd+E",
      "Alt+Up/Down",
      "Shift+R",
      "G P",
      "J/K",
      "G H",
      "G S",
      "G G",
    ].filter((hint) => visibleText.includes(hint));

    return {
      scrollWidth: doc.scrollWidth,
      innerWidth,
      culprits,
      visibleKbdCount,
      leakedShortcuts,
      coarsePointer: window.matchMedia("(pointer: coarse)").matches,
    };
  });

  expect(
    report.coarsePointer,
    `Expected coarse pointer media query on touch viewport at ${routeLabel}`,
  ).toBe(true);
  expect(
    report.scrollWidth,
    `Horizontal overflow on ${routeLabel}: scrollWidth=${report.scrollWidth} > innerWidth=${report.innerWidth}; culprits: ${report.culprits.join(", ")}`,
  ).toBeLessThanOrEqual(report.innerWidth);
  expect(
    report.visibleKbdCount,
    `Desktop <kbd> shortcut hints leaked on touch viewport at ${routeLabel}`,
  ).toBe(0);
  expect(
    report.leakedShortcuts,
    `Plain-text desktop shortcut hints leaked on touch viewport at ${routeLabel}: ${report.leakedShortcuts.join(", ")}`,
  ).toEqual([]);
}

test.describe("Mobile 375px zero-overflow, zero keyboard-hint leakage & Attendance flows", () => {
  test.use({
    viewport: { width: 375, height: 812 },
    isMobile: true,
    hasTouch: true,
  });

  test("enforces zero horizontal overflow, hides desktop shortcut hints, and verifies Attendance flows on 375px touch viewport", async ({
    page,
  }) => {
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    // Seed one OPEN special group with a STUDENT and a LIVE session so the
    // 375px /sessions/:id and Attendance tab assertions always run on clean DBs.
    const seededSessionSlug = await page.evaluate(async () => {
      const csrfCookie = document.cookie
        .split("; ")
        .find((c) => c.startsWith("elearning_csrf="));
      const csrf = csrfCookie
        ? decodeURIComponent(csrfCookie.split("=")[1] ?? "")
        : "";
      const headers = {
        "Content-Type": "application/json",
        "X-CSRF-Token": csrf,
      };
      const postJson = async <T>(url: string, body: unknown): Promise<T> => {
        const res = await fetch(url, {
          method: "POST",
          credentials: "include",
          headers,
          body: JSON.stringify(body),
        });
        if (!res.ok) {
          throw new Error(
            `POST ${url} failed (${res.status}): ${await res.text()}`,
          );
        }
        return (await res.json()) as T;
      };

      const summaryRes = await fetch("/api/v1/workspace-summary", {
        credentials: "include",
      });
      if (!summaryRes.ok) {
        throw new Error(
          `GET /api/v1/workspace-summary failed (${summaryRes.status})`,
        );
      }
      const summary = (await summaryRes.json()) as { business_today: string };
      const tag = `${Date.now()}`;

      const student = await postJson<{ id: string }>("/api/v1/persons", {
        name: "Mobile E2E Student",
        email: `mobile-stu-${tag}@elearning.local`,
        roles: ["STUDENT"],
        enrollment_number: `E2E-MOB-${tag}`,
      });
      const group = await postJson<{ id: string; slug: string }>(
        "/api/v1/special-groups",
        {
          name: `Mobile E2E Group ${tag}`,
          effective_from: summary.business_today,
        },
      );
      await postJson(`/api/v1/special-groups/${group.slug}/members`, {
        person_ids: [student.id],
      });
      const session = await postJson<{ slug: string }>("/api/v1/sessions", {
        title: `Mobile E2E Session ${tag}`,
        group_type: "SPECIAL",
        special_group_ids: [group.id],
      });
      return session.slug;
    });

    const routesToCheck = ["/", "/sessions", "/groups", "/settings", "/people"];
    for (const route of routesToCheck) {
      await page.goto(route);
      await expect(page.locator("#main-content")).toBeVisible();
      await assertZeroOverflowAndNoTouchHints(page, route);
    }

    // Check the seeded /sessions/:id route and its Attendance tab on 375px mobile
    await page.goto("/sessions");
    const firstSessionLink = page
      .locator(`main a[href="/sessions/${seededSessionSlug}"]`)
      .first();
    await expect(firstSessionLink).toBeVisible();
    await firstSessionLink.click();
    await expect(page.locator("#main-content")).toBeVisible();
    const attendanceTab = page.getByRole("tab", { name: /Attendance/i });
    await expect(attendanceTab).toBeVisible();
    await assertZeroOverflowAndNoTouchHints(page, "/sessions/:id");

    await attendanceTab.click();
    await expect(page.getByText("Mobile E2E Student")).toBeVisible();
    await assertZeroOverflowAndNoTouchHints(page, "/sessions/:id#attendance");

    // Verify Settings -> Attendance tab renders cleanly for ADMIN
    await page.goto("/settings");
    const settingsAttendanceTab = page.getByRole("tab", { name: "Attendance" });
    await expect(settingsAttendanceTab).toBeVisible();
    await settingsAttendanceTab.click();
    await expect(
      page.getByRole("heading", { name: "Attendance statuses" }),
    ).toBeVisible();
    await assertZeroOverflowAndNoTouchHints(page, "/settings#attendance");

    // Switch to STUDENT: /people redirects to /, /attendance renders cleanly without overflow
    await ensureCurrentPersonHasRole(page, "STUDENT");
    await switchRole(page, "STUDENT");

    await page.goto("/people");
    await expect(page).toHaveURL("/");

    await page.goto("/sessions/new");
    await expect(page).toHaveURL("/sessions");

    await page.goto("/attendance");
    await expect(
      page.getByRole("heading", { name: "My attendance" }),
    ).toBeVisible();
    await assertZeroOverflowAndNoTouchHints(page, "/attendance");

    await switchRole(page, "ADMIN");
  });
});
