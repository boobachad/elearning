import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  CheckCircle2,
  Download,
  FileSpreadsheet,
  RotateCcw,
  Upload,
  X,
} from "lucide-react";
import { type ChangeEvent, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  type AcademicGroup,
  type AcademicHierarchyLevel,
  ApiRequestError,
  apiClient,
  type CsvOperation,
  type ImportExecuteResponse,
  type ImportPreflightResponse,
  type ImportTemplate,
  type ImportTemplateFormat,
  parseSpreadsheetImport,
  type TierLevelOptions,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useSelectionBasketStore } from "@/features/groups/SelectionBasketBar";
import { ImportsGroupPicker } from "@/features/imports/ImportsGroupPicker";
import { ImportsPreflightExecuteSection } from "@/features/imports/ImportsPreflightExecuteSection";
import {
  autoMapCsvHeaders,
  type BatchDefaultsState,
  buildColumnMappingPayload,
  buildImportDefaultsPayload,
  buildTierQueryPairs,
  EMPTY_BATCH_DEFAULTS,
  extractCsvHeaderRow,
  extractFileCsvMetadata,
  type FileCsvMeta,
  getOperationFieldSpec,
  IMPORT_TABS,
  type ImportTabKey,
  KNOWN_NON_TIER_HEADERS,
  normalizeHeaderKey,
  parseTierParams,
  type SubjectAssignmentMode,
  tabForOperation,
  VALID_OPERATIONS,
  validateColumnMapping,
} from "@/features/imports/importHelpers";
import { NONE_TIER_VALUE } from "@/lib/academicGroups";
import { parseDownloadFilename, triggerBlobDownload } from "@/lib/download";
import { formatBytes } from "@/lib/format";

/** 5-stage guided bulk import workspace (.csv / .xlsx) with 3 workflow tabs, prefix defaults, column mapper, and 50-row paginated preview. */
export function ImportsPage() {
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const paramOp = searchParams.get("operation");
  const selectedOp: CsvOperation =
    Array.from(VALID_OPERATIONS).find((op) => op === paramOp) ??
    "STUDENT_ONBOARDING";
  const activeTab = tabForOperation(selectedOp);
  const pinnedTiers = useMemo(
    () => parseTierParams(searchParams.getAll("tier")),
    [searchParams],
  );
  const [inputMode, setInputMode] = useState<"paste" | "file">("file");
  const [pasteCsvText, setPasteCsvText] = useState("");
  const fileCsvRef = useRef("");
  const [fileMeta, setFileMeta] = useState<FileCsvMeta | null>(null);
  const [manualMapping, setManualMapping] = useState<Record<string, string>>(
    {},
  );
  const [batchDefaults, setBatchDefaults] =
    useState<BatchDefaultsState>(EMPTY_BATCH_DEFAULTS);
  const [skipAlreadyOnboarded, setSkipAlreadyOnboarded] = useState(false);
  const [subjectMode, setSubjectMode] =
    useState<SubjectAssignmentMode>("basket");
  const { store: basketStore, items: stagedGroups } = useSelectionBasketStore();
  const [preflightResult, setPreflightResult] =
    useState<ImportPreflightResponse | null>(null);
  const [executeResult, setExecuteResult] =
    useState<ImportExecuteResponse | null>(null);
  const [confirmAutoCreate, setConfirmAutoCreate] = useState(false);
  const [confirmAutoCreateSubBatches, setConfirmAutoCreateSubBatches] =
    useState(false);
  const [templateFormat, setTemplateFormat] =
    useState<ImportTemplateFormat>("csv");
  const [downloadingOp, setDownloadingOp] = useState<CsvOperation | null>(null);
  const [parsingSpreadsheet, setParsingSpreadsheet] = useState(false);
  const [pendingSpreadsheetFile, setPendingSpreadsheetFile] =
    useState<File | null>(null);
  const [ambiguousSheets, setAmbiguousSheets] = useState<string[] | null>(null);
  const [selectedSheetName, setSelectedSheetName] = useState("");
  const [actionError, setActionError] = useState<string | null>(null);

  const templatesQuery = useQuery({
    queryKey: ["imports", "templates"],
    queryFn: async ({ signal }): Promise<ImportTemplate[]> => {
      const res = await apiClient.GET("/api/v1/imports/templates", { signal });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load import templates.",
        );
      }
      return res.data.items;
    },
  });

  const hierarchyQuery = useQuery({
    queryKey: ["imports", "academic-hierarchy"],
    queryFn: async ({ signal }): Promise<AcademicHierarchyLevel[]> => {
      const res = await apiClient.GET("/api/v1/academic-hierarchy", { signal });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load academic hierarchy.",
        );
      }
      return [...res.data.levels].sort((a, b) => a.position - b.position);
    },
  });

  const hierarchyLevels = hierarchyQuery.data ?? [];

  const tierQueryPairs = useMemo(
    () => buildTierQueryPairs(pinnedTiers, hierarchyLevels),
    [hierarchyLevels, pinnedTiers],
  );

  const tierOptionsQuery = useQuery({
    queryKey: ["imports", "tier-options", tierQueryPairs],
    enabled: hierarchyLevels.length > 0,
    queryFn: async ({ signal }): Promise<TierLevelOptions[]> => {
      const res = await apiClient.GET(
        "/api/v1/academic-groups/tier-options",
        tierQueryPairs.length > 0
          ? { params: { query: { tier: tierQueryPairs } }, signal }
          : { signal },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load hierarchy tier options.",
        );
      }
      return res.data.levels;
    },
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

  const activeHeaderSource =
    inputMode === "file" ? (fileMeta?.headerRow ?? "") : pasteCsvText;
  const csvHeaders = useMemo(
    () => extractCsvHeaderRow(activeHeaderSource),
    [activeHeaderSource],
  );
  const hasCsvPayload =
    inputMode === "file"
      ? fileMeta !== null && fileMeta.lineCount > 0
      : pasteCsvText.trim().length > 0;

  const fieldSpec = useMemo(
    () =>
      getOperationFieldSpec({
        op: selectedOp,
        levels: hierarchyLevels,
        templateHeaders: selectedTemplate?.headers ?? [],
        pinnedTiers,
        batch: batchDefaults,
      }),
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
      const manualVal = manualMapping[header];
      if (manualVal !== undefined) {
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
    if (!hasCsvPayload) {
      return null;
    }
    return validateColumnMapping({
      op: selectedOp,
      csvHeaders,
      mapping: effectiveMapping,
      spec: fieldSpec,
      tierKeys,
      pinnedTiers,
      subjectMode,
    });
  }, [
    csvHeaders,
    effectiveMapping,
    fieldSpec,
    hasCsvPayload,
    pinnedTiers,
    selectedOp,
    subjectMode,
    tierKeys,
  ]);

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
  };

  const applyLoadedFileCsv = (
    name: string,
    sizeBytes: number,
    rawText: string,
  ) => {
    fileCsvRef.current = rawText;
    setFileMeta(extractFileCsvMetadata(name, sizeBytes, rawText));
    setPasteCsvText("");
    setInputMode("file");
  };

  const clearLoadedFileCsv = () => {
    fileCsvRef.current = "";
    setFileMeta(null);
    setInputMode("paste");
  };

  const handleAddGroup = (group: AcademicGroup) => {
    if (stagedGroups.some((g) => g.id === group.id)) {
      return;
    }
    basketStore.add(group);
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
    setManualMapping({});
    resetValidationState();
    syncUrlParams(op, pinnedTiers);
  };

  const handleSelectTab = (tabKey: ImportTabKey) => {
    const tabDef = IMPORT_TABS.find((t) => t.key === tabKey);
    const firstOp = tabDef?.operations[0];
    if (tabDef && firstOp && !tabDef.operations.includes(selectedOp)) {
      handleSelectOperation(firstOp);
    }
  };

  const handleUpdatePinnedTiers = (nextTiers: Record<string, string>) => {
    resetValidationState();
    syncUrlParams(selectedOp, nextTiers);
  };

  const handleTierComboboxChange = (key: string, nextValue: string) => {
    const trimmed = nextValue.trim();
    const next = !trimmed
      ? Object.fromEntries(
          Object.entries(pinnedTiers).filter(([k]) => k !== key),
        )
      : { ...pinnedTiers, [key]: trimmed };
    handleUpdatePinnedTiers(next);
  };

  const handleRemovePinnedTier = (key: string) => {
    const next = Object.fromEntries(
      Object.entries(pinnedTiers).filter(([k]) => k !== key),
    );
    handleUpdatePinnedTiers(next);
  };

  const parseXlsxFile = async (file: File, sheetName?: string) => {
    setParsingSpreadsheet(true);
    setActionError(null);
    try {
      const parsed = await parseSpreadsheetImport(file, sheetName);
      const csvBytes = new TextEncoder().encode(parsed.csv_text).length;
      applyLoadedFileCsv(file.name, csvBytes, parsed.csv_text);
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
        const firstSheet = sheets[0];
        if (firstSheet !== undefined) {
          setPendingSpreadsheetFile(file);
          setAmbiguousSheets(sheets);
          setSelectedSheetName(firstSheet);
          return;
        }
      }
      setPendingSpreadsheetFile(null);
      setAmbiguousSheets(null);
      setSelectedSheetName("");
      clearLoadedFileCsv();
      setPasteCsvText("");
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
    if (!fileCsvRef.current.trim()) {
      clearLoadedFileCsv();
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
    const isXlsx =
      file.name.toLowerCase().endsWith(".xlsx") ||
      file.type ===
        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
    if (isXlsx) {
      await parseXlsxFile(file);
      return;
    }
    const text =
      typeof file.text === "function"
        ? await file.text()
        : await new Promise<string>((resolve, reject) => {
            const reader = new FileReader();
            reader.onload = () =>
              resolve(typeof reader.result === "string" ? reader.result : "");
            reader.onerror = () =>
              reject(reader.error ?? new Error("Unable to read file."));
            reader.readAsText(file);
          });
    applyLoadedFileCsv(file.name, file.size, text);
  };

  const handleSwitchToPaste = () => {
    clearLoadedFileCsv();
    setManualMapping({});
    resetValidationState();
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
      triggerBlobDownload(filename, blob);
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

  const getActiveCsvText = () =>
    inputMode === "file" ? fileCsvRef.current : pasteCsvText;

  const preflightMutation = useMutation({
    mutationFn: async (payloadCsv: string) => {
      const { columnMapping, defaults, skipFlag } = buildRequestExtras();
      const res = await apiClient.POST("/api/v1/imports/preflight", {
        body: {
          operation: selectedOp,
          csv_text: payloadCsv,
          ...(needsGroupPicker
            ? { academic_group_ids: stagedGroups.map((g) => g.id) }
            : {}),
          ...(columnMapping !== undefined
            ? { column_mapping: columnMapping }
            : {}),
          ...(defaults !== undefined ? { defaults } : {}),
          ...(skipFlag !== undefined
            ? { skip_already_onboarded: skipFlag }
            : {}),
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Import preflight failed.",
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setPreflightResult(data);
    },
    onError: (err) => {
      setPreflightResult(null);
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Import preflight failed.",
      );
    },
  });

  const executeMutation = useMutation({
    mutationFn: async () => {
      const { columnMapping, defaults, skipFlag } = buildRequestExtras();
      const res = await apiClient.POST("/api/v1/imports/execute", {
        body: {
          operation: selectedOp,
          csv_text: getActiveCsvText(),
          ...(needsGroupPicker
            ? { academic_group_ids: stagedGroups.map((g) => g.id) }
            : {}),
          confirm_auto_create_groups: confirmAutoCreate,
          confirm_auto_create_sub_batches: confirmAutoCreateSubBatches,
          ...(columnMapping !== undefined
            ? { column_mapping: columnMapping }
            : {}),
          ...(defaults !== undefined ? { defaults } : {}),
          ...(skipFlag !== undefined
            ? { skip_already_onboarded: skipFlag }
            : {}),
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Bulk import failed.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      setExecuteResult(data);
      toast.success(
        `Import finished: ${data.succeeded_rows} succeeded, ${data.failed_rows} failed.`,
      );
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["workspace-summary"] }),
        queryClient.invalidateQueries({ queryKey: ["academic-hierarchy"] }),
        queryClient.invalidateQueries({ queryKey: ["academic-groups"] }),
        queryClient.invalidateQueries({ queryKey: ["academic-group"] }),
        queryClient.invalidateQueries({ queryKey: ["subjects"] }),
        queryClient.invalidateQueries({ queryKey: ["people"] }),
        queryClient.invalidateQueries({ queryKey: ["special-groups"] }),
      ]);
    },
    onError: (err) => {
      setActionError(
        err instanceof ApiRequestError ? err.message : "Bulk import failed.",
      );
    },
  });

  const preflighting = preflightMutation.isPending;
  const executing = executeMutation.isPending;

  const activeStageLabel = useMemo(() => {
    if (executeResult) {
      return "Stage 5 of 5: Summary";
    }
    if (executing) {
      return "Stage 4 of 5: Executing";
    }
    if (preflightResult) {
      return preflightResult.auto_create_groups.length > 0 ||
        (preflightResult.auto_create_sub_batches?.length ?? 0) > 0
        ? "Stage 3 of 5: Confirm Auto-Creates"
        : "Stage 2 of 5: Preflight";
    }
    return "Stage 1 of 5: Upload";
  }, [executeResult, executing, preflightResult]);

  const handleRunPreflight = async () => {
    setActionError(null);
    setExecuteResult(null);
    setConfirmAutoCreate(false);
    setConfirmAutoCreateSubBatches(false);
    const payloadCsv = getActiveCsvText();
    if (!payloadCsv.trim()) {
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

    await preflightMutation.mutateAsync(payloadCsv).catch(() => undefined);
  };

  const handleExecuteImport = async () => {
    if (!preflightResult) {
      return;
    }
    setActionError(null);
    await executeMutation.mutateAsync().catch(() => undefined);
  };

  const handleDownloadErrorCsv = () => {
    if (!executeResult?.error_csv) {
      return;
    }
    const blob = new Blob([executeResult.error_csv], {
      type: "text/csv;charset=utf-8",
    });
    triggerBlobDownload(
      `${executeResult.operation.toLowerCase()}_errors.csv`,
      blob,
    );
  };

  const handleReset = () => {
    clearLoadedFileCsv();
    setPasteCsvText("");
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

  const activeTabDef = IMPORT_TABS.find((t) => t.key === activeTab) ?? {
    key: "day0" as const,
    label: "Day 0",
    description: "",
    operations: [] as readonly CsvOperation[],
  };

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
          <h1 className="page-title text-2xl sm:text-3xl">Bulk imports</h1>
          <p className="text-sm text-ink-muted">
            Download a CSV or Excel (.xlsx) template, map columns, validate rows
            before writing, and export failed rows safely.
          </p>
        </div>
      </header>

      <div className="inline-flex items-center gap-2 rounded-sm border border-border-hairline bg-surface px-3 py-1.5 text-xs font-semibold text-ink-strong">
        <span className="h-2 w-2 rounded-pill bg-primary" aria-hidden="true" />
        <span>{activeStageLabel}</span>
      </div>

      {templatesError ? (
        <AlertBanner variant="error" message={templatesError} />
      ) : null}
      {prefixConfigError ? (
        <AlertBanner variant="error" message={prefixConfigError} />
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
              className="inline-flex h-8 items-center gap-0.5 rounded-sm border border-border-hairline bg-surface-muted p-0.5"
            >
              {(["csv", "xlsx"] as const).map((fmt) => {
                const active = templateFormat === fmt;
                return (
                  <button
                    key={fmt}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setTemplateFormat(fmt)}
                    className={`inline-flex h-full items-center rounded-xs px-2.5 text-xs font-medium uppercase transition-colors duration-150 ${
                      active
                        ? "border border-border-hairline bg-surface text-ink-strong shadow-control"
                        : "border border-transparent text-ink-muted hover:text-ink-strong"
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

        <div className="border-b border-border-hairline pb-3">
          <Tabs
            value={activeTab}
            onValueChange={(value) => handleSelectTab(value as ImportTabKey)}
          >
            <TabsList
              aria-label="Import workflow categories"
              className="inline-flex h-9 flex-wrap items-center gap-0.5 rounded-sm border border-border-hairline bg-surface-muted p-0.5"
            >
              {IMPORT_TABS.map((tab) => (
                <TabsTrigger
                  key={tab.key}
                  id={`import-tab-${tab.key}`}
                  value={tab.key}
                  aria-controls={`import-tabpanel-${tab.key}`}
                  className="inline-flex h-full items-center rounded-xs border border-transparent px-3 text-xs font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong data-[state=active]:border-border-hairline data-[state=active]:bg-surface data-[state=active]:text-ink-strong data-[state=active]:shadow-control"
                >
                  {tab.label}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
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
              <div className="h-24 rounded-sm bg-surface-muted animate-pulse motion-reduce:animate-none" />
              <div className="h-24 rounded-sm bg-surface-muted animate-pulse motion-reduce:animate-none" />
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
                        className={`inline-flex h-8 items-center rounded-sm px-2.5 text-xs font-medium transition-colors duration-150 ${
                          isSelected
                            ? "border border-border-hairline bg-surface-muted text-ink-muted"
                            : "border border-border-control bg-surface text-ink-strong shadow-control hover:bg-surface-muted"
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
        <ImportsGroupPicker
          selectedOp={selectedOp}
          subjectMode={subjectMode}
          stagedGroups={stagedGroups}
          onSubjectModeChange={(next) => {
            setSubjectMode(next);
            setManualMapping({});
            resetValidationState();
          }}
          onAddGroup={handleAddGroup}
          onRemoveGroup={handleRemoveGroup}
          onClearStagedGroups={handleClearStagedGroups}
        />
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
            {fileMeta ? (
              <span className="rounded-xs border border-border-hairline bg-surface-muted px-2.5 py-1 text-xs font-medium text-ink-strong">
                {fileMeta.name}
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
            {inputMode === "file" && fileMeta ? (
              <section
                aria-label="Uploaded file sample preview"
                className="space-y-2 rounded-sm border border-border-hairline bg-canvas p-3.5"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
                    <span className="font-medium text-ink-strong">
                      Loaded file: {fileMeta.name}
                    </span>
                    <span className="tabular-nums">
                      ({formatBytes(fileMeta.sizeBytes)}, {fileMeta.lineCount}{" "}
                      {fileMeta.lineCount === 1 ? "line" : "lines"})
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={handleSwitchToPaste}
                    className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                  >
                    Switch to paste
                  </button>
                </div>
                <pre className="max-h-40 overflow-x-auto rounded-sm border border-border-hairline bg-surface p-2.5 font-mono text-xs text-ink-strong">
                  {fileMeta.sampleLines.join("\n")}
                </pre>
              </section>
            ) : (
              <>
                <label
                  htmlFor="csv-text-input"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Spreadsheet or CSV content
                </label>
                <textarea
                  id="csv-text-input"
                  rows={6}
                  value={pasteCsvText}
                  onChange={(event) => {
                    setInputMode("paste");
                    setPasteCsvText(event.target.value);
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
              </>
            )}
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
                        title={header}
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
                        Default cohort end date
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
              disabled={parsingSpreadsheet || preflighting}
              aria-disabled={
                parsingSpreadsheet ||
                preflighting ||
                !hasCsvPayload ||
                (needsGroupPicker && stagedGroups.length === 0)
              }
              onClick={() => {
                void handleRunPreflight();
              }}
              className="btn-tactile inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50 aria-disabled:opacity-50 aria-disabled:cursor-not-allowed"
            >
              <Upload className="h-4 w-4" aria-hidden="true" />
              <span>{preflighting ? "Checking rows…" : "Run preflight"}</span>
            </button>
            {hasCsvPayload || preflightResult ? (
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

      <ImportsPreflightExecuteSection
        key={
          preflightResult
            ? `${preflightResult.operation}-${preflightResult.rows.length}-${executeResult ? "exec" : "pre"}`
            : "empty"
        }
        preflightResult={preflightResult}
        executeResult={executeResult}
        confirmAutoCreate={confirmAutoCreate}
        confirmAutoCreateSubBatches={confirmAutoCreateSubBatches}
        executing={executing}
        onConfirmAutoCreateChange={setConfirmAutoCreate}
        onConfirmAutoCreateSubBatchesChange={setConfirmAutoCreateSubBatches}
        onExecuteImport={handleExecuteImport}
        onDownloadErrorCsv={handleDownloadErrorCsv}
        onReset={handleReset}
      />

      {ambiguousSheets && ambiguousSheets.length > 0 ? (
        <Dialog
          open={true}
          onOpenChange={(nextOpen) => {
            if (!nextOpen) {
              handleCloseSheetPicker();
            }
          }}
        >
          <DialogContent
            showCloseButton={false}
            aria-labelledby="sheet-picker-title"
            onInteractOutside={(event) => {
              event.preventDefault();
            }}
            className="m-auto w-full sm:max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover overscroll-contain"
          >
            <DialogTitle className="sr-only">
              Select worksheet to import
            </DialogTitle>
            <DialogDescription className="sr-only">
              Choose which spreadsheet worksheet to parse for bulk import.
            </DialogDescription>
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
          </DialogContent>
        </Dialog>
      ) : null}
    </div>
  );
}
