import { type Download, expect, type Page } from "@playwright/test";

declare const process: {
  env: Record<string, string | undefined>;
};

export const ADMIN_EMAIL =
  process.env.E2E_ADMIN_EMAIL ?? "admin@elearning.local";
export const ADMIN_PASSWORD =
  process.env.E2E_ADMIN_PASSWORD ?? "correct-horse-battery-staple";

/**
 * Canonical Playwright sign-in helper using password authentication.
 * Automatically handles single-session takeover if an existing session is active.
 */
export async function signInWithPassword(
  page: Page,
  email: string = ADMIN_EMAIL,
  password: string = ADMIN_PASSWORD,
): Promise<void> {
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

/**
 * Switches the authenticated user's active role via the TopBar role switcher.
 * Uses hard assertions so missing role-switch affordances fail immediately.
 */
function formatRoleLabel(role: string): string {
  return role
    .split("_")
    .filter(Boolean)
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1).toLowerCase())
    .join(" ");
}

export async function switchRole(page: Page, role: string): Promise<void> {
  const label = formatRoleLabel(role);
  const switchRoleBtn = page.getByRole("button", { name: /Switch role/i });
  await expect(switchRoleBtn).toBeVisible();
  await switchRoleBtn.click();
  const roleOption = page.getByRole("menuitemradio", {
    name: label,
    exact: true,
  });
  await expect(roleOption).toBeVisible();
  await roleOption.click();
  await expect(
    page.getByRole("banner").getByText(label, { exact: true }),
  ).toBeVisible();
}

/**
 * Selects an option from a labeled Combobox listbox and waits for it to close.
 */
export async function selectComboboxOption(
  page: Page,
  inputId: string,
  _listboxLabel: string,
  optionName: string | RegExp,
): Promise<void> {
  const trigger = page.locator(`#${inputId}`);
  await trigger.click();
  const listbox = page.locator("[cmdk-list]").last();
  await expect(listbox).toBeVisible();
  await listbox.getByRole("option", { name: optionName }).first().click();
  await expect(listbox).toBeHidden();
}

/**
 * Fills a free-text/custom Combobox input and dismisses its suggestion popover.
 */
export async function fillCustomCombobox(
  page: Page,
  inputId: string,
  value: string,
): Promise<void> {
  const trigger = page.locator(`#${inputId}`);
  await trigger.click();
  const cmdInput = page.locator("[cmdk-input]").last();
  await expect(cmdInput).toBeVisible();
  await cmdInput.fill(value);
  await cmdInput.press("Enter");
  await expect(cmdInput).toBeHidden();
}

/**
 * Ensures the currently signed-in admin holds the target role (e.g. STUDENT)
 * so role-switching assertions work deterministically on clean-slate DBs.
 */
export async function ensureCurrentPersonHasRole(
  page: Page,
  role: "STUDENT" | "FACULTY",
): Promise<void> {
  await page.evaluate(async (targetRole) => {
    const meRes = await fetch("/api/v1/persons/me", { credentials: "include" });
    if (!meRes.ok) return;
    const me = (await meRes.json()) as { id: string; roles: string[] };
    if (me.roles.includes(targetRole)) return;
    const csrfCookie = document.cookie
      .split("; ")
      .find((c) => c.startsWith("elearning_csrf="));
    const csrf = csrfCookie
      ? decodeURIComponent(csrfCookie.split("=")[1] ?? "")
      : "";
    const body =
      targetRole === "STUDENT"
        ? {
            role: targetRole,
            enrollment_number: "E2E-ADMIN-STU-01",
            employee_id: null,
          }
        : {
            role: targetRole,
            enrollment_number: null,
            employee_id: "E2E-ADMIN-FAC-01",
          };
    await fetch(`/api/v1/persons/${me.id}/roles`, {
      method: "POST",
      credentials: "include",
      headers: {
        "Content-Type": "application/json",
        "X-CSRF-Token": csrf,
      },
      body: JSON.stringify(body),
    });
  }, role);
  await page.reload();
}

/**
 * Reads the full UTF-8 text body of a Playwright Download stream.
 */
export async function readDownloadText(download: Download): Promise<string> {
  const stream = await download.createReadStream();
  if (!stream) {
    throw new Error("Download stream unavailable");
  }
  const chunks: Uint8Array[] = [];
  for await (const chunk of stream as AsyncIterable<Uint8Array | string>) {
    if (typeof chunk === "string") {
      chunks.push(new TextEncoder().encode(chunk));
    } else {
      chunks.push(chunk);
    }
  }
  const total = chunks.reduce((acc, c) => acc + c.byteLength, 0);
  const merged = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    merged.set(c, offset);
    offset += c.byteLength;
  }
  return new TextDecoder("utf-8", { ignoreBOM: true }).decode(merged);
}

/**
 * Formats a future local timestamp suitable for `<input type="datetime-local">`.
 */
export function futureLocalDateTime(minutesAhead: number): string {
  const d = new Date(Date.now() + minutesAhead * 60_000);
  const offset = d.getTimezoneOffset();
  return new Date(d.getTime() - offset * 60_000).toISOString().slice(0, 16);
}

/**
 * Reads the CSRF cookie token from the current page context.
 */
export async function readCsrfToken(page: Page): Promise<string> {
  return page.evaluate(() => {
    const csrfMatch = document.cookie.match(/elearning_csrf=([^;]+)/);
    return csrfMatch?.[1] ? decodeURIComponent(csrfMatch[1]) : "";
  });
}

/**
 * Waits for a specified number of animation frames plus a microtask settle barrier.
 * Replaces arbitrary `waitForTimeout` calls for layout/render assertions.
 */

/**
 * Ensures the Standard Engineering academic hierarchy is configured on a clean-slate DB.
 */
export async function ensureHierarchyConfigured(page: Page): Promise<void> {
  await page.evaluate(async () => {
    const res = await fetch("/api/v1/academic-hierarchy", {
      credentials: "include",
    });
    if (!res.ok) return;
    const data = (await res.json()) as { levels?: unknown[] };
    if (Array.isArray(data.levels) && data.levels.length > 0) return;
    const csrfCookie = document.cookie
      .split("; ")
      .find((c) => c.startsWith("elearning_csrf="));
    const csrf = csrfCookie
      ? decodeURIComponent(csrfCookie.split("=")[1] ?? "")
      : "";
    await fetch("/api/v1/academic-hierarchy", {
      method: "PUT",
      credentials: "include",
      headers: {
        "Content-Type": "application/json",
        "X-CSRF-Token": csrf,
      },
      body: JSON.stringify({
        levels: [
          {
            position: 1,
            key: "college",
            label: "College",
            is_required: true,
            tier_role: "STRUCTURAL",
          },
          {
            position: 2,
            key: "degree",
            label: "Degree",
            is_required: true,
            tier_role: "STRUCTURAL",
          },
          {
            position: 3,
            key: "branch",
            label: "Branch",
            is_required: false,
            tier_role: "STRUCTURAL",
          },
          {
            position: 4,
            key: "specialization",
            label: "Specialization",
            is_required: false,
            tier_role: "STRUCTURAL",
          },
          {
            position: 5,
            key: "batch",
            label: "Batch",
            is_required: true,
            tier_role: "INTAKE",
          },
          {
            position: 6,
            key: "semester",
            label: "Semester",
            is_required: false,
            tier_role: "TERM",
          },
          {
            position: 7,
            key: "division",
            label: "Division",
            is_required: false,
            tier_role: "STRUCTURAL",
          },
        ],
      }),
    });
  });
}

/**
 * Ensures at least `minCount` academic groups exist on a clean-slate DB so
 * multi-row selection and audit-log inspection assertions run deterministically.
 */
export async function ensureMinimumAcademicGroups(
  page: Page,
  minCount = 2,
): Promise<void> {
  await page.evaluate(async (targetCount) => {
    const listRes = await fetch("/api/v1/academic-groups?limit=10", {
      credentials: "include",
    });
    if (!listRes.ok) {
      throw new Error(`Failed to list academic groups: ${listRes.status}`);
    }
    const listData = (await listRes.json()) as { items?: unknown[] };
    const existing = Array.isArray(listData.items) ? listData.items.length : 0;
    if (existing >= targetCount) return;

    const csrfCookie = document.cookie
      .split("; ")
      .find((c) => c.startsWith("elearning_csrf="));
    const csrf = csrfCookie
      ? decodeURIComponent(csrfCookie.split("=")[1] ?? "")
      : "";

    const divisions = ["A", "B", "C", "D"];
    for (let i = existing; i < targetCount; i += 1) {
      const div = divisions[i % divisions.length] ?? String(i + 1);
      const createRes = await fetch("/api/v1/academic-groups", {
        method: "POST",
        credentials: "include",
        headers: {
          "Content-Type": "application/json",
          "X-CSRF-Token": csrf,
        },
        body: JSON.stringify({
          tiers: {
            college: "Engineering",
            degree: "B.Tech",
            batch: "2026",
            division: `${div}-${i + 1}`,
          },
          effective_from: "2026-01-01",
        }),
      });
      if (!createRes.ok) {
        throw new Error(
          `Failed to seed academic group ${i + 1}: ${createRes.status}`,
        );
      }
    }
  }, minCount);
}
