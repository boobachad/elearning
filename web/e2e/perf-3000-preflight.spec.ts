import { expect, type Page, test } from "@playwright/test";
import {
  ADMIN_EMAIL,
  ADMIN_PASSWORD,
  ensureHierarchyConfigured,
  fillCustomCombobox,
  signInWithPassword,
} from "./helpers/auth";
import { toUploadBuffer } from "./helpers/fixtures";

interface E2EPerfWindow extends Window {
  __e2eLongTasks?: number[];
  __e2eObserver?: PerformanceObserver;
}

async function settlePerformanceObserver(page: Page): Promise<number[]> {
  return page.evaluate(
    () =>
      new Promise<number[]>((resolve) => {
        requestAnimationFrame(() => {
          requestAnimationFrame(() => {
            const win: E2EPerfWindow = window;
            const records = win.__e2eObserver?.takeRecords() ?? [];
            for (const entry of records) {
              win.__e2eLongTasks?.push(entry.duration);
            }
            const durations = [...(win.__e2eLongTasks ?? [])];
            win.__e2eLongTasks = [];
            resolve(durations);
          });
        });
      }),
  );
}

test.describe("Performance gate: 3,000-row preflight under 4x CPU / 1.5 Mbps CDP throttle", () => {
  test("keeps Stage 3 render and tab-switch Long Tasks <= 100ms and table DOM nodes <= 1500", async ({
    page,
  }) => {
    test.setTimeout(180_000);

    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });
    await cdp.send("Network.enable");
    await cdp.send("Network.emulateNetworkConditions", {
      offline: false,
      latency: 100,
      downloadThroughput: (1.5 * 1024 * 1024) / 8,
      uploadThroughput: (1.5 * 1024 * 1024) / 8,
    });

    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await ensureHierarchyConfigured(page);

    await page.goto("/imports");
    await expect(
      page.getByRole("heading", { name: "Bulk imports" }),
    ).toBeVisible();

    const studentTemplateBtn = page.getByRole("button", {
      name: /Student Onboarding/i,
    });
    if (await studentTemplateBtn.isVisible()) {
      await studentTemplateBtn.click();
    }
    const defaultTierInputs = page.locator('[id^="imports-default-tier-"]');
    await expect(defaultTierInputs.first()).toBeVisible();
    const tierCount = await defaultTierInputs.count();
    const defaultsByKey: Record<string, string> = {
      college: "LIT",
      institute: "LIT",
      degree: "B.Tech",
      branch: "CSE",
      specialization: "Core",
      batch: "2026-2030",
      semester: "S1",
      term: "S1",
      division: "A",
    };
    for (let i = 0; i < tierCount; i++) {
      const id = (await defaultTierInputs.nth(i).getAttribute("id")) ?? "";
      const key = id.replace("imports-default-tier-", "");
      await fillCustomCombobox(page, id, defaultsByKey[key] ?? `Val-${i}`);
    }

    const rows3000 = ["name,email,enrollment_number"];
    for (let i = 1; i <= 3000; i++) {
      rows3000.push(`Perf Student ${i},perf${i}@lit.edu,PERF26${i}`);
    }
    await page.locator("#csv-file-input").setInputFiles({
      name: "onboard_3000.csv",
      mimeType: "text/csv",
      buffer: toUploadBuffer(rows3000.join("\n")),
    });

    await page.evaluate(() => {
      const win: E2EPerfWindow = window;
      win.__e2eLongTasks = [];
      win.__e2eObserver?.disconnect();
      const observer = new PerformanceObserver((list) => {
        for (const entry of list.getEntries()) {
          win.__e2eLongTasks?.push(entry.duration);
        }
      });
      observer.observe({ entryTypes: ["longtask"] });
      win.__e2eObserver = observer;
    });

    const preflightRespPromise = page.waitForResponse(
      (res) =>
        res.url().includes("/api/v1/imports/preflight") &&
        res.request().method() === "POST",
    );
    await page.getByRole("button", { name: "Run preflight" }).click();
    await preflightRespPromise;

    await expect(
      page.getByRole("heading", { name: /Review preflight/i }),
    ).toBeVisible();
    await expect(page.getByText("Total: 3000")).toBeVisible();
    await expect(
      page.getByText(/Preview truncated for responsiveness/),
    ).toBeVisible();

    // Settle via requestAnimationFrame + PerformanceObserver.takeRecords() barrier
    const stage3Durations = await settlePerformanceObserver(page);
    const stage3RenderLongTask =
      stage3Durations.length > 0 ? Math.max(...stage3Durations) : 0;
    expect(stage3RenderLongTask).toBeLessThanOrEqual(100);

    const domTableNodes = await page.evaluate(
      () => document.querySelectorAll("table *").length,
    );
    expect(domTableNodes).toBeLessThanOrEqual(1500);

    // Measure Stage 3 filter switch under 4x CPU throttle with 50-row pagination
    await page.getByRole("tab", { name: /^Valid \(3000\)/ }).click();
    const tabDurations = await settlePerformanceObserver(page);
    const tabSwitchLongTask =
      tabDurations.length > 0 ? Math.max(...tabDurations) : 0;
    await page.evaluate(() => {
      const win: E2EPerfWindow = window;
      win.__e2eObserver?.disconnect();
    });
    expect(tabSwitchLongTask).toBeLessThanOrEqual(100);
  });
});
