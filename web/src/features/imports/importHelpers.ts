import type {
  AcademicHierarchyLevel,
  CsvOperation,
  ImportExecuteRowStatus,
  ImportPreflightRowStatus,
  TierValueMap,
} from "@/api/client";
import type { components } from "@/api/schema";
import { NONE_TIER_VALUE } from "@/lib/academicGroups";

export type ImportDefaults = components["schemas"]["ImportDefaults"];

export const IMPORT_RESULTS_PAGE_SIZE = 50;

export const VALID_OPERATIONS: ReadonlySet<CsvOperation> = new Set([
  "ACADEMIC_GROUP_CREATE",
  "STUDENT_ONBOARDING",
  "PROGRESSION",
  "CORRECTION",
  "STUDENT_CONCLUDE",
  "SUB_BATCH_ASSIGNMENT",
  "SUBJECT_CONTEXT_ASSIGNMENT",
  "SPECIAL_GROUP_MEMBERSHIP",
  "EMPLOYEE_ONBOARDING",
]);

export type ImportTabKey = "day0" | "term" | "exits";

export interface ImportTabDef {
  key: ImportTabKey;
  label: string;
  operations: readonly CsvOperation[];
}

export const IMPORT_TABS: readonly ImportTabDef[] = [
  {
    key: "day0",
    label: "Day-0 Setup",
    operations: [
      "ACADEMIC_GROUP_CREATE",
      "STUDENT_ONBOARDING",
      "EMPLOYEE_ONBOARDING",
    ],
  },
  {
    key: "term",
    label: "Term Operations",
    operations: [
      "PROGRESSION",
      "SUB_BATCH_ASSIGNMENT",
      "SUBJECT_CONTEXT_ASSIGNMENT",
      "SPECIAL_GROUP_MEMBERSHIP",
    ],
  },
  {
    key: "exits",
    label: "Corrections & Exits",
    operations: ["CORRECTION", "STUDENT_CONCLUDE"],
  },
];

export type SubjectAssignmentMode = "basket" | "inline";
export type PreflightFilter = "ALL" | ImportPreflightRowStatus;
export type ExecuteFilter = "ALL" | ImportExecuteRowStatus;

export interface BatchDefaultsState {
  startedAt: string;
  effectiveAt: string;
  effectiveFrom: string;
  effectiveTo: string;
}

export const EMPTY_BATCH_DEFAULTS: BatchDefaultsState = {
  startedAt: "",
  effectiveAt: "",
  effectiveFrom: "",
  effectiveTo: "",
};

export interface FileCsvMeta {
  name: string;
  sizeBytes: number;
  lineCount: number;
  headerRow: string;
  sampleLines: string[];
}

/** Scans an uploaded CSV payload linearly without allocating per-row arrays, returning header + 5-row sample. */
export function extractFileCsvMetadata(
  name: string,
  sizeBytes: number,
  rawText: string,
): FileCsvMeta {
  const sampleLines: string[] = [];
  let lineCount = 0;
  let headerRow = "";
  let pos = rawText.startsWith("\uFEFF") ? 1 : 0;
  const len = rawText.length;

  while (pos < len) {
    const nextNl = rawText.indexOf("\n", pos);
    const end = nextNl === -1 ? len : nextNl;
    const line =
      end > pos && rawText.charCodeAt(end - 1) === 13
        ? rawText.slice(pos, end - 1)
        : rawText.slice(pos, end);
    if (line.trim().length > 0) {
      if (lineCount === 0) {
        headerRow = line;
      }
      if (sampleLines.length < 6) {
        sampleLines.push(line);
      }
      lineCount += 1;
    }
    if (nextNl === -1) {
      break;
    }
    pos = nextNl + 1;
  }

  return {
    name,
    sizeBytes,
    lineCount,
    headerRow,
    sampleLines,
  };
}

export const KNOWN_NON_TIER_HEADERS: ReadonlySet<string> = new Set([
  "name",
  "email",
  "phone",
  "enrollment_number",
  "employee_id",
  "role",
  "started_at",
  "effective_at",
  "effective_from",
  "effective_to",
  "sub_batch",
  "subject_code",
  "subject_name",
  "group_anchor_id",
  "special_group_anchor_id",
]);

const AUTO_IGNORE_NORMALIZED: ReadonlySet<string> = new Set([
  "srno",
  "sno",
  "serialno",
  "serialnumber",
  "slno",
  "errorcode",
  "errormessage",
]);

const HEADER_ALIASES: Record<string, string> = {
  rollno: "enrollment_number",
  rollnumber: "enrollment_number",
  regno: "enrollment_number",
  regnumber: "enrollment_number",
  registrationno: "enrollment_number",
  registrationnumber: "enrollment_number",
  enrolno: "enrollment_number",
  enrolmentno: "enrollment_number",
  enrollmentno: "enrollment_number",
  studentname: "name",
  fullname: "name",
  employeename: "name",
  mail: "email",
  emailaddress: "email",
  emailid: "email",
  studentemail: "email",
  phoneno: "phone",
  phonenumber: "phone",
  mobile: "phone",
  mobileno: "phone",
  mobilenumber: "phone",
  contact: "phone",
  contactno: "phone",
  empid: "employee_id",
  staffid: "employee_id",
  facultyid: "employee_id",
  groupanchor: "group_anchor_id",
  anchorid: "group_anchor_id",
  cohortanchor: "group_anchor_id",
  specialgroup: "special_group_anchor_id",
  specialgroupid: "special_group_anchor_id",
  specialgroupanchor: "special_group_anchor_id",
  coursecode: "subject_code",
  code: "subject_code",
  coursename: "subject_name",
  subject: "subject_name",
  title: "subject_name",
  subbatch: "sub_batch",
};

export function tabForOperation(op: CsvOperation): ImportTabKey {
  for (const tab of IMPORT_TABS) {
    if (tab.operations.includes(op)) {
      return tab.key;
    }
  }
  return "day0";
}

export function normalizeHeaderKey(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "");
}

/** Extracts only the first CSV record (stripping UTF-8 BOM) without splitting large payloads. */
export function extractCsvHeaderRow(raw: string): string[] {
  if (!raw) {
    return [];
  }
  const source = raw.startsWith("\uFEFF") ? raw.slice(1) : raw;
  const headers: string[] = [];
  let current = "";
  let inQuotes = false;
  let i = 0;

  while (i < source.length) {
    const ch = source[i];
    if (inQuotes) {
      if (ch === '"') {
        if (source[i + 1] === '"') {
          current += '"';
          i += 2;
          continue;
        }
        inQuotes = false;
        i += 1;
        continue;
      }
      current += ch;
      i += 1;
      continue;
    }

    if (ch === '"' && current.trim() === "") {
      inQuotes = true;
      current = "";
      i += 1;
      continue;
    }
    if (ch === ",") {
      headers.push(current.trim());
      current = "";
      i += 1;
      continue;
    }
    if (ch === "\r" || ch === "\n") {
      break;
    }
    current += ch;
    i += 1;
  }

  headers.push(current.trim());
  if (headers.length === 1 && headers[0] === "") {
    return [];
  }
  return headers.filter((h) => h.length > 0);
}

export function parseTierParams(rawParams: string[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const entry of rawParams) {
    const colonIdx = entry.indexOf(":");
    if (colonIdx <= 0) {
      continue;
    }
    const key = entry.slice(0, colonIdx).trim();
    const val = entry.slice(colonIdx + 1).trim();
    if (key && val) {
      out[key] = val;
    }
  }
  return out;
}

export function buildTierQueryPairs(
  tiers: Record<string, string>,
  levels: readonly AcademicHierarchyLevel[],
): string[] {
  const levelPos = new Map(levels.map((l) => [l.key, l.position]));
  return Object.entries(tiers)
    .filter(([k, v]) => k.trim() !== "" && v.trim() !== "")
    .sort(([a], [b]) => {
      const posA = levelPos.get(a);
      const posB = levelPos.get(b);
      if (posA !== undefined && posB !== undefined) {
        return posA - posB;
      }
      if (posA !== undefined) {
        return -1;
      }
      if (posB !== undefined) {
        return 1;
      }
      return a.localeCompare(b);
    })
    .map(([k, v]) => `${k}:${v}`);
}

function toDefaultTiersPayload(
  tiers: Record<string, string>,
): TierValueMap | undefined {
  const entries = Object.entries(tiers).filter(([k, v]) => k && v);
  if (entries.length === 0) {
    return undefined;
  }
  const out: TierValueMap = {};
  for (const [key, value] of entries) {
    out[key] = value === NONE_TIER_VALUE ? null : value;
  }
  return out;
}

import { toIsoTimestamp } from "@/lib/date";

export function buildImportDefaultsPayload(
  op: CsvOperation,
  pinnedTiers: Record<string, string>,
  batch: BatchDefaultsState,
): ImportDefaults | undefined {
  const defaultTiers = toDefaultTiersPayload(pinnedTiers);
  const startedAt =
    op === "STUDENT_ONBOARDING" ? toIsoTimestamp(batch.startedAt) : undefined;
  const effectiveAt =
    op === "PROGRESSION" ||
    op === "STUDENT_CONCLUDE" ||
    op === "SUB_BATCH_ASSIGNMENT"
      ? toIsoTimestamp(batch.effectiveAt)
      : undefined;
  const effectiveFrom =
    op === "ACADEMIC_GROUP_CREATE" ||
    op === "STUDENT_ONBOARDING" ||
    op === "PROGRESSION"
      ? batch.effectiveFrom.trim() || undefined
      : undefined;
  const effectiveTo =
    op === "ACADEMIC_GROUP_CREATE" ||
    op === "STUDENT_ONBOARDING" ||
    op === "PROGRESSION"
      ? batch.effectiveTo.trim() || undefined
      : undefined;

  const out: ImportDefaults = {};
  if (defaultTiers) {
    out.default_tiers = defaultTiers;
  }
  if (startedAt) {
    out.started_at = startedAt;
  }
  if (effectiveAt) {
    out.effective_at = effectiveAt;
  }
  if (effectiveFrom) {
    out.effective_from = effectiveFrom;
  }
  if (effectiveTo) {
    out.effective_to = effectiveTo;
  }

  return Object.keys(out).length > 0 ? out : undefined;
}

export interface OperationFieldSpec {
  required: string[];
  optional: string[];
  known: string[];
  requireOneOf?: string[];
}

export interface GetOperationFieldSpecParams {
  op: CsvOperation;
  levels: readonly AcademicHierarchyLevel[];
  templateHeaders: readonly string[];
  pinnedTiers: Record<string, string>;
  batch: BatchDefaultsState;
}

export function getOperationFieldSpec({
  op,
  levels,
  templateHeaders,
  pinnedTiers,
  batch,
}: GetOperationFieldSpecParams): OperationFieldSpec {
  const effectiveLevels: Array<{ key: string; isRequired: boolean }> =
    levels.length > 0
      ? [...levels]
          .sort((a, b) => a.position - b.position)
          .map((l) => ({ key: l.key, isRequired: l.is_required }))
      : templateHeaders
          .filter((h) => !KNOWN_NON_TIER_HEADERS.has(h))
          .map((key) => ({ key, isRequired: false }));

  const reqTiers: string[] = [];
  const optTiers: string[] = [];
  for (const lvl of effectiveLevels) {
    if (lvl.key in pinnedTiers || !lvl.isRequired) {
      optTiers.push(lvl.key);
    } else {
      reqTiers.push(lvl.key);
    }
  }

  const required: string[] = [];
  const optional: string[] = [];
  let requireOneOf: string[] | undefined;

  switch (op) {
    case "ACADEMIC_GROUP_CREATE":
      required.push(...reqTiers);
      optional.push(...optTiers, "effective_to");
      if (batch.effectiveFrom.trim()) {
        optional.push("effective_from");
      } else {
        required.push("effective_from");
      }
      break;
    case "STUDENT_ONBOARDING":
      required.push("name", "email", "enrollment_number", ...reqTiers);
      optional.push(
        "phone",
        "sub_batch",
        "started_at",
        "effective_from",
        "effective_to",
        ...optTiers,
      );
      break;
    case "PROGRESSION":
      required.push(...reqTiers);
      optional.push(
        "enrollment_number",
        "email",
        "sub_batch",
        "effective_from",
        "effective_to",
        ...optTiers,
      );
      if (batch.effectiveAt.trim()) {
        optional.push("effective_at");
      } else {
        required.push("effective_at");
      }
      requireOneOf = ["enrollment_number", "email"];
      break;
    case "CORRECTION":
      required.push(...reqTiers);
      optional.push("enrollment_number", "email", "sub_batch", ...optTiers);
      requireOneOf = ["enrollment_number", "email"];
      break;
    case "STUDENT_CONCLUDE":
      optional.push("enrollment_number", "email");
      if (batch.effectiveAt.trim()) {
        optional.push("effective_at");
      } else {
        required.push("effective_at");
      }
      requireOneOf = ["enrollment_number", "email"];
      break;
    case "SUB_BATCH_ASSIGNMENT":
      required.push("sub_batch");
      optional.push("enrollment_number", "email");
      if (batch.effectiveAt.trim()) {
        optional.push("effective_at");
      } else {
        required.push("effective_at");
      }
      requireOneOf = ["enrollment_number", "email"];
      break;
    case "SUBJECT_CONTEXT_ASSIGNMENT":
      required.push("subject_code", "subject_name");
      optional.push(
        "group_anchor_id",
        ...effectiveLevels.map((lvl) => lvl.key),
      );
      break;
    case "SPECIAL_GROUP_MEMBERSHIP":
      required.push("special_group_anchor_id", "email");
      break;
    case "EMPLOYEE_ONBOARDING":
      required.push("name", "email", "role");
      optional.push("phone", "employee_id");
      break;
  }

  const known = [...required, ...optional];
  return {
    required,
    optional,
    known,
    ...(requireOneOf !== undefined ? { requireOneOf } : {}),
  };
}

export function autoMapCsvHeaders(
  csvHeaders: readonly string[],
  knownFields: readonly string[],
): Record<string, string> {
  const knownByNormalized = new Map<string, string>();
  for (const field of knownFields) {
    knownByNormalized.set(normalizeHeaderKey(field), field);
  }
  const knownSet = new Set(knownFields);
  const usedTargets = new Set<string>();
  const mapping: Record<string, string> = {};

  for (const header of csvHeaders) {
    const norm = normalizeHeaderKey(header);
    if (!norm || AUTO_IGNORE_NORMALIZED.has(norm)) {
      mapping[header] = "";
      continue;
    }

    let candidate: string | undefined = knownByNormalized.get(norm);
    if (!candidate) {
      const aliasTarget = HEADER_ALIASES[norm];
      if (aliasTarget && knownSet.has(aliasTarget)) {
        candidate = aliasTarget;
      }
    }

    if (candidate && !usedTargets.has(candidate)) {
      usedTargets.add(candidate);
      mapping[header] = candidate;
    } else {
      mapping[header] = "";
    }
  }

  return mapping;
}

export interface ValidateColumnMappingParams {
  op: CsvOperation;
  csvHeaders: readonly string[];
  mapping: Record<string, string>;
  spec: OperationFieldSpec;
  tierKeys: readonly string[];
  pinnedTiers: Record<string, string>;
  subjectMode: SubjectAssignmentMode;
}

export function validateColumnMapping({
  op,
  csvHeaders,
  mapping,
  spec,
  tierKeys,
  pinnedTiers,
  subjectMode,
}: ValidateColumnMappingParams): string | null {
  if (csvHeaders.length === 0) {
    return "CSV header row is missing.";
  }

  const mappedTargets = new Set<string>();
  for (const header of csvHeaders) {
    const target = mapping[header] ?? "";
    if (!target) {
      continue;
    }
    if (mappedTargets.has(target)) {
      return `Multiple CSV columns are mapped to "${target}". Choose unique target fields or ignore duplicates.`;
    }
    mappedTargets.add(target);
  }

  const missingRequired = spec.required.filter(
    (field) => !mappedTargets.has(field),
  );
  if (missingRequired.length > 0) {
    return `Missing required columns: ${missingRequired.join(", ")}. Map them below or pin defaults before running preflight.`;
  }

  if (
    spec.requireOneOf &&
    spec.requireOneOf.length > 0 &&
    !spec.requireOneOf.some((field) => mappedTargets.has(field))
  ) {
    return `Map at least one student identifier column: ${spec.requireOneOf.join(" or ")}.`;
  }

  if (op === "SUBJECT_CONTEXT_ASSIGNMENT" && subjectMode === "inline") {
    const hasPinned = Object.keys(pinnedTiers).length > 0;
    const hasAnchorOrTier =
      mappedTargets.has("group_anchor_id") ||
      tierKeys.some((k) => mappedTargets.has(k));
    if (!hasPinned && !hasAnchorOrTier) {
      return "Inline Curriculum Mode requires group_anchor_id, a hierarchy tier column, or pinned Prefix defaults.";
    }
  }

  return null;
}

export function buildColumnMappingPayload(
  csvHeaders: readonly string[],
  mapping: Record<string, string>,
): Record<string, string> | undefined {
  const out: Record<string, string> = {};
  for (const header of csvHeaders) {
    const target = mapping[header] ?? "";
    if (target && header.trim() !== target) {
      out[header] = target;
    }
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

const IMPORT_STATUS_CLASSES: Record<
  ImportPreflightRowStatus | ImportExecuteRowStatus,
  string
> = {
  VALID:
    "border-status-green-border bg-status-green-soft text-status-green-text",
  SUCCEEDED:
    "border-status-green-border bg-status-green-soft text-status-green-text",
  SKIPPED_EXISTING:
    "border-status-slate-border bg-status-slate-soft text-status-slate-text",
  INVALID: "border-status-red-border bg-status-red-soft text-status-red-text",
  FAILED: "border-status-red-border bg-status-red-soft text-status-red-text",
};

export function importStatusClasses(
  status: ImportPreflightRowStatus | ImportExecuteRowStatus,
): string {
  return (
    IMPORT_STATUS_CLASSES[status] ??
    "border-status-red-border bg-status-red-soft text-status-red-text"
  );
}

/** Splits a single RFC-4180 CSV line into trimmed cell values. */
function splitCsvLine(line: string): string[] {
  const cells: string[] = [];
  let current = "";
  let inQuotes = false;
  for (let i = 0; i < line.length; i += 1) {
    const ch = line[i];
    if (ch === '"') {
      if (inQuotes && line[i + 1] === '"') {
        current += '"';
        i += 1;
      } else {
        inQuotes = !inQuotes;
      }
    } else if (ch === "," && !inQuotes) {
      cells.push(current.trim());
      current = "";
    } else {
      current += ch;
    }
  }
  cells.push(current.trim());
  return cells;
}

/** Extracts a single column of person identifiers from CSV text (auto-detecting header row). */
export function parseCsvIdentifierColumn(csvText: string): string[] {
  const lines = csvText
    .replace(/^\uFEFF/, "")
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
  const firstLine = lines[0];
  if (firstLine === undefined) return [];

  const firstCells = splitCsvLine(firstLine).map((cell) => cell.toLowerCase());
  const headerIdx = firstCells.findIndex((cell) =>
    ["identifier", "email", "enrollment_number", "employee_id"].includes(cell),
  );
  const colIndex = Math.max(headerIdx, 0);
  const startRow = headerIdx >= 0 ? 1 : 0;

  const out: string[] = [];
  for (let i = startRow; i < lines.length; i += 1) {
    const line = lines[i];
    if (line === undefined) continue;
    const val = (splitCsvLine(line)[colIndex] ?? "").trim();
    if (val) out.push(val);
  }
  return out;
}
