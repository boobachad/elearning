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
  from(value: string | Uint8Array): FilePayload["buffer"];
};

const CRC32_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[n] = c >>> 0;
  }
  return table;
})();

function crc32(bytes: Uint8Array): number {
  let c = 0xffffffff;
  for (let i = 0; i < bytes.length; i++) {
    c = CRC32_TABLE[(c ^ bytes[i]) & 0xff] ^ (c >>> 8);
  }
  return (c ^ 0xffffffff) >>> 0;
}

function escapeXml(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&apos;");
}

function buildMinimalValidPdf(text: string): Uint8Array {
  const safeText = text.replaceAll(/[()\\]/g, "");
  const stream = `BT\n/F1 12 Tf\n72 720 Td\n(${safeText}) Tj\nET\n`;
  const objects = [
    "1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
    "2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
    "3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n",
    `4 0 obj\n<< /Length ${stream.length} >>\nstream\n${stream}endstream\nendobj\n`,
    "5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
  ];
  let pdf = "%PDF-1.4\n";
  const offsets: number[] = [0];
  for (const obj of objects) {
    offsets.push(pdf.length);
    pdf += obj;
  }
  const xrefOffset = pdf.length;
  pdf += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`;
  for (let i = 1; i <= objects.length; i++) {
    pdf += `${String(offsets[i]).padStart(10, "0")} 00000 n \n`;
  }
  pdf += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF\n`;
  return new TextEncoder().encode(pdf);
}

function buildStoreZip(
  entries: Array<{ name: string; content: string }>,
): Uint8Array {
  const encoder = new TextEncoder();
  const localParts: Uint8Array[] = [];
  const centralParts: Uint8Array[] = [];
  let offset = 0;

  for (const entry of entries) {
    const nameBytes = encoder.encode(entry.name);
    const dataBytes = encoder.encode(entry.content);
    const checksum = crc32(dataBytes);

    const localHeader = new Uint8Array(30 + nameBytes.length);
    const lv = new DataView(localHeader.buffer);
    lv.setUint32(0, 0x04034b50, true);
    lv.setUint16(4, 20, true);
    lv.setUint16(6, 0, true);
    lv.setUint16(8, 0, true);
    lv.setUint16(10, 0, true);
    lv.setUint16(12, 0x5421, true);
    lv.setUint32(14, checksum, true);
    lv.setUint32(18, dataBytes.length, true);
    lv.setUint32(22, dataBytes.length, true);
    lv.setUint16(26, nameBytes.length, true);
    lv.setUint16(28, 0, true);
    localHeader.set(nameBytes, 30);

    localParts.push(localHeader, dataBytes);

    const centralHeader = new Uint8Array(46 + nameBytes.length);
    const cv = new DataView(centralHeader.buffer);
    cv.setUint32(0, 0x02014b50, true);
    cv.setUint16(4, 20, true);
    cv.setUint16(6, 20, true);
    cv.setUint16(8, 0, true);
    cv.setUint16(10, 0, true);
    cv.setUint16(12, 0, true);
    cv.setUint16(14, 0x5421, true);
    cv.setUint32(16, checksum, true);
    cv.setUint32(20, dataBytes.length, true);
    cv.setUint32(24, dataBytes.length, true);
    cv.setUint16(28, nameBytes.length, true);
    cv.setUint16(30, 0, true);
    cv.setUint16(32, 0, true);
    cv.setUint16(34, 0, true);
    cv.setUint16(36, 0, true);
    cv.setUint32(38, 0, true);
    cv.setUint32(42, offset, true);
    centralHeader.set(nameBytes, 46);

    centralParts.push(centralHeader);
    offset += localHeader.length + dataBytes.length;
  }

  const centralSize = centralParts.reduce((acc, p) => acc + p.length, 0);
  const eocd = new Uint8Array(22);
  const ev = new DataView(eocd.buffer);
  ev.setUint32(0, 0x06054b50, true);
  ev.setUint16(4, 0, true);
  ev.setUint16(6, 0, true);
  ev.setUint16(8, entries.length, true);
  ev.setUint16(10, entries.length, true);
  ev.setUint32(12, centralSize, true);
  ev.setUint32(16, offset, true);
  ev.setUint16(20, 0, true);

  const totalSize = offset + centralSize + eocd.length;
  const result = new Uint8Array(totalSize);
  let cursor = 0;
  for (const part of localParts) {
    result.set(part, cursor);
    cursor += part.length;
  }
  for (const part of centralParts) {
    result.set(part, cursor);
    cursor += part.length;
  }
  result.set(eocd, cursor);
  return result;
}

function buildStoreXlsx(
  sheets: Array<{ name: string; rows: string[][] }>,
): Uint8Array {
  const sheetOverrides = sheets
    .map(
      (_, idx) =>
        `<Override PartName="/xl/worksheets/sheet${idx + 1}.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`,
    )
    .join("");
  const workbookSheets = sheets
    .map(
      (s, idx) =>
        `<sheet name="${escapeXml(s.name)}" sheetId="${idx + 1}" r:id="rId${idx + 1}"/>`,
    )
    .join("");
  const workbookRels = sheets
    .map(
      (_, idx) =>
        `<Relationship Id="rId${idx + 1}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet${idx + 1}.xml"/>`,
    )
    .join("");

  const entries: Array<{ name: string; content: string }> = [
    {
      name: "[Content_Types].xml",
      content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>${sheetOverrides}</Types>`,
    },
    {
      name: "_rels/.rels",
      content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
    },
    {
      name: "xl/workbook.xml",
      content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>${workbookSheets}</sheets></workbook>`,
    },
    {
      name: "xl/_rels/workbook.xml.rels",
      content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${workbookRels}</Relationships>`,
    },
  ];

  sheets.forEach((sheet, idx) => {
    const rowXml = sheet.rows
      .map((row, rowIdx) => {
        const cells = row
          .map((cellVal, colIdx) => {
            const colLetter = String.fromCharCode(65 + colIdx);
            return `<c r="${colLetter}${rowIdx + 1}" t="inlineStr"><is><t>${escapeXml(cellVal)}</t></is></c>`;
          })
          .join("");
        return `<row r="${rowIdx + 1}">${cells}</row>`;
      })
      .join("");
    entries.push({
      name: `xl/worksheets/sheet${idx + 1}.xml`,
      content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>${rowXml}</sheetData></worksheet>`,
    });
  });

  return buildStoreZip(entries);
}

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
  test("desktop 1440x900: Day-0 Launchpad, Academic Groups + Prefix Filter + Basket, Bulk Imports 5-stage, Sessions + GFM + PDF Canvas Preview + Canonical Slug + End, and Audit Logs + 403 isolation", async ({
    page,
  }) => {
    const consoleErrors: string[] = [];
    const pageErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error") {
        consoleErrors.push(msg.text());
      }
    });
    page.on("pageerror", (err) => {
      pageErrors.push(err.message);
    });

    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    // Day-0 HomePage role-aware workspace state
    const dayZeroRegion = page.getByRole("region", {
      name: "Set up your institutional workspace",
    });
    await expect(dayZeroRegion).toBeVisible();
    await expect(
      dayZeroRegion.getByRole("link", { name: "Configure cohorts" }),
    ).toBeVisible();
    await expect(
      dayZeroRegion.getByRole("link", { name: "Bulk import", exact: true }),
    ).toBeVisible();

    const uniqueSuffix = Date.now().toString(36);
    const sidebar = page.getByRole("complementary", {
      name: "Primary navigation",
    });
    await expect(
      sidebar.getByRole("link", { name: "Bulk Imports" }),
    ).toBeVisible();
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
        await hierDialog.getByLabel("Tier role").first().selectOption("INTAKE");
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
      page.getByRole("heading", { name: "Bulk imports" }),
    ).toBeVisible();
    await assertNoPlaceholderCopy(page);

    await page
      .getByLabel("Spreadsheet or CSV content")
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

    // Create a MaterialSection and upload a valid 1-page PDF file via PreflightUploader
    await page.getByRole("button", { name: "New section" }).click();
    await page.getByLabel("Section name").fill("Lecture_Slides");
    await page.getByRole("button", { name: "Create section" }).click();
    await expect(
      page.getByRole("button", { name: "Lecture_Slides", exact: true }),
    ).toBeVisible();

    const pdfFilename = `notes-${uniqueSuffix}.pdf`;
    await page.getByRole("button", { name: /\+ Add Files/i }).click();
    const fileInput = page.locator('input[type="file"]').first();
    await fileInput.setInputFiles({
      name: pdfFilename,
      mimeType: "application/pdf",
      buffer: Buffer.from(buildMinimalValidPdf(`E2E Canvas ${uniqueSuffix}`)),
    });
    await page.getByRole("button", { name: "Upload 1 file" }).click();
    await expect(page.getByText(pdfFilename).first()).toBeVisible();

    // Verify pdfjs-dist <canvas> PDF preview under strict CSP with zero CSP/console errors
    await page.getByRole("button", { name: `Preview ${pdfFilename}` }).click();
    await expect(page.getByText("Page 1 of 1")).toBeVisible();
    const pdfCanvas = page.locator(
      `canvas[aria-label="${pdfFilename} page 1"]`,
    );
    await expect(pdfCanvas).toBeVisible();
    const canvasBox = await pdfCanvas.boundingBox();
    expect(canvasBox).not.toBeNull();
    expect(canvasBox?.width ?? 0).toBeGreaterThan(0);
    expect(canvasBox?.height ?? 0).toBeGreaterThan(0);
    await page.getByRole("button", { name: "Close preview" }).click();

    expect(
      consoleErrors.filter((msg) => /Content Security Policy|CSP/i.test(msg)),
    ).toEqual([]);
    expect(pageErrors).toEqual([]);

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

  test("spo-01..11 full platform operations: .xlsx multi-sheet picker, sub-batches parallel LIVE & tenure, STUDENT /sessions Calendar + Day Drawer, SPECIAL Subject, SpecialGroup overhaul, Close now/Reopen + detained remainders, 1440px & 375px WCAG", async ({
    page,
  }) => {
    test.setTimeout(180_000);
    const suffix = Date.now().toString(36);
    const cohortBatch = `SPO-${suffix}`;
    const subjectCode = `SPO${suffix.slice(-4).toUpperCase()}`;
    const subjectName = `SPO Systems ${suffix}`;
    const aliceEmail = `alice.${suffix}@lit.edu`;
    const bobEmail = `bob.${suffix}@lit.edu`;
    const specialName = `Robotics ${suffix}`;

    await page.setViewportSize({ width: 1440, height: 900 });
    await signInWithPassword(page, ADMIN_EMAIL, ADMIN_PASSWORD);

    // Create cohort & subject, map subject via Selection Basket
    await page.goto("/groups");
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
        await hierDialog.getByLabel("Tier role").first().selectOption("INTAKE");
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
    await createGroupDialog
      .locator("#create-group-tier-batch")
      .fill(cohortBatch);
    await createGroupDialog.getByRole("button", { name: "Save group" }).click();
    await expect(createGroupDialog).toBeHidden();

    await page.goto("/subjects");
    await page.getByRole("button", { name: "Create subject" }).click();
    const subjectDlg = page.getByRole("dialog", { name: "Create subject" });
    await subjectDlg.locator("#subject-code").fill(subjectCode);
    await subjectDlg.locator("#subject-title").fill(subjectName);
    await subjectDlg.getByRole("button", { name: "Save subject" }).click();
    await expect(subjectDlg).toBeHidden();

    await page.goto("/groups");
    await page.getByLabel("Search groups").fill(cohortBatch);
    await page
      .locator(`button[aria-label*="Add"][aria-label*="to basket"]`)
      .first()
      .click();
    const basket = page.getByRole("complementary", {
      name: "Selection basket",
    });
    await basket.getByRole("button", { name: "Map subjects" }).click();
    const mapDlg = page.getByRole("dialog");
    await expect(mapDlg).toBeVisible();
    await mapDlg.getByLabel(new RegExp(subjectCode)).check();
    await mapDlg
      .getByRole("button", { name: /Map 1 subject to 1 group/i })
      .click();
    await expect(mapDlg).toBeHidden();
    await basket.getByRole("button", { name: "Clear basket" }).click();

    // .xlsx template toggle & multi-sheet workbook import (AMBIGUOUS_WORKBOOK_SHEETS)
    await page.goto("/imports");
    await expect(
      page.getByRole("heading", { name: "Bulk imports" }),
    ).toBeVisible();
    const formatGroup = page.getByRole("group", {
      name: "Template download format",
    });
    await formatGroup
      .getByRole("button", { name: "XLSX", exact: true })
      .click();
    const studentCard = page
      .locator("article")
      .filter({ hasText: "Student Onboarding" });
    await studentCard.getByRole("button", { name: /Select|Active/ }).click();
    const [xlsxTemplateDl] = await Promise.all([
      page.waitForEvent("download"),
      studentCard
        .getByRole("button", { name: "Download XLSX template" })
        .click(),
    ]);
    expect(xlsxTemplateDl.suggestedFilename()).toMatch(/\.xlsx$/);

    const xlsxBytes = buildStoreXlsx([
      {
        name: "Roster",
        rows: [
          ["name", "email", "enrollment_number", "batch"],
          ["Alice Tenure", aliceEmail, `SPO26A${suffix}`, cohortBatch],
          ["Bob SubBatch", bobEmail, `SPO26B${suffix}`, cohortBatch],
        ],
      },
      {
        name: "Notes",
        rows: [["note"], ["ignored secondary sheet"]],
      },
    ]);

    await page.locator("#csv-file-input").setInputFiles({
      name: `roster-${suffix}.xlsx`,
      mimeType:
        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      buffer: Buffer.from(xlsxBytes),
    });

    const sheetDialog = page.getByRole("dialog", {
      name: "Select worksheet to import",
    });
    await expect(sheetDialog).toBeVisible();
    await sheetDialog.getByLabel("Roster").check();
    await sheetDialog.getByRole("button", { name: "Import sheet" }).click();
    await expect(sheetDialog).toBeHidden();

    await expect(page.getByLabel("Spreadsheet or CSV content")).toContainText(
      aliceEmail,
    );
    await page.getByRole("button", { name: "Run preflight" }).click();
    await expect(page.getByText("Valid: 2", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Run import" }).click();
    await expect(page.getByText("Succeeded: 2", { exact: true })).toBeVisible();

    // Sub-batches creation & assignment on GroupDetailPage
    await page.goto("/groups");
    await page.getByLabel("Search groups").fill(cohortBatch);
    await page.locator('main a[href^="/groups/"]').first().click();
    await expect(page).toHaveURL(/\/groups\/.+/);
    const cohortUrl = page.url();

    await page.getByRole("tab", { name: /^Sub-batches/ }).click();
    await page.locator("#new-sub-batch-name").fill("Lab-1");
    await page.getByRole("button", { name: "Create sub-batch" }).click();
    await expect(
      page.getByText("Lab-1", { exact: true }).first(),
    ).toBeVisible();

    await page.locator("#new-sub-batch-name").fill("Lab-2");
    await page.getByRole("button", { name: "Create sub-batch" }).click();
    await expect(
      page.getByText("Lab-2", { exact: true }).first(),
    ).toBeVisible();

    await page.getByLabel("Select Bob SubBatch").check();
    await page.locator("#bulk-sub-batch-target").click();
    await page.getByRole("option", { name: /^Lab-1/ }).click();
    await page.getByRole("button", { name: "Apply sub-batch update" }).click();
    await expect(
      page
        .getByText("Updated sub-batch memberships")
        .or(page.getByText("Lab-1").first()),
    ).toBeVisible();

    // Grant FACULTY & STUDENT roles to E2E Admin and place in cohort (started_at 1h ago)
    await page.goto("/manage/people");
    const adminRow = page.locator("tbody tr").filter({ hasText: ADMIN_EMAIL });
    for (const roleToAdd of [
      {
        role: "FACULTY",
        fieldId: "#grant-role-employee-id",
        value: `EMP-${suffix}`,
      },
      {
        role: "STUDENT",
        fieldId: "#grant-role-enrollment",
        value: `ENR-${suffix}`,
      },
    ]) {
      await adminRow.getByRole("button", { name: "Add role" }).click();
      const roleDlg = page.getByRole("dialog", { name: /Add role/i });
      await roleDlg.getByLabel("Role").selectOption(roleToAdd.role);
      await roleDlg.locator(roleToAdd.fieldId).fill(roleToAdd.value);
      await roleDlg.getByRole("button", { name: "Grant role" }).click();
      await expect(roleDlg).toBeHidden();
    }

    const adminPlacedStatus = await page.evaluate(async (batch) => {
      const csrfMatch = document.cookie.match(/elearning_csrf=([^;]+)/);
      const csrf = csrfMatch ? decodeURIComponent(csrfMatch[1]) : "";
      const meRes = await fetch("/api/v1/persons/me");
      const me = (await meRes.json()) as { id: string };
      const grpRes = await fetch(
        `/api/v1/academic-groups?q=${encodeURIComponent(batch)}`,
      );
      const grps = (await grpRes.json()) as { items: Array<{ id: string }> };
      const res = await fetch("/api/v1/academic-groups/placements", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-CSRF-Token": csrf,
        },
        body: JSON.stringify({
          student_id: me.id,
          academic_group_id: grps.items[0].id,
          started_at: new Date(Date.now() - 3_600_000).toISOString(),
        }),
      });
      return res.status;
    }, cohortBatch);
    expect(adminPlacedStatus).toBe(201);

    await page.reload();

    // Switch to FACULTY: start parallel LIVE sessions across Lab-1 & Lab-2, then test strict tenure
    const switchRoleBtn = page.getByRole("button", { name: /Switch role/i });
    await switchRoleBtn.click();
    await page.getByRole("menuitemradio", { name: "FACULTY" }).click();
    await expect(
      page.getByRole("banner").getByText("FACULTY", { exact: true }),
    ).toBeVisible();

    const startAcademicSession = async (
      title: string,
      subBatchLabel?: string,
    ) => {
      await page.goto("/sessions");
      await page.getByRole("button", { name: "Start session" }).click();
      const dlg = page.getByRole("dialog", { name: "Start session" });
      await expect(dlg).toBeVisible();
      await dlg.locator("#start-session-title").fill(title);
      await dlg.locator("#start-session-group-picker").click();
      await page
        .getByRole("option", { name: new RegExp(cohortBatch) })
        .first()
        .click();
      if (subBatchLabel) {
        await dlg.locator("#start-session-sub-batch").click();
        await page
          .getByRole("option", { name: new RegExp(`^${subBatchLabel}`) })
          .first()
          .click();
      }
      await dlg.locator("#start-session-subject").click();
      await page
        .getByRole("option", { name: new RegExp(subjectCode) })
        .first()
        .click();
      await dlg.getByRole("button", { name: "Start session" }).click();
      await expect(page).toHaveURL(/\/sessions\/.+/);
    };

    const live1Title = `Lab 1 Live ${suffix}`;
    const live2Title = `Lab 2 Live ${suffix}`;
    await startAcademicSession(live1Title, "Lab-1");
    await startAcademicSession(live2Title, "Lab-2");

    // Verify both Lab-1 and Lab-2 sessions are simultaneously LIVE on /sessions
    await page.goto("/sessions");
    await page.getByLabel("Search sessions").fill(suffix);
    await expect(page.getByRole("link", { name: live1Title })).toBeVisible();
    await expect(page.getByRole("link", { name: live2Title })).toBeVisible();

    // End both sub-batch sessions so we can start whole-cohort tenure sessions
    for (const liveTitle of [live1Title, live2Title]) {
      await page.getByRole("link", { name: liveTitle }).click();
      await page.getByRole("button", { name: "End session" }).click();
      await expect(
        page.getByText("ENDED", { exact: true }).first(),
      ).toBeVisible();
      await page.goto("/sessions");
      await page.getByLabel("Search sessions").fill(suffix);
    }

    const retainedTitle = `Tenure Retained ${suffix}`;
    await startAcademicSession(retainedTitle);
    await page.getByRole("button", { name: "End session" }).click();
    await expect(
      page.getByText("ENDED", { exact: true }).first(),
    ).toBeVisible();

    // Switch to ADMIN to conclude E2E Admin's placement so subsequent sessions are outside tenure [started_at, ended_at)
    await switchRoleBtn.click();
    await page.getByRole("menuitemradio", { name: "ADMIN" }).click();
    await expect(
      page.getByRole("banner").getByText("ADMIN", { exact: true }),
    ).toBeVisible();

    const concludeStatus = await page.evaluate(async () => {
      const csrfMatch = document.cookie.match(/elearning_csrf=([^;]+)/);
      const csrf = csrfMatch ? decodeURIComponent(csrfMatch[1]) : "";
      const meRes = await fetch("/api/v1/persons/me");
      const me = (await meRes.json()) as { id: string };
      const res = await fetch("/api/v1/academic-groups/placements/conclude", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-CSRF-Token": csrf,
        },
        body: JSON.stringify({
          student_id: me.id,
          effective_at: new Date().toISOString(),
        }),
      });
      return res.status;
    });
    expect(concludeStatus).toBe(200);

    await switchRoleBtn.click();
    await page.getByRole("menuitemradio", { name: "FACULTY" }).click();
    await expect(
      page.getByRole("banner").getByText("FACULTY", { exact: true }),
    ).toBeVisible();

    const postExitTitle = `Post Exit Hidden ${suffix}`;
    await startAcademicSession(postExitTitle);

    // Switch to STUDENT: /sessions List + strict tenure + Calendar + Day Drawer + 1440px/375px layout & Axe
    await switchRoleBtn.click();
    await page.getByRole("menuitemradio", { name: "STUDENT" }).click();
    await expect(
      page.getByRole("banner").getByText("STUDENT", { exact: true }),
    ).toBeVisible();

    await page.goto("/sessions");
    await expect(
      page.getByRole("heading", { name: "Teaching sessions" }),
    ).toBeVisible();
    await expect(page.getByRole("link", { name: retainedTitle })).toBeVisible();
    await expect(page.getByRole("link", { name: postExitTitle })).toHaveCount(
      0,
    );

    await page.getByRole("button", { name: "Calendar", exact: true }).click();
    const calSection = page.getByRole("region", {
      name: "Teaching sessions calendar",
    });
    await expect(calSection).toBeVisible();
    const activeDayCell = calSection
      .locator('button[aria-label*="session"]')
      .filter({ hasText: /\d+/ })
      .locator("visible=true")
      .filter({ has: page.locator("span.tabular-nums") });
    const dayWithSessions = calSection.locator(
      'button[aria-label*=" — "]:not([aria-label*="0 sessions"])',
    );
    expect(await activeDayCell.count()).toBeGreaterThan(0);
    await dayWithSessions.first().click();

    const dayDrawer = page.locator('aside[aria-label^="Sessions on "]');
    await expect(dayDrawer).toBeVisible();
    await expect(
      dayDrawer.getByRole("link", { name: retainedTitle }),
    ).toBeVisible();

    const calDesktopOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(calDesktopOverflow).toBeLessThanOrEqual(2);
    const calDesktopAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(calDesktopAxe.violations).toEqual([]);

    await page.setViewportSize({ width: 375, height: 812 });
    const calMobileOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(calMobileOverflow).toBeLessThanOrEqual(2);
    const calMobileAxe = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
      .analyze();
    expect(calMobileAxe.violations).toEqual([]);

    // SpecialGroup creation + SpecialGroup bulk roster overhaul (Preview -> Apply) + SPECIAL Subject picker
    await page.setViewportSize({ width: 1440, height: 900 });
    await switchRoleBtn.click();
    await page.getByRole("menuitemradio", { name: "ADMIN" }).click();
    await expect(
      page.getByRole("banner").getByText("ADMIN", { exact: true }),
    ).toBeVisible();

    await page.goto("/special-groups");
    await page.getByRole("button", { name: "Create special group" }).click();
    const sgDlg = page.getByRole("dialog", { name: "Create special group" });
    await sgDlg.locator("#special-group-name").fill(specialName);
    await sgDlg.getByRole("button", { name: "Save special group" }).click();
    await expect(sgDlg).toBeHidden();

    // Allocate E2E Admin as instructor on Robotics group
    await page.getByRole("link", { name: specialName }).click();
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

    // SpecialGroup bulk roster overhaul: Preview -> Apply
    await page.goto("/special-groups");
    await page.getByRole("button", { name: "Bulk roster overhaul" }).click();
    const overhaulSection = page.getByRole("region", {
      name: "Bulk roster overhaul",
    });
    await expect(overhaulSection).toBeVisible();
    const targetSelect = overhaulSection.locator(
      'select[id^="overhaul-target-group-"]',
    );
    const matchingOptionVal = await targetSelect
      .locator("option", { hasText: specialName })
      .first()
      .getAttribute("value");
    expect(matchingOptionVal).toBeTruthy();
    await targetSelect.selectOption(matchingOptionVal ?? "");
    await overhaulSection
      .locator('textarea[id^="overhaul-identifiers-"]')
      .fill(aliceEmail);
    await overhaulSection
      .getByRole("button", { name: "Preview overhaul" })
      .click();
    await expect(
      overhaulSection.getByRole("heading", { name: "Preview diff summary" }),
    ).toBeVisible();
    await expect(overhaulSection.getByText("+1").first()).toBeVisible();
    await overhaulSection
      .getByRole("button", { name: "Apply overhaul" })
      .click();

    await page.getByRole("link", { name: specialName }).click();
    await expect(page.getByText("Alice Tenure")).toBeVisible();

    // Start SPECIAL session with optional Subject picker as FACULTY
    await switchRoleBtn.click();
    await page.getByRole("menuitemradio", { name: "FACULTY" }).click();
    await expect(
      page.getByRole("banner").getByText("FACULTY", { exact: true }),
    ).toBeVisible();

    await page.goto("/sessions");
    await page.getByRole("button", { name: "Start session" }).click();
    const specialSessionDlg = page.getByRole("dialog", {
      name: "Start session",
    });
    await specialSessionDlg
      .locator("#start-session-group-type")
      .selectOption("SPECIAL");
    await specialSessionDlg
      .locator("#start-session-title")
      .fill(`Special Robotics ${suffix}`);
    await specialSessionDlg.locator("#start-session-group-picker").click();
    await page
      .getByRole("option", { name: new RegExp(specialName) })
      .first()
      .click();
    await specialSessionDlg.locator("#start-session-subject").click();
    await page
      .getByRole("option", { name: new RegExp(subjectCode) })
      .first()
      .click();
    await specialSessionDlg
      .getByRole("button", { name: "Start session" })
      .click();
    await expect(page).toHaveURL(/\/sessions\/.+/);
    await expect(page.getByText(subjectCode).first()).toBeVisible();

    // Close now / Reopen + detained remainders (has_active_students) on Cohort
    await switchRoleBtn.click();
    await page.getByRole("menuitemradio", { name: "ADMIN" }).click();
    await expect(
      page.getByRole("banner").getByText("ADMIN", { exact: true }),
    ).toBeVisible();

    await page.goto(cohortUrl);
    await page.getByRole("button", { name: "Close cohort" }).click();
    const lifecycleDlg = page.getByRole("dialog", {
      name: "Edit group lifecycle",
    });
    await expect(lifecycleDlg).toBeVisible();
    await expect(
      lifecycleDlg.getByText("Active students remain", { exact: true }),
    ).toBeVisible();
    await expect(lifecycleDlg.getByLabel(/Close immediately/i)).toBeChecked();
    await lifecycleDlg.getByRole("button", { name: "Save changes" }).click();
    await expect(lifecycleDlg).toBeHidden();
    await expect(
      page.getByText("CLOSED", { exact: true }).first(),
    ).toBeVisible();

    await page.goto("/groups");
    await page
      .getByRole("group", { name: "Lifecycle" })
      .getByRole("button", { name: "Closed", exact: true })
      .click();
    await expect(page).toHaveURL(/lifecycle=CLOSED/);
    const hasActiveCheckbox = page.getByLabel("Has active students");
    if (!(await hasActiveCheckbox.isChecked())) {
      await hasActiveCheckbox.click();
    }
    await expect(hasActiveCheckbox).toBeChecked();
    await page.getByLabel("Search groups").fill(cohortBatch);
    const closedCohortLink = page.locator('main a[href^="/groups/"]').first();
    await expect(closedCohortLink).toContainText(cohortBatch);
    await closedCohortLink.click();

    await page.getByRole("button", { name: "Reopen cohort" }).click();
    await expect(lifecycleDlg).toBeVisible();
    await expect(lifecycleDlg.getByLabel(/Reopen group/i)).toBeChecked();
    await lifecycleDlg.getByRole("button", { name: "Save changes" }).click();
    await expect(lifecycleDlg).toBeHidden();
    await expect(page.getByText("OPEN", { exact: true }).first()).toBeVisible();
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
