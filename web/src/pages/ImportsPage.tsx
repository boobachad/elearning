import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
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
  ApiRequestError,
  apiClient,
  type CsvOperation,
  type ImportExecuteResponse,
  type ImportPreflightResponse,
  type ImportTemplate,
  toApiRequestError,
} from "../api/client";
import { AlertBanner } from "../components/AlertBanner";
import { Combobox, type ComboboxOption } from "../components/Combobox";
import { type CsvImportStep, CsvStepper } from "../components/CsvStepper";
import {
  readStagedBasketGroups,
  writeStagedBasketGroups,
} from "../components/SelectionBasket";

const VALID_OPERATIONS: ReadonlySet<CsvOperation> = new Set([
  "ACADEMIC_GROUP_CREATE",
  "STUDENT_ONBOARDING",
  "PROGRESSION",
  "CORRECTION",
  "SUBJECT_CONTEXT_ASSIGNMENT",
  "SPECIAL_GROUP_MEMBERSHIP",
  "EMPLOYEE_ONBOARDING",
]);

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

/** 5-stage CSV bulk import workspace for all 7 institutional templates and Selection Basket integration. */
export function ImportsPage() {
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const initialOpParam = searchParams.get("operation");
  const initialOp: CsvOperation =
    initialOpParam && VALID_OPERATIONS.has(initialOpParam as CsvOperation)
      ? (initialOpParam as CsvOperation)
      : "STUDENT_ONBOARDING";

  const [selectedOp, setSelectedOp] = useState<CsvOperation>(initialOp);
  const [csvText, setCsvText] = useState("");
  const [fileName, setFileName] = useState<string | null>(null);
  const [stagedGroups, setStagedGroups] = useState<AcademicGroup[]>(() =>
    readStagedBasketGroups(),
  );
  const [groupPickerValue, setGroupPickerValue] = useState("");
  const [preflightResult, setPreflightResult] =
    useState<ImportPreflightResponse | null>(null);
  const [executeResult, setExecuteResult] =
    useState<ImportExecuteResponse | null>(null);
  const [confirmAutoCreate, setConfirmAutoCreate] = useState(false);
  const [preflighting, setPreflighting] = useState(false);
  const [executing, setExecuting] = useState(false);
  const [downloadingOp, setDownloadingOp] = useState<CsvOperation | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  useEffect(() => {
    const paramOp = searchParams.get("operation");
    if (paramOp && VALID_OPERATIONS.has(paramOp as CsvOperation)) {
      setSelectedOp(paramOp as CsvOperation);
    }
  }, [searchParams]);

  const templatesQuery = useQuery({
    queryKey: ["imports", "templates"],
    queryFn: async (): Promise<ImportTemplate[]> => {
      const res = await apiClient.GET("/api/v1/imports/templates");
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load CSV import templates.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const selectedTemplate = useMemo(
    () =>
      (templatesQuery.data ?? []).find((t) => t.operation === selectedOp) ??
      null,
    [selectedOp, templatesQuery.data],
  );

  const needsGroupPicker =
    selectedTemplate?.requires_academic_group_ids === true ||
    selectedOp === "SUBJECT_CONTEXT_ASSIGNMENT";

  const openGroupsQuery = useQuery({
    queryKey: ["imports", "open-academic-groups"],
    enabled: needsGroupPicker,
    queryFn: async (): Promise<AcademicGroup[]> => {
      const res = await apiClient.GET("/api/v1/academic-groups", {
        params: { query: { lifecycle: "OPEN" } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load open academic groups.",
        );
      }
      return res.data.items;
    },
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

  const currentStep: CsvImportStep = useMemo(() => {
    if (executeResult) {
      return 5;
    }
    if (executing) {
      return 4;
    }
    if (preflightResult) {
      return preflightResult.auto_create_groups.length > 0 ? 3 : 2;
    }
    return 1;
  }, [executeResult, executing, preflightResult]);

  const updateStagedGroups = (next: AcademicGroup[]) => {
    setStagedGroups(next);
    writeStagedBasketGroups(next);
  };

  const handleSelectOperation = (op: CsvOperation) => {
    setSelectedOp(op);
    setPreflightResult(null);
    setExecuteResult(null);
    setConfirmAutoCreate(false);
    setActionError(null);
    setSearchParams({ operation: op }, { replace: true });
  };

  const handleFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (!file) {
      return;
    }
    setActionError(null);
    setPreflightResult(null);
    setExecuteResult(null);
    setConfirmAutoCreate(false);
    setFileName(file.name);
    const text = await file.text();
    setCsvText(text);
  };

  const handleDownloadTemplate = async (op: CsvOperation) => {
    setActionError(null);
    setDownloadingOp(op);
    try {
      const res = await apiClient.GET(
        "/api/v1/imports/templates/{operation}/download",
        {
          params: { path: { operation: op } },
          parseAs: "blob",
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to download CSV template.",
        );
      }
      const blob =
        res.data instanceof Blob
          ? res.data
          : new Blob([String(res.data)], { type: "text/csv;charset=utf-8" });
      const filename = parseDownloadFilename(
        res.response.headers.get("Content-Disposition"),
        `${op.toLowerCase()}_template.csv`,
      );
      triggerCsvDownload(filename, blob);
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to download CSV template.",
      );
    } finally {
      setDownloadingOp(null);
    }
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
    updateStagedGroups([...stagedGroups, found]);
  };

  const handleRemoveGroup = (groupId: string) => {
    updateStagedGroups(stagedGroups.filter((g) => g.id !== groupId));
  };

  const handleRunPreflight = async () => {
    setActionError(null);
    setExecuteResult(null);
    setConfirmAutoCreate(false);
    if (!csvText.trim()) {
      setActionError("Upload a CSV file or paste CSV content first.");
      return;
    }
    if (needsGroupPicker && stagedGroups.length === 0) {
      setActionError(
        "Select at least one academic group before running preflight.",
      );
      return;
    }

    setPreflighting(true);
    try {
      const res = await apiClient.POST("/api/v1/imports/preflight", {
        body: {
          operation: selectedOp,
          csv_text: csvText,
          academic_group_ids: needsGroupPicker
            ? stagedGroups.map((g) => g.id)
            : undefined,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "CSV preflight failed.",
        );
      }
      setPreflightResult(res.data);
    } catch (err) {
      setPreflightResult(null);
      setActionError(
        err instanceof ApiRequestError ? err.message : "CSV preflight failed.",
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
    try {
      const res = await apiClient.POST("/api/v1/imports/execute", {
        body: {
          operation: selectedOp,
          csv_text: csvText,
          academic_group_ids: needsGroupPicker
            ? stagedGroups.map((g) => g.id)
            : undefined,
          confirm_auto_create_groups: confirmAutoCreate,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "CSV import failed.",
        );
      }
      setExecuteResult(res.data);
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
        err instanceof ApiRequestError ? err.message : "CSV import failed.",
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
    setPreflightResult(null);
    setExecuteResult(null);
    setConfirmAutoCreate(false);
    setActionError(null);
  };

  const templatesError =
    templatesQuery.error instanceof ApiRequestError
      ? templatesQuery.error.message
      : templatesQuery.error
        ? "Unable to load CSV import templates."
        : null;

  const autoCreateCount = preflightResult?.auto_create_groups.length ?? 0;
  const runImportDisabled =
    executing ||
    !preflightResult ||
    preflightResult.valid_rows === 0 ||
    (autoCreateCount > 0 && !confirmAutoCreate);

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <div className="space-y-1">
          <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
            CSV imports
          </h1>
          <p className="text-sm text-ink-muted">
            Download a UTF-8 CSV template, validate rows before writing, and
            export failed rows safely.
          </p>
        </div>
      </header>

      <CsvStepper currentStep={currentStep} />

      {templatesError ? (
        <AlertBanner variant="error" message={templatesError} />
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
        className="space-y-3 rounded-md border border-border-hairline bg-surface p-5"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2
            id="templates-heading"
            className="text-lg font-semibold text-ink-strong"
          >
            1. Choose an import template
          </h2>
          <span className="text-xs font-medium tabular-nums text-ink-muted">
            {(templatesQuery.data ?? []).length} templates
          </span>
        </div>

        {templatesQuery.isPending ? (
          <div className="grid gap-3 md:grid-cols-2" aria-busy="true">
            <div className="h-24 rounded-sm bg-surface-muted animate-pulse" />
            <div className="h-24 rounded-sm bg-surface-muted animate-pulse" />
          </div>
        ) : (
          <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
            {(templatesQuery.data ?? []).map((tmpl) => {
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
                        <span className="inline-flex shrink-0 items-center rounded-xs border border-primary bg-primary-soft px-2 py-0.5 text-xs font-medium text-rail-navy">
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
                      <span>Download CSV template</span>
                    </button>
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </section>

      {needsGroupPicker ? (
        <section
          aria-labelledby="target-groups-heading"
          className="space-y-4 rounded-md border border-border-hairline bg-surface p-5"
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2
                id="target-groups-heading"
                className="text-base font-semibold text-ink-strong"
              >
                Target academic groups ({stagedGroups.length} selected)
              </h2>
              <p className="text-sm text-ink-muted">
                Subjects in the CSV will be mapped idempotently to these
                selected academic groups.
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
                  onClick={() => updateStagedGroups([])}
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
                2. Upload CSV data
              </h2>
              <p className="text-sm text-ink-muted">
                Selected template:{" "}
                <span className="font-medium text-ink-strong">
                  {selectedTemplate?.label ?? selectedOp}
                </span>
                . Leading UTF-8 BOM is stripped automatically.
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
                Upload CSV file
              </label>
              <input
                id="csv-file-input"
                type="file"
                accept=".csv,text/csv"
                onChange={(event) => {
                  void handleFileChange(event);
                }}
                className="block w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong file:mr-3 file:rounded-sm file:border-0 file:bg-primary-soft file:px-3 file:py-1 file:text-xs file:font-medium file:text-rail-navy"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="csv-text-input"
              className="block text-sm font-medium text-ink-strong"
            >
              CSV content
            </label>
            <textarea
              id="csv-text-input"
              rows={6}
              value={csvText}
              onChange={(event) => {
                setCsvText(event.target.value);
                setPreflightResult(null);
                setExecuteResult(null);
                setConfirmAutoCreate(false);
              }}
              placeholder={
                selectedTemplate
                  ? selectedTemplate.headers.join(",")
                  : "Paste CSV rows with header line"
              }
              className="w-full rounded-sm border border-border-control bg-surface p-3 font-mono text-xs text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <button
              type="button"
              disabled={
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
              <span>{preflighting ? "Checking CSV..." : "Run preflight"}</span>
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
              <span className="rounded-xs border border-status-red-border bg-status-red-soft px-2.5 py-1 text-status-red-text">
                Invalid: {preflightResult.invalid_rows}
              </span>
            </div>
          </div>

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

          {preflightResult.rows.length === 0 ? (
            <p className="text-sm text-ink-muted">No data rows found in CSV.</p>
          ) : (
            <div className="overflow-x-auto rounded-sm border border-border-hairline">
              <table className="w-full border-collapse text-left text-sm">
                <thead className="bg-surface-muted text-xs font-semibold uppercase tracking-wide text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-3 py-2.5">
                      Row
                    </th>
                    {preflightResult.headers.map((h) => (
                      <th key={h} scope="col" className="px-3 py-2.5 font-mono">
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
                  {preflightResult.rows.map((row) => (
                    <tr key={row.row_number} className="hover:bg-canvas">
                      <td className="px-3 py-2 tabular-nums text-ink-muted">
                        {row.row_number}
                      </td>
                      {preflightResult.headers.map((h) => (
                        <td
                          key={h}
                          className="px-3 py-2 text-xs text-ink-strong"
                        >
                          {row.values[h] ?? ""}
                        </td>
                      ))}
                      <td className="px-3 py-2">
                        <span
                          className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${
                            row.status === "VALID"
                              ? "border-status-green-border bg-status-green-soft text-status-green-text"
                              : "border-status-red-border bg-status-red-soft text-status-red-text"
                          }`}
                        >
                          {row.status}
                        </span>
                      </td>
                      <td className="px-3 py-2 text-xs text-status-red-text">
                        {row.error_message ?? ""}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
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
              <span className="rounded-xs border border-status-red-border bg-status-red-soft px-2.5 py-1 text-status-red-text">
                Failed: {executeResult.failed_rows}
              </span>
            </div>
          </div>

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
                {executeResult.results.map((row) => (
                  <tr key={row.row_number} className="hover:bg-canvas">
                    <td className="px-3 py-2 tabular-nums text-ink-muted">
                      {row.row_number}
                    </td>
                    <td className="px-3 py-2">
                      <span
                        className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${
                          row.status === "SUCCEEDED"
                            ? "border-status-green-border bg-status-green-soft text-status-green-text"
                            : "border-status-red-border bg-status-red-soft text-status-red-text"
                        }`}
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
        </section>
      ) : null}
    </div>
  );
}
