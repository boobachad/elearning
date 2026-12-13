import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Download,
  FileSpreadsheet,
  Play,
  RotateCcw,
  Upload,
  X,
} from "lucide-react";
import { type ChangeEvent, useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicHierarchyLevel,
  ApiRequestError,
  apiClient,
  type CsvOperation,
  type ImportExecuteResponse,
  type ImportExecuteRowStatus,
  type ImportPreflightResponse,
  type ImportPreflightRowStatus,
  type ImportTemplate,
  type ImportTemplateFormat,
  NONE_TIER_VALUE,
  parseSpreadsheetImport,
  type TierLevelOptions,
  type TierValueMap,
  toApiRequestError,
} from "../api/client";
import type { components } from "../api/schema";
import { AlertBanner } from "../components/AlertBanner";
import { Combobox, type ComboboxOption } from "../components/Combobox";
import { type CsvImportStep, CsvStepper } from "../components/CsvStepper";
import { useSelectionBasketStore } from "../components/SelectionBasket";
import { fetchAllAcademicGroups } from "../lib/academicGroups";

type ImportDefaults = components["schemas"]["ImportDefaults"];

const PAGE_SIZE = 50;

const VALID_OPERATIONS: ReadonlySet<CsvOperation> = new Set([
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

type ImportTabKey = "day0" | "term" | "exits";

interface ImportTabDef {
  key: ImportTabKey;
  label: string;
  operations: readonly CsvOperation[];
}

const IMPORT_TABS: readonly ImportTabDef[] = [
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

type SubjectAssignmentMode = "basket" | "inline";
type PreflightFilter = "ALL" | ImportPreflightRowStatus;
type ExecuteFilter = "ALL" | ImportExecuteRowStatus;

interface BatchDefaultsState {
  startedAt: string;
  effectiveAt: string;
  effectiveFrom: string;
  effectiveTo: string;
}

const EMPTY_BATCH_DEFAULTS: BatchDefaultsState = {
  startedAt: "",
  effectiveAt: "",
  effectiveFrom: "",
  effectiveTo: "",
};

const KNOWN_NON_TIER_HEADERS: ReadonlySet<string> = new Set([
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

function tabForOperation(op: CsvOperation): ImportTabKey {
  for (const tab of IMPORT_TABS) {
    if (tab.operations.includes(op)) {
      return tab.key;
    }
  }
  return "day0";
}

function normalizeHeaderKey(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "");
}

/** Extracts only the first CSV record (stripping UTF-8 BOM) without splitting large payloads. */
function extractCsvHeaderRow(raw: string): string[] {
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

function parseTierParams(rawParams: string[]): Record<string, string> {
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

function buildTierQueryPairs(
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

function toIsoTimestamp(raw: string): string | undefined {
  const trimmed = raw.trim();
  if (!trimmed) {
    return undefined;
  }
  if (/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) {
    return `${trimmed}T00:00:00Z`;
  }
  const parsed = new Date(trimmed);
  if (Number.isNaN(parsed.getTime())) {
    return trimmed;
  }
  return parsed.toISOString();
}

function buildImportDefaultsPayload(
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

interface OperationFieldSpec {
  required: string[];
  optional: string[];
  known: string[];
  requireOneOf?: string[];
}

function getOperationFieldSpec(
  op: CsvOperation,
  levels: readonly AcademicHierarchyLevel[],
  templateHeaders: readonly string[],
  pinnedTiers: Record<string, string>,
  batch: BatchDefaultsState,
): OperationFieldSpec {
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
  return { required, optional, known, requireOneOf };
}

function autoMapCsvHeaders(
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

function validateColumnMapping(
  op: CsvOperation,
  csvHeaders: readonly string[],
  mapping: Record<string, string>,
  spec: OperationFieldSpec,
  tierKeys: readonly string[],
  pinnedTiers: Record<string, string>,
  subjectMode: SubjectAssignmentMode,
): string | null {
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

function buildColumnMappingPayload(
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

function triggerCsvDownload(filename: string, blob: Blob): void {
  if (typeof URL.createObjectURL !== "function") {
    return;
  }
  const objectUrl = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = objectUrl;
  link.download = filename;
  link.style.display = "none";
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  if (typeof URL.revokeObjectURL === "function") {
    URL.revokeObjectURL(objectUrl);
  }
}

function parseDownloadFilename(
  headerValue: string | null,
  fallback: string,
): string {
  if (!headerValue) {
    return fallback;
  }
  const match = /filename="?([^";]+)"?/i.exec(headerValue);
  return match?.[1] ? match[1] : fallback;
}

function preflightStatusClasses(status: ImportPreflightRowStatus): string {
  switch (status) {
    case "VALID":
      return "border-status-green-border bg-status-green-soft text-status-green-text";
    case "SKIPPED_EXISTING":
      return "border-status-slate-border bg-status-slate-soft text-status-slate-text";
    default:
      return "border-status-red-border bg-status-red-soft text-status-red-text";
  }
}

function executeStatusClasses(status: ImportExecuteRowStatus): string {
  switch (status) {
    case "SUCCEEDED":
      return "border-status-green-border bg-status-green-soft text-status-green-text";
    case "SKIPPED_EXISTING":
      return "border-status-slate-border bg-status-slate-soft text-status-slate-text";
    default:
      return "border-status-red-border bg-status-red-soft text-status-red-text";
  }
}

function sheetPickerDialogRef(dialog: HTMLDialogElement | null) {
  if (!dialog) {
    return;
  }
  if (!dialog.open) {
    if (typeof dialog.showModal === "function") {
      dialog.showModal();
    } else {
      dialog.setAttribute("open", "");
    }
  }
  return () => {
    if (dialog.open) {
      if (typeof dialog.close === "function") {
        dialog.close();
      } else {
        dialog.removeAttribute("open");
      }
    }
  };
}

/** 5-stage guided bulk import workspace (.csv / .xlsx) with 3 workflow tabs, prefix defaults, column mapper, and 50-row paginated preview. */
export function ImportsPage() {
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const initialOpParam = searchParams.get("operation");
  const initialOp: CsvOperation =
    initialOpParam && VALID_OPERATIONS.has(initialOpParam as CsvOperation)
      ? (initialOpParam as CsvOperation)
      : "STUDENT_ONBOARDING";

  const [selectedOp, setSelectedOp] = useState<CsvOperation>(initialOp);
  const [activeTab, setActiveTab] = useState<ImportTabKey>(() =>
    tabForOperation(initialOp),
  );
  const [pinnedTiers, setPinnedTiers] = useState<Record<string, string>>(() =>
    parseTierParams(searchParams.getAll("tier")),
  );
  const [csvText, setCsvText] = useState("");
  const [fileName, setFileName] = useState<string | null>(null);
  const [manualMapping, setManualMapping] = useState<Record<string, string>>(
    {},
  );
  const [batchDefaults, setBatchDefaults] =
    useState<BatchDefaultsState>(EMPTY_BATCH_DEFAULTS);
  const [skipAlreadyOnboarded, setSkipAlreadyOnboarded] = useState(false);
  const [subjectMode, setSubjectMode] =
    useState<SubjectAssignmentMode>("basket");
  const { store: basketStore, items: stagedGroups } = useSelectionBasketStore();
  const [groupPickerValue, setGroupPickerValue] = useState("");
  const [preflightResult, setPreflightResult] =
    useState<ImportPreflightResponse | null>(null);
  const [preflightFilter, setPreflightFilter] =
    useState<PreflightFilter>("ALL");
  const [preflightPage, setPreflightPage] = useState(1);
  const [executeResult, setExecuteResult] =
    useState<ImportExecuteResponse | null>(null);
  const [executeFilter, setExecuteFilter] = useState<ExecuteFilter>("ALL");
  const [executePage, setExecutePage] = useState(1);
  const [confirmAutoCreate, setConfirmAutoCreate] = useState(false);
  const [confirmAutoCreateSubBatches, setConfirmAutoCreateSubBatches] =
    useState(false);
  const [preflighting, setPreflighting] = useState(false);
  const [executing, setExecuting] = useState(false);
  const [templateFormat, setTemplateFormat] =
    useState<ImportTemplateFormat>("csv");
  const [downloadingOp, setDownloadingOp] = useState<CsvOperation | null>(null);
  const [parsingSpreadsheet, setParsingSpreadsheet] = useState(false);
  const [pendingSpreadsheetFile, setPendingSpreadsheetFile] =
    useState<File | null>(null);
  const [ambiguousSheets, setAmbiguousSheets] = useState<string[] | null>(null);
  const [selectedSheetName, setSelectedSheetName] = useState("");
  const [actionError, setActionError] = useState<string | null>(null);

  useEffect(() => {
    const paramOp = searchParams.get("operation");
    if (paramOp && VALID_OPERATIONS.has(paramOp as CsvOperation)) {
      const op = paramOp as CsvOperation;
      setSelectedOp(op);
      setActiveTab(tabForOperation(op));
    }
    const urlTiers = parseTierParams(searchParams.getAll("tier"));
    setPinnedTiers((prev) => {
      const prevKeys = Object.keys(prev);
      const nextKeys = Object.keys(urlTiers);
      if (
        prevKeys.length === nextKeys.length &&
        prevKeys.every((k) => prev[k] === urlTiers[k])
      ) {
        return prev;
      }
      return urlTiers;
    });
  }, [searchParams]);

  const templatesQuery = useQuery({
    queryKey: ["imports", "templates"],
    queryFn: async (): Promise<ImportTemplate[]> => {
      const res = await apiClient.GET("/api/v1/imports/templates");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load import templates.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const hierarchyQuery = useQuery({
    queryKey: ["imports", "academic-hierarchy"],
    queryFn: async (): Promise<AcademicHierarchyLevel[]> => {
      const res = await apiClient.GET("/api/v1/academic-hierarchy");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic hierarchy.",
        );
      }
      return [...res.data.levels].sort((a, b) => a.position - b.position);
    },
    retry: false,
  });

  const hierarchyLevels = hierarchyQuery.data ?? [];

  const tierQueryPairs = useMemo(
    () => buildTierQueryPairs(pinnedTiers, hierarchyLevels),
    [hierarchyLevels, pinnedTiers],
  );

  const tierOptionsQuery = useQuery({
    queryKey: ["imports", "tier-options", tierQueryPairs],
    enabled: hierarchyLevels.length > 0,
    queryFn: async (): Promise<TierLevelOptions[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups/tier-options", {
        params:
          tierQueryPairs.length > 0
            ? { query: { tier: tierQueryPairs } }
            : undefined,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load hierarchy tier options.",
        );
      }
      return res.data.levels;
    },
    retry: false,
  });

  const tierOptionsByKey = useMemo(
    () => new Map((tierOptionsQuery.data ?? []).map((opt) => [opt.key, opt])),
    [tierOptionsQuery.data],
  );

  const selectedTemplate = useMemo(
    () =>
      (templatesQuery.data ?? []).find((t) => t.operation === selectedOp) ??
      null,
    [selectedOp, templatesQuery.data],
  );

  const needsGroupPicker =
    selectedOp === "SUBJECT_CONTEXT_ASSIGNMENT"
      ? subjectMode === "basket"
      : selectedTemplate?.requires_academic_group_ids === true;

  const openGroupsQuery = useQuery({
    queryKey: ["imports", "open-academic-groups"],
    enabled: needsGroupPicker,
    queryFn: ({ signal }): Promise<AcademicGroup[]> =>
      fetchAllAcademicGroups(
        { lifecycle: "OPEN" },
        "Unable to load open academic groups.",
        signal,
      ),
    retry: false,
  });

  const availableGroupOptions = useMemo<ComboboxOption[]>(() => {
    const stagedIds = new Set(stagedGroups.map((g) => g.id));
    return (openGroupsQuery.data ?? [])
      .filter((g) => !stagedIds.has(g.id))
      .map((g) => ({
        value: g.id,
        label: `${g.label} (${g.anchor_id})`,
      }));
  }, [openGroupsQuery.data, stagedGroups]);

  const csvHeaders = useMemo(() => extractCsvHeaderRow(csvText), [csvText]);

  const fieldSpec = useMemo(
    () =>
      getOperationFieldSpec(
        selectedOp,
        hierarchyLevels,
        selectedTemplate?.headers ?? [],
        pinnedTiers,
        batchDefaults,
      ),
    [
      batchDefaults,
      hierarchyLevels,
      pinnedTiers,
      selectedOp,
      selectedTemplate?.headers,
    ],
  );

  const effectiveMapping = useMemo(() => {
    const auto = autoMapCsvHeaders(csvHeaders, fieldSpec.known);
    const knownSet = new Set(fieldSpec.known);
    const merged: Record<string, string> = {};
    for (const header of csvHeaders) {
      if (header in manualMapping) {
        const manualVal = manualMapping[header];
        merged[header] =
          manualVal === "" || knownSet.has(manualVal)
            ? manualVal
            : (auto[header] ?? "");
      } else {
        merged[header] = auto[header] ?? "";
      }
    }
    return merged;
  }, [csvHeaders, fieldSpec.known, manualMapping]);

  const tierKeys = useMemo(() => {
    if (hierarchyLevels.length > 0) {
      return hierarchyLevels.map((l) => l.key);
    }
    return (selectedTemplate?.headers ?? []).filter(
      (h) => !KNOWN_NON_TIER_HEADERS.has(h),
    );
  }, [hierarchyLevels, selectedTemplate?.headers]);

  const mappingError = useMemo(() => {
    if (!csvText.trim()) {
      return null;
    }
    return validateColumnMapping(
      selectedOp,
      csvHeaders,
      effectiveMapping,
      fieldSpec,
      tierKeys,
      pinnedTiers,
      subjectMode,
    );
  }, [
    csvHeaders,
    csvText,
    effectiveMapping,
    fieldSpec,
    pinnedTiers,
    selectedOp,
    subjectMode,
    tierKeys,
  ]);

  const currentStep: CsvImportStep = useMemo(() => {
    if (executeResult) {
      return 5;
    }
    if (executing) {
      return 4;
    }
    if (preflightResult) {
      return preflightResult.auto_create_groups.length > 0 ||
        (preflightResult.auto_create_sub_batches?.length ?? 0) > 0
        ? 3
        : 2;
    }
    return 1;
  }, [executeResult, executing, preflightResult]);

  const syncUrlParams = (
    nextOp: CsvOperation,
    nextTiers: Record<string, string>,
  ) => {
    const params = new URLSearchParams();
    params.set("operation", nextOp);
    for (const pair of buildTierQueryPairs(nextTiers, hierarchyLevels)) {
      params.append("tier", pair);
    }
    setSearchParams(params, { replace: true });
  };

  const resetValidationState = () => {
    setPreflightResult(null);
    setExecuteResult(null);
    setConfirmAutoCreate(false);
    setConfirmAutoCreateSubBatches(false);
    setActionError(null);
    setPreflightFilter("ALL");
    setPreflightPage(1);
    setExecuteFilter("ALL");
    setExecutePage(1);
  };

  const handleAddGroupFromPicker = (groupId: string) => {
    setGroupPickerValue("");
    const found = (openGroupsQuery.data ?? []).find((g) => g.id === groupId);
    if (!found) {
      return;
    }
    if (stagedGroups.some((g) => g.id === found.id)) {
      return;
    }
    basketStore.add(found);
    resetValidationState();
  };

  const handleRemoveGroup = (groupId: string) => {
    basketStore.remove(groupId);
    resetValidationState();
  };

  const handleClearStagedGroups = () => {
    basketStore.clear();
    resetValidationState();
  };

  const handleSelectOperation = (op: CsvOperation) => {
    setSelectedOp(op);
    setActiveTab(tabForOperation(op));
    setManualMapping({});
    resetValidationState();
    syncUrlParams(op, pinnedTiers);
  };

  const handleSelectTab = (tabKey: ImportTabKey) => {
    setActiveTab(tabKey);
    const tabDef = IMPORT_TABS.find((t) => t.key === tabKey);
    if (tabDef && !tabDef.operations.includes(selectedOp)) {
      handleSelectOperation(tabDef.operations[0]);
    }
  };

  const handleUpdatePinnedTiers = (nextTiers: Record<string, string>) => {
    setPinnedTiers(nextTiers);
    resetValidationState();
    syncUrlParams(selectedOp, nextTiers);
  };

  const handleTierComboboxChange = (key: string, nextValue: string) => {
    const next = { ...pinnedTiers };
    const trimmed = nextValue.trim();
    if (!trimmed) {
      delete next[key];
    } else {
      next[key] = trimmed;
    }
    handleUpdatePinnedTiers(next);
  };

  const handleRemovePinnedTier = (key: string) => {
    const next = { ...pinnedTiers };
    delete next[key];
    handleUpdatePinnedTiers(next);
  };

  const parseXlsxFile = async (file: File, sheetName?: string) => {
    setParsingSpreadsheet(true);
    setActionError(null);
    try {
      const parsed = await parseSpreadsheetImport(file, sheetName);
      setCsvText(parsed.csv_text);
      setPendingSpreadsheetFile(null);
      setAmbiguousSheets(null);
      setSelectedSheetName("");
    } catch (err) {
      if (
        err instanceof ApiRequestError &&
        err.code === "AMBIGUOUS_WORKBOOK_SHEETS"
      ) {
        const rawSheets = err.details?.sheet_names;
        const sheets = Array.isArray(rawSheets)
          ? rawSheets.filter(
              (s): s is string => typeof s === "string" && s.trim().length > 0,
            )
          : [];
        if (sheets.length > 0) {
          setPendingSpreadsheetFile(file);
          setAmbiguousSheets(sheets);
          setSelectedSheetName(sheets[0]);
          return;
        }
      }
      setPendingSpreadsheetFile(null);
      setAmbiguousSheets(null);
      setSelectedSheetName("");
      setCsvText("");
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to parse .xlsx spreadsheet.",
      );
    } finally {
      setParsingSpreadsheet(false);
    }
  };

  const handleCloseSheetPicker = () => {
    setAmbiguousSheets(null);
    setPendingSpreadsheetFile(null);
    setSelectedSheetName("");
    if (!csvText.trim()) {
      setFileName(null);
    }
  };

  const handleConfirmSheetSelection = async () => {
    if (!pendingSpreadsheetFile || !selectedSheetName) {
      return;
    }
    await parseXlsxFile(pendingSpreadsheetFile, selectedSheetName);
  };

  const handleFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (!file) {
      return;
    }
    resetValidationState();
    setManualMapping({});
    setPendingSpreadsheetFile(null);
    setAmbiguousSheets(null);
    setSelectedSheetName("");
    setFileName(file.name);
    const isXlsx =
      file.name.toLowerCase().endsWith(".xlsx") ||
      file.type ===
        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
    if (isXlsx) {
      await parseXlsxFile(file);
      return;
    }
    const text = await file.text();
    setCsvText(text);
  };

  const handleDownloadTemplate = async (op: CsvOperation) => {
    setActionError(null);
    setDownloadingOp(op);
    const format = templateFormat;
    try {
      const res = await apiClient.GET(
        "/api/v1/imports/templates/{operation}/download",
        {
          params: {
            path: { operation: op },
            query:
              tierQueryPairs.length > 0
                ? { tier: tierQueryPairs, format }
                : { format },
          },
          parseAs: "blob",
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          `Unable to download ${format.toUpperCase()} template.`,
        );
      }
      const fallbackMime =
        format === "xlsx"
          ? "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
          : "text/csv;charset=utf-8";
      const blob =
        res.data instanceof Blob
          ? res.data
          : new Blob([String(res.data)], { type: fallbackMime });
      const filename = parseDownloadFilename(
        res.response.headers.get("Content-Disposition"),
        `${op.toLowerCase()}_template.${format}`,
      );
      triggerCsvDownload(filename, blob);
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : `Unable to download ${format.toUpperCase()} template.`,
      );
    } finally {
      setDownloadingOp(null);
    }
  };

  const buildRequestExtras = () => {
    const columnMapping = buildColumnMappingPayload(
      csvHeaders,
      effectiveMapping,
    );
    const defaults = buildImportDefaultsPayload(
      selectedOp,
      pinnedTiers,
      batchDefaults,
    );
    const skipFlag =
      selectedOp === "STUDENT_ONBOARDING" && skipAlreadyOnboarded
        ? true
        : undefined;
    return { columnMapping, defaults, skipFlag };
  };

  const handleRunPreflight = async () => {
    setActionError(null);
    setExecuteResult(null);
    setConfirmAutoCreate(false);
    setConfirmAutoCreateSubBatches(false);
    if (!csvText.trim()) {
      setActionError("Upload a CSV/XLSX file or paste CSV content first.");
      return;
    }
    if (needsGroupPicker && stagedGroups.length === 0) {
      setActionError(
        "Select at least one academic group before running preflight.",
      );
      return;
    }
    if (mappingError) {
      setActionError(mappingError);
      return;
    }

    const { columnMapping, defaults, skipFlag } = buildRequestExtras();
    setPreflighting(true);
    try {
      const res = await apiClient.POST("/api/v1/imports/preflight", {
        body: {
          operation: selectedOp,
          csv_text: csvText,
          academic_group_ids: needsGroupPicker
            ? stagedGroups.map((g) => g.id)
            : undefined,
          column_mapping: columnMapping,
          defaults,
          skip_already_onboarded: skipFlag,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Import preflight failed.",
        );
      }
      setPreflightResult(res.data);
      setPreflightFilter("ALL");
      setPreflightPage(1);
    } catch (err) {
      setPreflightResult(null);
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Import preflight failed.",
      );
    } finally {
      setPreflighting(false);
    }
  };

  const handleExecuteImport = async () => {
    if (!preflightResult) {
      return;
    }
    setActionError(null);
    setExecuting(true);
    const { columnMapping, defaults, skipFlag } = buildRequestExtras();
    try {
      const res = await apiClient.POST("/api/v1/imports/execute", {
        body: {
          operation: selectedOp,
          csv_text: csvText,
          academic_group_ids: needsGroupPicker
            ? stagedGroups.map((g) => g.id)
            : undefined,
          confirm_auto_create_groups: confirmAutoCreate,
          confirm_auto_create_sub_batches: confirmAutoCreateSubBatches,
          column_mapping: columnMapping,
          defaults,
          skip_already_onboarded: skipFlag,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Bulk import failed.",
        );
      }
      setExecuteResult(res.data);
      setExecuteFilter("ALL");
      setExecutePage(1);
      toast.success(
        `Import finished: ${res.data.succeeded_rows} succeeded, ${res.data.failed_rows} failed.`,
      );
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["academic-groups"] }),
        queryClient.invalidateQueries({ queryKey: ["subjects"] }),
        queryClient.invalidateQueries({ queryKey: ["people"] }),
        queryClient.invalidateQueries({ queryKey: ["special-groups"] }),
      ]);
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError ? err.message : "Bulk import failed.",
      );
    } finally {
      setExecuting(false);
    }
  };

  const handleDownloadErrorCsv = () => {
    if (!executeResult?.error_csv) {
      return;
    }
    const blob = new Blob([executeResult.error_csv], {
      type: "text/csv;charset=utf-8",
    });
    triggerCsvDownload(
      `${executeResult.operation.toLowerCase()}_errors.csv`,
      blob,
    );
  };

  const handleReset = () => {
    setCsvText("");
    setFileName(null);
    setManualMapping({});
    setPendingSpreadsheetFile(null);
    setAmbiguousSheets(null);
    setSelectedSheetName("");
    resetValidationState();
  };

  const queryErrorMessage = (err: unknown, fallback: string): string | null => {
    if (!err) {
      return null;
    }
    return err instanceof ApiRequestError ? err.message : fallback;
  };

  const templatesError = queryErrorMessage(
    templatesQuery.error,
    "Unable to load import templates.",
  );

  const prefixConfigError =
    queryErrorMessage(
      hierarchyQuery.error,
      "Unable to load academic hierarchy.",
    ) ??
    queryErrorMessage(
      tierOptionsQuery.error,
      "Unable to load hierarchy tier options.",
    );

  const openGroupsError = needsGroupPicker
    ? queryErrorMessage(
        openGroupsQuery.error,
        "Unable to load open academic groups.",
      )
    : null;

  const activeTabDef =
    IMPORT_TABS.find((t) => t.key === activeTab) ?? IMPORT_TABS[0];

  const templatesByOp = useMemo(
    () => new Map((templatesQuery.data ?? []).map((t) => [t.operation, t])),
    [templatesQuery.data],
  );

  const visibleTemplates = useMemo(
    () =>
      activeTabDef.operations
        .map((op) => templatesByOp.get(op))
        .filter((t): t is ImportTemplate => Boolean(t)),
    [activeTabDef.operations, templatesByOp],
  );

  const pinnedTierEntries = useMemo(() => {
    const posMap = new Map(hierarchyLevels.map((l) => [l.key, l.position]));
    return Object.entries(pinnedTiers).sort(([a], [b]) => {
      const pa = posMap.get(a);
      const pb = posMap.get(b);
      if (pa !== undefined && pb !== undefined) {
        return pa - pb;
      }
      if (pa !== undefined) {
        return -1;
      }
      if (pb !== undefined) {
        return 1;
      }
      return a.localeCompare(b);
    });
  }, [hierarchyLevels, pinnedTiers]);

  const filteredPreflightRows = useMemo(() => {
    if (!preflightResult) {
      return [];
    }
    if (preflightFilter === "ALL") {
      return preflightResult.rows;
    }
    return preflightResult.rows.filter((r) => r.status === preflightFilter);
  }, [preflightFilter, preflightResult]);

  const preflightTotalPages = Math.max(
    1,
    Math.ceil(filteredPreflightRows.length / PAGE_SIZE),
  );
  const safePreflightPage = Math.min(preflightPage, preflightTotalPages);
  const pagedPreflightRows = useMemo(() => {
    const start = (safePreflightPage - 1) * PAGE_SIZE;
    return filteredPreflightRows.slice(start, start + PAGE_SIZE);
  }, [filteredPreflightRows, safePreflightPage]);

  const filteredExecuteRows = useMemo(() => {
    if (!executeResult) {
      return [];
    }
    if (executeFilter === "ALL") {
      return executeResult.results;
    }
    return executeResult.results.filter((r) => r.status === executeFilter);
  }, [executeFilter, executeResult]);

  const executeTotalPages = Math.max(
    1,
    Math.ceil(filteredExecuteRows.length / PAGE_SIZE),
  );
  const safeExecutePage = Math.min(executePage, executeTotalPages);
  const pagedExecuteRows = useMemo(() => {
    const start = (safeExecutePage - 1) * PAGE_SIZE;
    return filteredExecuteRows.slice(start, start + PAGE_SIZE);
  }, [filteredExecuteRows, safeExecutePage]);

  const autoCreateCount = preflightResult?.auto_create_groups.length ?? 0;
  const autoCreateSubBatchCount =
    preflightResult?.auto_create_sub_batches?.length ?? 0;
  const runImportDisabled =
    executing ||
    !preflightResult ||
    preflightResult.valid_rows === 0 ||
    (autoCreateCount > 0 && !confirmAutoCreate) ||
    (autoCreateSubBatchCount > 0 && !confirmAutoCreateSubBatches);

  const showBatchDefaults =
    selectedOp === "ACADEMIC_GROUP_CREATE" ||
    selectedOp === "STUDENT_ONBOARDING" ||
    selectedOp === "PROGRESSION" ||
    selectedOp === "STUDENT_CONCLUDE" ||
    selectedOp === "SUB_BATCH_ASSIGNMENT";

  const showPrefixDefaults =
    hierarchyLevels.length > 0 || pinnedTierEntries.length > 0;

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <div className="space-y-1">
          <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
            Bulk imports
          </h1>
          <p className="text-sm text-ink-muted">
            Download a CSV or Excel (.xlsx) template, map columns, validate rows
            before writing, and export failed rows safely.
          </p>
        </div>
      </header>

      <CsvStepper currentStep={currentStep} />

      {templatesError ? (
        <AlertBanner variant="error" message={templatesError} />
      ) : null}
      {prefixConfigError ? (
        <AlertBanner variant="error" message={prefixConfigError} />
      ) : null}
      {openGroupsError ? (
        <AlertBanner variant="error" message={openGroupsError} />
      ) : null}
      {actionError ? (
        <AlertBanner
          variant="error"
          title="Import error"
          message={actionError}
        />
      ) : null}

      <section
        aria-labelledby="templates-heading"
        className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2
            id="templates-heading"
            className="text-lg font-semibold text-ink-strong"
          >
            1. Choose an import template
          </h2>
          <div className="flex flex-wrap items-center gap-3">
            <fieldset
              aria-label="Template download format"
              className="inline-flex rounded-sm border border-border-control bg-surface-muted p-0.5"
            >
              {(["csv", "xlsx"] as const).map((fmt) => {
                const active = templateFormat === fmt;
                return (
                  <button
                    key={fmt}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setTemplateFormat(fmt)}
                    className={`rounded-xs px-2.5 py-1 text-xs font-medium uppercase transition-colors duration-150 ${
                      active
                        ? "bg-surface text-ink-strong shadow-control"
                        : "text-ink-muted hover:text-ink-strong"
                    }`}
                  >
                    {fmt.toUpperCase()}
                  </button>
                );
              })}
            </fieldset>
            <span className="text-xs font-medium tabular-nums text-ink-muted">
              {(templatesQuery.data ?? []).length} templates
            </span>
          </div>
        </div>

        <div
          role="tablist"
          aria-label="Import workflow categories"
          className="flex flex-wrap gap-2 border-b border-border-hairline pb-3"
        >
          {IMPORT_TABS.map((tab) => {
            const isTabActive = tab.key === activeTab;
            return (
              <button
                key={tab.key}
                id={`import-tab-${tab.key}`}
                type="button"
                role="tab"
                aria-selected={isTabActive}
                aria-controls={`import-tabpanel-${tab.key}`}
                onClick={() => handleSelectTab(tab.key)}
                className={`inline-flex h-9 items-center rounded-sm px-3 text-sm font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${
                  isTabActive
                    ? "bg-primary text-surface"
                    : "border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
                }`}
              >
                {tab.label}
              </button>
            );
          })}
        </div>

        <div
          id={`import-tabpanel-${activeTabDef.key}`}
          role="tabpanel"
          aria-labelledby={`import-tab-${activeTabDef.key}`}
          className="space-y-4"
        >
          {activeTab === "day0" ? (
            <div className="rounded-sm border border-border-hairline bg-canvas p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-semibold text-ink-strong">
                  Day-0 setup checklist
                </h3>
                <Link
                  to="/groups"
                  className="text-xs font-medium text-primary hover:underline"
                >
                  Open Academic Groups
                </Link>
              </div>
              <ol className="mt-2 grid gap-2 text-xs text-ink-body sm:grid-cols-3">
                <li className="flex items-start gap-1.5">
                  <CheckCircle2
                    className="mt-0.5 h-3.5 w-3.5 shrink-0 text-primary"
                    aria-hidden="true"
                  />
                  <span>
                    1. Set hierarchy tiers and create cohorts in Academic Groups
                    or via template.
                  </span>
                </li>
                <li className="flex items-start gap-1.5">
                  <CheckCircle2
                    className="mt-0.5 h-3.5 w-3.5 shrink-0 text-primary"
                    aria-hidden="true"
                  />
                  <span>
                    2. Onboard students with permanent enrollment numbers.
                  </span>
                </li>
                <li className="flex items-start gap-1.5">
                  <CheckCircle2
                    className="mt-0.5 h-3.5 w-3.5 shrink-0 text-primary"
                    aria-hidden="true"
                  />
                  <span>
                    3. Onboard faculty, guest instructors, and staff roles.
                  </span>
                </li>
              </ol>
            </div>
          ) : null}

          {templatesQuery.isPending ? (
            <div className="grid gap-3 md:grid-cols-2" aria-busy="true">
              <div className="h-24 rounded-sm bg-surface-muted animate-pulse" />
              <div className="h-24 rounded-sm bg-surface-muted animate-pulse" />
            </div>
          ) : (
            <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
              {visibleTemplates.map((tmpl) => {
                const isSelected = tmpl.operation === selectedOp;
                return (
                  <article
                    key={tmpl.operation}
                    className={`flex flex-col justify-between gap-3 rounded-sm border p-4 transition-colors duration-150 ${
                      isSelected
                        ? "border-primary bg-surface-tint"
                        : "border-border-hairline bg-canvas"
                    }`}
                  >
                    <div className="space-y-2">
                      <div className="flex items-start justify-between gap-2">
                        <button
                          type="button"
                          onClick={() => handleSelectOperation(tmpl.operation)}
                          aria-pressed={isSelected}
                          className="text-left text-sm font-semibold text-ink-strong hover:text-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                        >
                          <span className="inline-flex items-center gap-1.5">
                            <FileSpreadsheet
                              className="h-4 w-4 shrink-0 text-primary"
                              aria-hidden="true"
                            />
                            <span>{tmpl.label}</span>
                          </span>
                        </button>
                        {isSelected ? (
                          <span className="inline-flex shrink-0 items-center rounded-xs border border-primary bg-primary-soft px-2 py-0.5 text-xs font-medium text-primary">
                            Selected
                          </span>
                        ) : null}
                      </div>
                      <p className="text-xs leading-relaxed text-ink-muted">
                        {tmpl.description}
                      </p>
                      <p className="break-words font-mono text-xs text-ink-body">
                        {tmpl.headers.join(", ")}
                      </p>
                    </div>

                    <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border-hairline pt-2.5">
                      <button
                        type="button"
                        onClick={() => handleSelectOperation(tmpl.operation)}
                        className={`inline-flex h-8 items-center rounded-sm px-2.5 text-xs font-medium ${
                          isSelected
                            ? "bg-primary text-surface"
                            : "border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
                        }`}
                      >
                        {isSelected ? "Active" : "Select template"}
                      </button>
                      <button
                        type="button"
                        disabled={downloadingOp === tmpl.operation}
                        onClick={() => {
                          void handleDownloadTemplate(tmpl.operation);
                        }}
                        className="inline-flex h-8 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                      >
                        <Download className="h-3.5 w-3.5" aria-hidden="true" />
                        <span>
                          Download {templateFormat.toUpperCase()} template
                        </span>
                      </button>
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </div>
      </section>

      {showPrefixDefaults ? (
        <section
          aria-labelledby="prefix-defaults-heading"
          className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2
                id="prefix-defaults-heading"
                className="text-base font-semibold text-ink-strong"
              >
                Prefix defaults
              </h2>
              <p className="text-sm text-ink-muted">
                Pin shared hierarchy values once to trim downloaded templates
                and omit repeated columns in your file.
              </p>
            </div>
            {pinnedTierEntries.length > 0 ? (
              <button
                type="button"
                onClick={() => handleUpdatePinnedTiers({})}
                className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                Clear
              </button>
            ) : null}
          </div>

          {pinnedTierEntries.length > 0 ? (
            <ul className="flex flex-wrap gap-2">
              {pinnedTierEntries.map(([key, value]) => (
                <li
                  key={key}
                  className="inline-flex items-center gap-1.5 rounded-pill border border-primary bg-primary-soft px-3 py-1 text-xs font-medium text-primary"
                >
                  <span>
                    {key}: {value === NONE_TIER_VALUE ? "(None)" : value}
                  </span>
                  <button
                    type="button"
                    aria-label={`Remove ${key} default`}
                    onClick={() => handleRemovePinnedTier(key)}
                    className="inline-flex h-4 w-4 items-center justify-center rounded-pill hover:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  >
                    <X className="h-3 w-3" aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          ) : null}

          {hierarchyLevels.length > 0 ? (
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              {hierarchyLevels.map((lvl) => {
                const opts = tierOptionsByKey.get(lvl.key);
                const currentVal = pinnedTiers[lvl.key] ?? "";
                const comboOpts: ComboboxOption[] = [
                  { value: "", label: "Any" },
                ];
                if (!lvl.is_required) {
                  comboOpts.push({
                    value: NONE_TIER_VALUE,
                    label: "(None)",
                    hint:
                      opts?.none_count !== undefined
                        ? String(opts.none_count)
                        : undefined,
                  });
                }
                const distinct = opts?.values ?? [];
                for (const val of distinct) {
                  const count = opts?.value_counts?.[val];
                  comboOpts.push({
                    value: val,
                    label: val,
                    hint: count !== undefined ? String(count) : undefined,
                  });
                }
                if (
                  currentVal &&
                  currentVal !== NONE_TIER_VALUE &&
                  !distinct.some(
                    (v) => v.toLowerCase() === currentVal.toLowerCase(),
                  )
                ) {
                  comboOpts.push({ value: currentVal, label: currentVal });
                }

                return (
                  <Combobox
                    key={lvl.key}
                    id={`imports-default-tier-${lvl.key}`}
                    label={lvl.label}
                    value={currentVal}
                    options={comboOpts}
                    allowCustomValue
                    placeholder="Any or type value"
                    onChange={(nextVal) =>
                      handleTierComboboxChange(lvl.key, nextVal)
                    }
                  />
                );
              })}
            </div>
          ) : null}
        </section>
      ) : null}

      {selectedOp === "SUBJECT_CONTEXT_ASSIGNMENT" ||
      selectedTemplate?.requires_academic_group_ids ? (
        <section
          aria-labelledby="target-groups-heading"
          className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
        >
          {selectedOp === "SUBJECT_CONTEXT_ASSIGNMENT" ? (
            <fieldset className="space-y-2 border-b border-border-hairline pb-4">
              <legend className="text-sm font-semibold text-ink-strong">
                Subject assignment mode
              </legend>
              <div className="flex flex-wrap gap-4">
                <label className="inline-flex items-center gap-2 text-sm text-ink-strong">
                  <input
                    type="radio"
                    name="subject-assignment-mode"
                    value="basket"
                    checked={subjectMode === "basket"}
                    onChange={() => {
                      setSubjectMode("basket");
                      resetValidationState();
                    }}
                    className="h-4 w-4 border border-border-control"
                  />
                  <span>Selected Basket Cohorts</span>
                </label>
                <label className="inline-flex items-center gap-2 text-sm text-ink-strong">
                  <input
                    type="radio"
                    name="subject-assignment-mode"
                    value="inline"
                    checked={subjectMode === "inline"}
                    onChange={() => {
                      setSubjectMode("inline");
                      resetValidationState();
                    }}
                    className="h-4 w-4 border border-border-control"
                  />
                  <span>Inline Curriculum Columns</span>
                </label>
              </div>
            </fieldset>
          ) : null}

          {needsGroupPicker ? (
            <>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <h2
                    id="target-groups-heading"
                    className="text-base font-semibold text-ink-strong"
                  >
                    Target academic groups ({stagedGroups.length} selected)
                  </h2>
                  <p className="text-sm text-ink-muted">
                    Subjects in the uploaded file will be mapped idempotently to
                    these selected academic groups.
                  </p>
                </div>

                <div className="flex items-center gap-2">
                  <Link
                    to="/groups"
                    className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                  >
                    Pick in Academic Groups
                  </Link>
                  {stagedGroups.length > 0 ? (
                    <button
                      type="button"
                      onClick={handleClearStagedGroups}
                      className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                    >
                      Clear selection
                    </button>
                  ) : null}
                </div>
              </div>

              <div className="max-w-md">
                <Combobox
                  id="imports-add-open-group"
                  label="Add open academic group"
                  options={availableGroupOptions}
                  value={groupPickerValue}
                  onChange={handleAddGroupFromPicker}
                  placeholder="Search open academic groups..."
                />
              </div>

              {stagedGroups.length === 0 ? (
                <AlertBanner
                  variant="warning"
                  message="Select at least one academic group via the Selection Basket on Academic Groups or the picker above before running preflight."
                />
              ) : (
                <ul className="flex flex-wrap gap-2">
                  {stagedGroups.map((grp) => (
                    <li
                      key={grp.id}
                      className="inline-flex items-center gap-2 rounded-sm border border-border-hairline bg-canvas px-3 py-1.5 text-sm"
                    >
                      <span className="font-medium text-ink-strong">
                        {grp.label}
                      </span>
                      <span className="font-mono text-xs text-ink-muted">
                        {grp.anchor_id}
                      </span>
                      <button
                        type="button"
                        aria-label={`Remove ${grp.label}`}
                        onClick={() => handleRemoveGroup(grp.id)}
                        className="inline-flex h-5 w-5 items-center justify-center rounded-xs text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
                      >
                        <X className="h-3.5 w-3.5" aria-hidden="true" />
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </>
          ) : (
            <div className="space-y-1">
              <h2
                id="target-groups-heading"
                className="text-base font-semibold text-ink-strong"
              >
                Inline curriculum matching
              </h2>
              <AlertBanner
                variant="info"
                message="Include group_anchor_id or hierarchy tier columns (blank optional tier = (None)) in your file. Basket selection is omitted."
              />
            </div>
          )}
        </section>
      ) : null}

      {!executeResult ? (
        <section
          aria-labelledby="upload-csv-heading"
          className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2
                id="upload-csv-heading"
                className="text-lg font-semibold text-ink-strong"
              >
                2. Upload spreadsheet or CSV data
              </h2>
              <p className="text-sm text-ink-muted">
                Selected template:{" "}
                <span className="font-medium text-ink-strong">
                  {selectedTemplate?.label ?? selectedOp}
                </span>
                . Upload a .csv or .xlsx workbook (max 5 MiB), or paste CSV rows
                below.
              </p>
            </div>
            {fileName ? (
              <span className="rounded-xs border border-border-hairline bg-surface-muted px-2.5 py-1 text-xs font-medium text-ink-strong">
                {fileName}
              </span>
            ) : null}
          </div>

          <div className="grid gap-4 md:grid-cols-2">
            <div className="space-y-1.5">
              <label
                htmlFor="csv-file-input"
                className="block text-sm font-medium text-ink-strong"
              >
                Upload CSV or Excel (.xlsx) file
              </label>
              <input
                id="csv-file-input"
                type="file"
                disabled={parsingSpreadsheet}
                accept=".csv,text/csv,.xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
                onChange={(event) => {
                  void handleFileChange(event);
                }}
                className="block w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong file:mr-3 file:rounded-sm file:border-0 file:bg-primary-soft file:px-3 file:py-1 file:text-xs file:font-medium file:text-primary disabled:opacity-50"
              />
              {parsingSpreadsheet ? (
                <p className="text-xs text-ink-muted">
                  Parsing Excel workbook on server...
                </p>
              ) : null}
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="csv-text-input"
              className="block text-sm font-medium text-ink-strong"
            >
              Spreadsheet or CSV content
            </label>
            <textarea
              id="csv-text-input"
              rows={6}
              value={csvText}
              onChange={(event) => {
                setCsvText(event.target.value);
                setManualMapping({});
                resetValidationState();
              }}
              placeholder={
                selectedTemplate
                  ? selectedTemplate.headers.join(",")
                  : "Paste CSV rows with header line"
              }
              className="w-full rounded-sm border border-border-control bg-surface p-3 font-mono text-xs text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
            {selectedOp === "SUB_BATCH_ASSIGNMENT" ? (
              <p className="text-xs text-ink-muted">
                Use <code className="font-mono">__none__</code> in{" "}
                <code className="font-mono">sub_batch</code> to clear an active
                sub-batch at <code className="font-mono">effective_at</code>.
                Blank <code className="font-mono">sub_batch</code> cells fail
                validation.
              </p>
            ) : selectedOp === "STUDENT_ONBOARDING" ||
              selectedOp === "PROGRESSION" ? (
              <p className="text-xs text-ink-muted">
                Optional <code className="font-mono">sub_batch</code> column
                assigns students to an intra-cohort sub-batch (missing
                sub-batches are previewed before creation).
              </p>
            ) : selectedOp === "CORRECTION" ? (
              <p className="text-xs text-ink-muted">
                Optional <code className="font-mono">sub_batch</code> column
                assigns an existing sub-batch, preserves the current sub-batch
                when blank on same-group fixes, or clears it with{" "}
                <code className="font-mono">__none__</code>.
              </p>
            ) : null}
          </div>

          {csvHeaders.length > 0 ? (
            <section
              aria-labelledby="column-mapping-heading"
              className="space-y-3 rounded-sm border border-border-hairline bg-canvas p-4"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3
                  id="column-mapping-heading"
                  className="text-sm font-semibold text-ink-strong"
                >
                  Column mapping
                </h3>
                <span className="text-xs text-ink-muted">
                  Required: {fieldSpec.required.join(", ") || "None"}
                </span>
              </div>

              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {csvHeaders.map((header) => {
                  const mappedValue = effectiveMapping[header] ?? "";
                  const selectId = `col-map-${normalizeHeaderKey(header) || header}`;
                  return (
                    <div key={header} className="space-y-1">
                      <label
                        htmlFor={selectId}
                        className="block truncate font-mono text-xs font-medium text-ink-strong"
                      >
                        Map {header}
                      </label>
                      <select
                        id={selectId}
                        value={mappedValue}
                        onChange={(event) => {
                          setManualMapping((prev) => ({
                            ...prev,
                            [header]: event.target.value,
                          }));
                          resetValidationState();
                        }}
                        className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      >
                        <option value="">Ignore column</option>
                        {fieldSpec.required.map((field) => (
                          <option key={field} value={field}>
                            {field} (required)
                          </option>
                        ))}
                        {fieldSpec.optional.map((field) => (
                          <option key={field} value={field}>
                            {field}
                          </option>
                        ))}
                      </select>
                    </div>
                  );
                })}
              </div>
            </section>
          ) : null}

          {showBatchDefaults ? (
            <div className="space-y-3 rounded-sm border border-border-hairline bg-canvas p-4">
              <h3 className="text-sm font-semibold text-ink-strong">
                Batch defaults (optional)
              </h3>

              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {selectedOp === "STUDENT_ONBOARDING" ? (
                  <div className="space-y-1">
                    <label
                      htmlFor="batch-default-started-at"
                      className="block text-xs font-medium text-ink-strong"
                    >
                      Default placement start (started_at)
                    </label>
                    <input
                      id="batch-default-started-at"
                      type="datetime-local"
                      value={batchDefaults.startedAt}
                      onChange={(event) => {
                        setBatchDefaults((prev) => ({
                          ...prev,
                          startedAt: event.target.value,
                        }));
                        resetValidationState();
                      }}
                      className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                    />
                  </div>
                ) : null}

                {selectedOp === "PROGRESSION" ||
                selectedOp === "STUDENT_CONCLUDE" ||
                selectedOp === "SUB_BATCH_ASSIGNMENT" ? (
                  <div className="space-y-1">
                    <label
                      htmlFor="batch-default-effective-at"
                      className="block text-xs font-medium text-ink-strong"
                    >
                      Default effective timestamp (effective_at)
                    </label>
                    <input
                      id="batch-default-effective-at"
                      type="datetime-local"
                      value={batchDefaults.effectiveAt}
                      onChange={(event) => {
                        setBatchDefaults((prev) => ({
                          ...prev,
                          effectiveAt: event.target.value,
                        }));
                        resetValidationState();
                      }}
                      className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                    />
                  </div>
                ) : null}

                {selectedOp === "ACADEMIC_GROUP_CREATE" ||
                selectedOp === "STUDENT_ONBOARDING" ||
                selectedOp === "PROGRESSION" ? (
                  <>
                    <div className="space-y-1">
                      <label
                        htmlFor="batch-default-effective-from"
                        className="block text-xs font-medium text-ink-strong"
                      >
                        Default cohort start (effective_from)
                      </label>
                      <input
                        id="batch-default-effective-from"
                        type="date"
                        value={batchDefaults.effectiveFrom}
                        onChange={(event) => {
                          setBatchDefaults((prev) => ({
                            ...prev,
                            effectiveFrom: event.target.value,
                          }));
                          resetValidationState();
                        }}
                        className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                      />
                    </div>
                    <div className="space-y-1">
                      <label
                        htmlFor="batch-default-effective-to"
                        className="block text-xs font-medium text-ink-strong"
                      >
                        Default cohort end (effective_to)
                      </label>
                      <input
                        id="batch-default-effective-to"
                        type="date"
                        value={batchDefaults.effectiveTo}
                        onChange={(event) => {
                          setBatchDefaults((prev) => ({
                            ...prev,
                            effectiveTo: event.target.value,
                          }));
                          resetValidationState();
                        }}
                        className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                      />
                    </div>
                  </>
                ) : null}
              </div>

              {selectedOp === "STUDENT_ONBOARDING" ? (
                <label className="flex items-center gap-2 text-sm text-ink-strong">
                  <input
                    type="checkbox"
                    checked={skipAlreadyOnboarded}
                    onChange={(event) => {
                      setSkipAlreadyOnboarded(event.target.checked);
                      resetValidationState();
                    }}
                    className="h-4 w-4 rounded-xs border border-border-control"
                  />
                  <span>
                    Skip already-onboarded students (exact email, enrollment
                    number, and target cohort match)
                  </span>
                </label>
              ) : null}
            </div>
          ) : null}

          <div className="flex flex-wrap items-center gap-3">
            <button
              type="button"
              disabled={
                parsingSpreadsheet ||
                preflighting ||
                !csvText.trim() ||
                (needsGroupPicker && stagedGroups.length === 0)
              }
              onClick={() => {
                void handleRunPreflight();
              }}
              className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
            >
              <Upload className="h-4 w-4" aria-hidden="true" />
              <span>{preflighting ? "Checking rows..." : "Run preflight"}</span>
            </button>
            {csvText || preflightResult ? (
              <button
                type="button"
                onClick={handleReset}
                className="inline-flex h-10 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                <RotateCcw className="h-4 w-4" aria-hidden="true" />
                <span>Clear</span>
              </button>
            ) : null}
          </div>
        </section>
      ) : null}

      {preflightResult && !executeResult ? (
        <section
          aria-labelledby="preflight-review-heading"
          className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2
              id="preflight-review-heading"
              className="text-lg font-semibold text-ink-strong"
            >
              3. Review preflight &amp; duplicates
            </h2>
            <div className="flex flex-wrap items-center gap-2 text-xs font-medium tabular-nums">
              <span className="rounded-xs border border-border-hairline bg-surface-muted px-2.5 py-1 text-ink-strong">
                Total: {preflightResult.total_rows}
              </span>
              <span className="rounded-xs border border-status-green-border bg-status-green-soft px-2.5 py-1 text-status-green-text">
                Valid: {preflightResult.valid_rows}
              </span>
              <span className="rounded-xs border border-status-slate-border bg-status-slate-soft px-2.5 py-1 text-status-slate-text">
                Skipped: {preflightResult.skipped_existing_rows ?? 0}
              </span>
              <span className="rounded-xs border border-status-red-border bg-status-red-soft px-2.5 py-1 text-status-red-text">
                Invalid: {preflightResult.invalid_rows}
              </span>
            </div>
          </div>

          {(preflightResult.ignored_columns ?? []).length > 0 ? (
            <div className="rounded-sm border border-border-hairline bg-surface-muted px-3 py-2 text-xs text-ink-body">
              <span className="font-semibold text-ink-strong">
                Ignored columns:{" "}
              </span>
              <span className="font-mono">
                {preflightResult.ignored_columns.join(", ")}
              </span>
            </div>
          ) : null}

          {preflightResult.preview_truncated ? (
            <AlertBanner
              variant="info"
              message={`Preview truncated for responsiveness (${preflightResult.total_rows} total rows validated; showing up to 200 valid/skipped and 500 invalid rows).`}
            />
          ) : null}

          {preflightResult.auto_create_groups.length > 0 ? (
            <div className="space-y-3 rounded-sm border border-status-amber-border bg-status-amber-soft p-4">
              <AlertBanner
                variant="warning"
                title="Missing academic groups will be created"
                message={`${preflightResult.auto_create_groups.length} missing academic ${preflightResult.auto_create_groups.length === 1 ? "group" : "groups"} will be created as OPEN before placing students.`}
              />

              <ul className="divide-y divide-border-hairline rounded-sm border border-border-hairline bg-surface">
                {preflightResult.auto_create_groups.map((grp) => (
                  <li
                    key={grp.canonical_key}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
                  >
                    <div>
                      <p className="font-medium text-ink-strong">{grp.label}</p>
                      <p className="font-mono text-xs text-ink-muted">
                        {grp.canonical_key}
                      </p>
                    </div>
                    <span className="text-xs tabular-nums text-ink-muted">
                      {grp.effective_from} – {grp.effective_to ?? "Ongoing"}
                    </span>
                  </li>
                ))}
              </ul>

              <label className="flex items-center gap-2 text-sm font-medium text-ink-strong">
                <input
                  type="checkbox"
                  checked={confirmAutoCreate}
                  onChange={(event) =>
                    setConfirmAutoCreate(event.target.checked)
                  }
                  className="h-4 w-4 rounded-xs border border-border-control"
                />
                <span>
                  Confirm creation of{" "}
                  {preflightResult.auto_create_groups.length} missing academic{" "}
                  {preflightResult.auto_create_groups.length === 1
                    ? "group"
                    : "groups"}
                </span>
              </label>
            </div>
          ) : null}

          {(preflightResult.auto_create_sub_batches?.length ?? 0) > 0 ? (
            <div className="space-y-3 rounded-sm border border-status-amber-border bg-status-amber-soft p-4">
              <AlertBanner
                variant="warning"
                title="Missing sub-batches will be created"
                message={`${preflightResult.auto_create_sub_batches?.length ?? 0} missing ${(preflightResult.auto_create_sub_batches?.length ?? 0) === 1 ? "sub-batch" : "sub-batches"} will be created before assigning students.`}
              />

              <ul className="divide-y divide-border-hairline rounded-sm border border-border-hairline bg-surface">
                {(preflightResult.auto_create_sub_batches ?? []).map((sb) => (
                  <li
                    key={`${sb.canonical_key}:${sb.sub_batch_name.toLowerCase()}`}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
                  >
                    <div>
                      <p className="font-medium text-ink-strong">
                        {sb.sub_batch_name}
                      </p>
                      <p className="text-xs text-ink-muted">
                        {sb.academic_group_label}
                      </p>
                    </div>
                    <span className="font-mono text-xs text-ink-muted">
                      {sb.canonical_key}
                    </span>
                  </li>
                ))}
              </ul>

              <label className="flex items-center gap-2 text-sm font-medium text-ink-strong">
                <input
                  type="checkbox"
                  checked={confirmAutoCreateSubBatches}
                  onChange={(event) =>
                    setConfirmAutoCreateSubBatches(event.target.checked)
                  }
                  className="h-4 w-4 rounded-xs border border-border-control"
                />
                <span>
                  Confirm creation of{" "}
                  {preflightResult.auto_create_sub_batches?.length ?? 0} missing{" "}
                  {(preflightResult.auto_create_sub_batches?.length ?? 0) === 1
                    ? "sub-batch"
                    : "sub-batches"}
                </span>
              </label>
            </div>
          ) : null}

          {preflightResult.operation === "PROGRESSION" &&
          (preflightResult.cohort_transitions?.length ?? 0) > 0 ? (
            <div className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-4">
              <h3 className="text-sm font-semibold text-ink-strong">
                Target cohort transitions
              </h3>
              <ul className="divide-y divide-border-hairline rounded-sm border border-border-hairline bg-surface">
                {(preflightResult.cohort_transitions ?? []).map((ct) => (
                  <li
                    key={ct.target_group_id ?? ct.target_label}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
                  >
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium text-ink-strong">
                        {ct.target_label}
                      </span>
                      {ct.is_intake_change ? (
                        <span className="inline-flex items-center rounded-pill border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-body">
                          Intake change
                        </span>
                      ) : null}
                    </div>
                    <span className="text-xs font-medium tabular-nums text-ink-muted">
                      {ct.student_count}{" "}
                      {ct.student_count === 1 ? "student" : "students"}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}

          <div
            role="tablist"
            aria-label="Filter preflight rows"
            className="flex flex-wrap gap-2"
          >
            {(
              [
                {
                  key: "ALL",
                  label: `All (${preflightResult.total_rows})`,
                },
                {
                  key: "VALID",
                  label: `Valid (${preflightResult.valid_rows})`,
                },
                {
                  key: "SKIPPED_EXISTING",
                  label: `Skipped (${preflightResult.skipped_existing_rows ?? 0})`,
                },
                {
                  key: "INVALID",
                  label: `Invalid (${preflightResult.invalid_rows})`,
                },
              ] as const
            ).map((tab) => {
              const active = preflightFilter === tab.key;
              return (
                <button
                  key={tab.key}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => {
                    setPreflightFilter(tab.key);
                    setPreflightPage(1);
                  }}
                  className={`inline-flex h-8 items-center rounded-sm px-3 text-xs font-medium tabular-nums ${
                    active
                      ? "bg-primary text-surface"
                      : "border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
                  }`}
                >
                  {tab.label}
                </button>
              );
            })}
          </div>

          {filteredPreflightRows.length === 0 ? (
            <p className="text-sm text-ink-muted">
              No matching rows in this preview filter.
            </p>
          ) : (
            <>
              <div className="overflow-x-auto rounded-sm border border-border-hairline">
                <table className="w-full border-collapse text-left text-sm">
                  <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                    <tr className="border-b border-border-hairline">
                      <th scope="col" className="px-3 py-2.5">
                        Row
                      </th>
                      {preflightResult.headers.map((h) => (
                        <th
                          key={h}
                          scope="col"
                          className="px-3 py-2.5 font-mono"
                        >
                          {h}
                        </th>
                      ))}
                      <th scope="col" className="px-3 py-2.5">
                        Status
                      </th>
                      <th scope="col" className="px-3 py-2.5">
                        Details
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border-hairline">
                    {pagedPreflightRows.map((row) => (
                      <tr key={row.row_number} className="hover:bg-canvas">
                        <td className="px-3 py-2 tabular-nums text-ink-muted">
                          {row.row_number}
                        </td>
                        {preflightResult.headers.map((h) => (
                          <td
                            key={h}
                            className="px-3 py-2 text-xs text-ink-strong"
                          >
                            {row.values ? (row.values[h] ?? "") : "—"}
                          </td>
                        ))}
                        <td className="px-3 py-2">
                          <span
                            className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${preflightStatusClasses(
                              row.status,
                            )}`}
                          >
                            {row.status}
                          </span>
                        </td>
                        <td className="px-3 py-2 text-xs text-status-red-text">
                          {row.error_code ? (
                            <span className="mr-1.5 font-mono font-semibold">
                              {row.error_code}
                            </span>
                          ) : null}
                          {row.error_message ?? ""}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              {preflightTotalPages > 1 ? (
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-ink-muted">
                  <span className="tabular-nums">
                    Page {safePreflightPage} of {preflightTotalPages}
                  </span>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={safePreflightPage <= 1}
                      onClick={() =>
                        setPreflightPage((p) => Math.max(1, p - 1))
                      }
                      className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                    >
                      <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
                      <span>Previous</span>
                    </button>
                    <button
                      type="button"
                      disabled={safePreflightPage >= preflightTotalPages}
                      onClick={() =>
                        setPreflightPage((p) =>
                          Math.min(preflightTotalPages, p + 1),
                        )
                      }
                      className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                    >
                      <span>Next</span>
                      <ChevronRight
                        className="h-3.5 w-3.5"
                        aria-hidden="true"
                      />
                    </button>
                  </div>
                </div>
              ) : null}
            </>
          )}

          <div className="flex flex-wrap items-center gap-3">
            <button
              type="button"
              disabled={runImportDisabled}
              onClick={() => {
                void handleExecuteImport();
              }}
              className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
            >
              <Play className="h-4 w-4" aria-hidden="true" />
              <span>{executing ? "Running import..." : "Run import"}</span>
            </button>
          </div>
        </section>
      ) : null}

      {executeResult ? (
        <section
          aria-labelledby="import-results-heading"
          className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2
              id="import-results-heading"
              className="text-lg font-semibold text-ink-strong"
            >
              5. Import results
            </h2>
            <div className="flex flex-wrap items-center gap-2 text-xs font-medium tabular-nums">
              <span className="rounded-xs border border-border-hairline bg-surface-muted px-2.5 py-1 text-ink-strong">
                Total: {executeResult.total_rows}
              </span>
              <span className="rounded-xs border border-status-green-border bg-status-green-soft px-2.5 py-1 text-status-green-text">
                Succeeded: {executeResult.succeeded_rows}
              </span>
              <span className="rounded-xs border border-status-slate-border bg-status-slate-soft px-2.5 py-1 text-status-slate-text">
                Skipped: {executeResult.skipped_existing_rows ?? 0}
              </span>
              <span className="rounded-xs border border-status-red-border bg-status-red-soft px-2.5 py-1 text-status-red-text">
                Failed: {executeResult.failed_rows}
              </span>
            </div>
          </div>

          {(executeResult.ignored_columns ?? []).length > 0 ? (
            <div className="rounded-sm border border-border-hairline bg-surface-muted px-3 py-2 text-xs text-ink-body">
              <span className="font-semibold text-ink-strong">
                Ignored columns:{" "}
              </span>
              <span className="font-mono">
                {executeResult.ignored_columns.join(", ")}
              </span>
            </div>
          ) : null}

          {executeResult.created_groups.length > 0 ? (
            <AlertBanner
              variant="success"
              title="Created academic groups"
              message={`Created ${executeResult.created_groups.length} new academic ${executeResult.created_groups.length === 1 ? "group" : "groups"}: ${executeResult.created_groups.map((g) => g.label).join(", ")}`}
            />
          ) : null}

          <div className="flex flex-wrap items-center gap-3">
            {executeResult.error_csv ? (
              <button
                type="button"
                onClick={handleDownloadErrorCsv}
                className="inline-flex h-10 items-center gap-2 rounded-sm border border-status-red-border bg-surface px-4 text-sm font-medium text-status-red-text hover:bg-status-red-soft"
              >
                <Download className="h-4 w-4" aria-hidden="true" />
                <span>Download error CSV</span>
              </button>
            ) : null}

            <button
              type="button"
              onClick={handleReset}
              className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
            >
              <RotateCcw className="h-4 w-4" aria-hidden="true" />
              <span>Start new import</span>
            </button>
          </div>

          <div
            role="tablist"
            aria-label="Filter import result rows"
            className="flex flex-wrap gap-2"
          >
            {(
              [
                {
                  key: "ALL",
                  label: `All (${executeResult.total_rows})`,
                },
                {
                  key: "SUCCEEDED",
                  label: `Succeeded (${executeResult.succeeded_rows})`,
                },
                {
                  key: "SKIPPED_EXISTING",
                  label: `Skipped (${executeResult.skipped_existing_rows ?? 0})`,
                },
                {
                  key: "FAILED",
                  label: `Failed (${executeResult.failed_rows})`,
                },
              ] as const
            ).map((tab) => {
              const active = executeFilter === tab.key;
              return (
                <button
                  key={tab.key}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => {
                    setExecuteFilter(tab.key);
                    setExecutePage(1);
                  }}
                  className={`inline-flex h-8 items-center rounded-sm px-3 text-xs font-medium tabular-nums ${
                    active
                      ? "bg-primary text-surface"
                      : "border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
                  }`}
                >
                  {tab.label}
                </button>
              );
            })}
          </div>

          {filteredExecuteRows.length === 0 ? (
            <p className="text-sm text-ink-muted">
              No matching rows in this result filter.
            </p>
          ) : (
            <>
              <div className="overflow-x-auto rounded-sm border border-border-hairline">
                <table className="w-full border-collapse text-left text-sm">
                  <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                    <tr className="border-b border-border-hairline">
                      <th scope="col" className="px-3 py-2.5">
                        Row
                      </th>
                      <th scope="col" className="px-3 py-2.5">
                        Status
                      </th>
                      <th scope="col" className="px-3 py-2.5">
                        Error code
                      </th>
                      <th scope="col" className="px-3 py-2.5">
                        Details
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border-hairline">
                    {pagedExecuteRows.map((row) => (
                      <tr key={row.row_number} className="hover:bg-canvas">
                        <td className="px-3 py-2 tabular-nums text-ink-muted">
                          {row.row_number}
                        </td>
                        <td className="px-3 py-2">
                          <span
                            className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${executeStatusClasses(
                              row.status,
                            )}`}
                          >
                            {row.status}
                          </span>
                        </td>
                        <td className="px-3 py-2 font-mono text-xs text-ink-strong">
                          {row.error_code ?? ""}
                        </td>
                        <td className="px-3 py-2 text-xs text-status-red-text">
                          {row.error_message ?? ""}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              {executeTotalPages > 1 ? (
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-ink-muted">
                  <span className="tabular-nums">
                    Page {safeExecutePage} of {executeTotalPages}
                  </span>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={safeExecutePage <= 1}
                      onClick={() => setExecutePage((p) => Math.max(1, p - 1))}
                      className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                    >
                      <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
                      <span>Previous</span>
                    </button>
                    <button
                      type="button"
                      disabled={safeExecutePage >= executeTotalPages}
                      onClick={() =>
                        setExecutePage((p) =>
                          Math.min(executeTotalPages, p + 1),
                        )
                      }
                      className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                    >
                      <span>Next</span>
                      <ChevronRight
                        className="h-3.5 w-3.5"
                        aria-hidden="true"
                      />
                    </button>
                  </div>
                </div>
              ) : null}
            </>
          )}
        </section>
      ) : null}

      {ambiguousSheets && ambiguousSheets.length > 0 ? (
        <dialog
          ref={sheetPickerDialogRef}
          aria-labelledby="sheet-picker-title"
          onCancel={(event) => {
            event.preventDefault();
            handleCloseSheetPicker();
          }}
          className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
        >
          <form
            onSubmit={(event) => {
              event.preventDefault();
              void handleConfirmSheetSelection();
            }}
            className="space-y-4"
          >
            <div className="flex items-center justify-between border-b border-border-hairline pb-3">
              <h2
                id="sheet-picker-title"
                className="text-lg font-semibold text-ink-strong"
              >
                Select worksheet to import
              </h2>
              <button
                type="button"
                onClick={handleCloseSheetPicker}
                aria-label="Close worksheet dialog"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </button>
            </div>

            <p className="text-sm text-ink-muted">
              This workbook contains multiple visible non-empty worksheets.
              Choose one sheet to load into the column mapper.
            </p>

            <fieldset className="space-y-2">
              <legend className="text-xs font-semibold uppercase tracking-wider text-ink-muted">
                Visible worksheets
              </legend>
              {ambiguousSheets.map((sheet) => (
                <label
                  key={sheet}
                  className={`flex cursor-pointer items-center gap-2.5 rounded-sm border px-3 py-2 text-sm ${
                    selectedSheetName === sheet
                      ? "border-primary bg-surface-tint font-medium text-ink-strong"
                      : "border-border-hairline bg-canvas text-ink-body hover:bg-surface-muted"
                  }`}
                >
                  <input
                    type="radio"
                    name="workbook-sheet"
                    value={sheet}
                    checked={selectedSheetName === sheet}
                    onChange={() => setSelectedSheetName(sheet)}
                    className="h-4 w-4 border border-border-control text-primary"
                  />
                  <span>{sheet}</span>
                </label>
              ))}
            </fieldset>

            <div className="flex items-center justify-end gap-2 border-t border-border-hairline pt-3">
              <button
                type="button"
                onClick={handleCloseSheetPicker}
                className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={parsingSpreadsheet || !selectedSheetName}
                className="inline-flex h-9 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
              >
                {parsingSpreadsheet ? "Parsing sheet..." : "Import sheet"}
              </button>
            </div>
          </form>
        </dialog>
      ) : null}
    </div>
  );
}
