import {
  ChevronLeft,
  ChevronRight,
  Download,
  Play,
  RotateCcw,
} from "lucide-react";
import { useMemo, useState } from "react";
import type {
  ImportExecuteResponse,
  ImportPreflightResponse,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  type ExecuteFilter,
  IMPORT_RESULTS_PAGE_SIZE,
  importStatusClasses,
  type PreflightFilter,
} from "@/features/imports/importHelpers";

/** Stages 3-5 of bulk import: preflight validation table, execute gate, and final result audit. */
export function ImportsPreflightExecuteSection({
  preflightResult,
  executeResult,
  confirmAutoCreate,
  confirmAutoCreateSubBatches,
  executing,
  onConfirmAutoCreateChange,
  onConfirmAutoCreateSubBatchesChange,
  onExecuteImport,
  onDownloadErrorCsv,
  onReset,
}: {
  preflightResult: ImportPreflightResponse | null;
  executeResult: ImportExecuteResponse | null;
  confirmAutoCreate: boolean;
  confirmAutoCreateSubBatches: boolean;
  executing: boolean;
  onConfirmAutoCreateChange: (checked: boolean) => void;
  onConfirmAutoCreateSubBatchesChange: (checked: boolean) => void;
  onExecuteImport: () => Promise<void>;
  onDownloadErrorCsv: () => void;
  onReset: () => void;
}) {
  const [preflightFilter, setPreflightFilter] =
    useState<PreflightFilter>("ALL");
  const [preflightPage, setPreflightPage] = useState(1);
  const [executeFilter, setExecuteFilter] = useState<ExecuteFilter>("ALL");
  const [executePage, setExecutePage] = useState(1);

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
    Math.ceil(filteredPreflightRows.length / IMPORT_RESULTS_PAGE_SIZE),
  );
  const safePreflightPage = Math.min(preflightPage, preflightTotalPages);
  const pagedPreflightRows = useMemo(() => {
    const start = (safePreflightPage - 1) * IMPORT_RESULTS_PAGE_SIZE;
    return filteredPreflightRows.slice(start, start + IMPORT_RESULTS_PAGE_SIZE);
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
    Math.ceil(filteredExecuteRows.length / IMPORT_RESULTS_PAGE_SIZE),
  );
  const safeExecutePage = Math.min(executePage, executeTotalPages);
  const pagedExecuteRows = useMemo(() => {
    const start = (safeExecutePage - 1) * IMPORT_RESULTS_PAGE_SIZE;
    return filteredExecuteRows.slice(start, start + IMPORT_RESULTS_PAGE_SIZE);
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

  return (
    <>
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
                    onConfirmAutoCreateChange(event.target.checked)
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
                    onConfirmAutoCreateSubBatchesChange(event.target.checked)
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

          <Tabs
            value={preflightFilter}
            onValueChange={(val) => {
              if (
                val === "ALL" ||
                val === "VALID" ||
                val === "SKIPPED_EXISTING" ||
                val === "INVALID"
              ) {
                setPreflightFilter(val);
                setPreflightPage(1);
              }
            }}
          >
            <TabsList
              aria-label="Filter preflight rows"
              className="flex h-auto flex-wrap gap-2 border-0 bg-transparent p-0"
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
              ).map((tab) => (
                <TabsTrigger
                  key={tab.key}
                  value={tab.key}
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium tabular-nums text-ink-strong hover:bg-surface-muted data-[state=active]:border-transparent data-[state=active]:bg-primary data-[state=active]:text-surface data-[state=active]:shadow-none"
                >
                  {tab.label}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>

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
                            className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${importStatusClasses(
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
                void onExecuteImport();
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
                onClick={onDownloadErrorCsv}
                className="inline-flex h-10 items-center gap-2 rounded-sm border border-status-red-border bg-surface px-4 text-sm font-medium text-status-red-text hover:bg-status-red-soft"
              >
                <Download className="h-4 w-4" aria-hidden="true" />
                <span>Download error CSV</span>
              </button>
            ) : null}

            <button
              type="button"
              onClick={onReset}
              className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
            >
              <RotateCcw className="h-4 w-4" aria-hidden="true" />
              <span>Start new import</span>
            </button>
          </div>

          <Tabs
            value={executeFilter}
            onValueChange={(val) => {
              if (
                val === "ALL" ||
                val === "SUCCEEDED" ||
                val === "SKIPPED_EXISTING" ||
                val === "FAILED"
              ) {
                setExecuteFilter(val);
                setExecutePage(1);
              }
            }}
          >
            <TabsList
              aria-label="Filter import result rows"
              className="flex h-auto flex-wrap gap-2 border-0 bg-transparent p-0"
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
              ).map((tab) => (
                <TabsTrigger
                  key={tab.key}
                  value={tab.key}
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium tabular-nums text-ink-strong hover:bg-surface-muted data-[state=active]:border-transparent data-[state=active]:bg-primary data-[state=active]:text-surface data-[state=active]:shadow-none"
                >
                  {tab.label}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>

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
                            className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${importStatusClasses(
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
    </>
  );
}
