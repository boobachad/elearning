import { useQuery } from "@tanstack/react-query";
import {
  createColumnHelper,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { ChevronLeft, ChevronRight, Search } from "lucide-react";
import { useState } from "react";
import {
  type AuditLogEntry,
  type AuditLogListResponse,
  type AuditOutcomeFilter,
  apiClient,
  toApiRequestError,
} from "../api/client";
import { AlertBanner } from "../components/AlertBanner";

const PAGE_SIZE = 25;

const tableConfigFeatures = tableFeatures({});
const columnHelper = createColumnHelper<
  typeof tableConfigFeatures,
  AuditLogEntry
>();

function formatTimestamp(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return iso;
  }
  return d.toISOString().replace("T", " ").slice(0, 19);
}

function formatMetadataSummary(metadata: Record<string, unknown>): string {
  const entries = Object.entries(metadata);
  if (entries.length === 0) {
    return "—";
  }
  return entries
    .map(([key, value]) => {
      const serialized =
        typeof value === "string" ? value : JSON.stringify(value);
      return `${key}=${serialized}`;
    })
    .join(" · ");
}

function toFromDateTime(dateValue: string): string | undefined {
  if (!dateValue) {
    return undefined;
  }
  return `${dateValue}T00:00:00Z`;
}

function toToDateTime(dateValue: string): string | undefined {
  if (!dateValue) {
    return undefined;
  }
  return `${dateValue}T23:59:59Z`;
}

const columns = columnHelper.columns([
  columnHelper.accessor("created_at", {
    header: "Timestamp (UTC)",
    cell: (info) => (
      <span className="font-mono text-xs tabular-nums text-ink-body">
        {formatTimestamp(info.getValue())}
      </span>
    ),
  }),
  columnHelper.accessor("outcome", {
    header: "Outcome",
    cell: (info) => {
      const outcome = info.getValue();
      const badgeClasses =
        outcome === "SUCCESS"
          ? "border-status-green-border bg-status-green-soft text-status-green-text"
          : "border-status-red-border bg-status-red-soft text-status-red-text";
      return (
        <span
          className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${badgeClasses}`}
        >
          {outcome}
        </span>
      );
    },
  }),
  columnHelper.accessor("operation", {
    header: "Operation",
    cell: (info) => (
      <span className="font-mono text-xs font-medium text-ink-strong">
        {info.getValue()}
      </span>
    ),
  }),
  columnHelper.display({
    id: "actor",
    header: "Actor",
    cell: (info) => {
      const entry = info.row.original;
      return (
        <div className="space-y-0.5">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-sm font-medium text-ink-strong">
              {entry.actor_name || entry.actor_email || "Anonymous"}
            </span>
            <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-1.5 py-0.5 text-xs font-medium text-ink-strong">
              {entry.actor_active_role}
            </span>
          </div>
          {entry.actor_email && entry.actor_name ? (
            <p className="text-xs text-ink-muted">{entry.actor_email}</p>
          ) : null}
          {entry.actor_id ? (
            <p className="font-mono text-xs text-ink-muted">{entry.actor_id}</p>
          ) : null}
        </div>
      );
    },
  }),
  columnHelper.display({
    id: "target",
    header: "Target",
    cell: (info) => {
      const entry = info.row.original;
      return (
        <div className="space-y-0.5">
          <p className="text-xs font-medium text-ink-strong">
            {entry.target_type}
          </p>
          <p className="font-mono text-xs text-ink-muted">{entry.target_id}</p>
        </div>
      );
    },
  }),
  columnHelper.accessor("request_id", {
    header: "Request ID",
    cell: (info) => {
      const reqId = info.getValue();
      if (!reqId) {
        return <span className="text-xs text-ink-muted">—</span>;
      }
      return <span className="font-mono text-xs text-ink-muted">{reqId}</span>;
    },
  }),
  columnHelper.accessor("metadata", {
    header: "Details",
    cell: (info) => (
      <span className="block max-w-xs truncate font-mono text-xs text-ink-muted">
        {formatMetadataSummary(info.getValue())}
      </span>
    ),
  }),
]);

const EMPTY_ITEMS: AuditLogEntry[] = [];

/** Append-only audit log explorer restricted to ADMIN and MANAGEMENT active roles. */
export function AuditLogsPage() {
  const [outcome, setOutcome] = useState<AuditOutcomeFilter>("ALL");
  const [operationPrefix, setOperationPrefix] = useState("");
  const [searchQuery, setSearchQuery] = useState("");
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");
  const [offset, setOffset] = useState(0);

  const trimmedOperation = operationPrefix.trim();
  const trimmedQuery = searchQuery.trim();
  const fromIso = toFromDateTime(fromDate);
  const toIso = toToDateTime(toDate);

  const dateRangeInvalid =
    Boolean(fromDate) && Boolean(toDate) && fromDate > toDate;

  const { data, isPending, error } = useQuery({
    queryKey: [
      "audit-logs",
      outcome,
      trimmedOperation,
      trimmedQuery,
      fromIso ?? "",
      toIso ?? "",
      offset,
    ],
    enabled: !dateRangeInvalid,
    queryFn: async (): Promise<AuditLogListResponse> => {
      const res = await apiClient.GET("/api/v1/audit-logs", {
        params: {
          query: {
            outcome,
            operation: trimmedOperation || undefined,
            q: trimmedQuery || undefined,
            from: fromIso,
            to: toIso,
            limit: PAGE_SIZE,
            offset,
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load audit logs.",
        );
      }
      return res.data;
    },
    retry: false,
  });

  const rows = data?.items ?? EMPTY_ITEMS;
  const total = data?.total ?? 0;

  const table = useTable({
    features: tableConfigFeatures,
    columns,
    data: rows,
  });

  const hasActiveFilters =
    outcome !== "ALL" ||
    Boolean(trimmedOperation) ||
    Boolean(trimmedQuery) ||
    Boolean(fromDate) ||
    Boolean(toDate);

  const clearAllFilters = () => {
    setOutcome("ALL");
    setOperationPrefix("");
    setSearchQuery("");
    setFromDate("");
    setToDate("");
    setOffset(0);
  };

  const canGoPrev = offset > 0;
  const canGoNext = offset + rows.length < total;
  const rangeStart = total === 0 ? 0 : offset + 1;
  const rangeEnd = offset + rows.length;

  return (
    <div className="space-y-6">
      <header className="border-b border-border-hairline pb-4">
        <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
          Audit logs
        </h1>
      </header>

      <section
        aria-label="Filter audit logs"
        className="rounded-md border border-border-hairline bg-surface p-4"
      >
        <form
          onSubmit={(event) => event.preventDefault()}
          className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-6 lg:items-end"
        >
          <div className="space-y-1.5">
            <label
              htmlFor="audit-outcome"
              className="block text-sm font-medium text-ink-strong"
            >
              Outcome
            </label>
            <select
              id="audit-outcome"
              value={outcome}
              onChange={(event) => {
                setOutcome(event.target.value as AuditOutcomeFilter);
                setOffset(0);
              }}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <option value="ALL">All</option>
              <option value="SUCCESS">SUCCESS</option>
              <option value="FAILURE">FAILURE</option>
            </select>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="audit-operation"
              className="block text-sm font-medium text-ink-strong"
            >
              Operation prefix
            </label>
            <input
              id="audit-operation"
              type="text"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              value={operationPrefix}
              onChange={(event) => {
                setOperationPrefix(event.target.value);
                setOffset(0);
              }}
              placeholder="e.g. auth., session."
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          <div className="space-y-1.5 lg:col-span-2">
            <label
              htmlFor="audit-search"
              className="block text-sm font-medium text-ink-strong"
            >
              Search actor or target
            </label>
            <div className="relative">
              <Search
                className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
                aria-hidden="true"
              />
              <input
                id="audit-search"
                type="search"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                value={searchQuery}
                onChange={(event) => {
                  setSearchQuery(event.target.value);
                  setOffset(0);
                }}
                placeholder="Actor name, email, operation, or target ID"
                className="h-10 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="audit-from"
              className="block text-sm font-medium text-ink-strong"
            >
              From date
            </label>
            <input
              id="audit-from"
              type="date"
              value={fromDate}
              onChange={(event) => {
                setFromDate(event.target.value);
                setOffset(0);
              }}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="audit-to"
              className="block text-sm font-medium text-ink-strong"
            >
              To date
            </label>
            <input
              id="audit-to"
              type="date"
              value={toDate}
              onChange={(event) => {
                setToDate(event.target.value);
                setOffset(0);
              }}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          {hasActiveFilters ? (
            <div className="lg:col-span-6">
              <button
                type="button"
                onClick={clearAllFilters}
                className="inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3.5 text-sm font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                Clear filters
              </button>
            </div>
          ) : null}
        </form>
      </section>

      {dateRangeInvalid ? (
        <AlertBanner
          variant="error"
          message="From date must be on or before To date."
        />
      ) : null}

      {error ? (
        <AlertBanner
          variant="error"
          message={
            error instanceof Error
              ? error.message
              : "Unable to load audit logs."
          }
        />
      ) : null}

      <section
        aria-label="Audit log records"
        className="overflow-hidden rounded-md border border-border-hairline bg-surface"
      >
        {isPending && !dateRangeInvalid ? (
          <div className="space-y-2 p-4" aria-busy="true">
            <div className="h-9 rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse" />
          </div>
        ) : rows.length === 0 ? (
          <div className="flex flex-col items-start gap-3 p-6">
            <p className="text-sm text-ink-muted">
              {hasActiveFilters
                ? "No audit logs match the current filters."
                : "No audit logs recorded yet."}
            </p>
            {hasActiveFilters ? (
              <button
                type="button"
                onClick={clearAllFilters}
                className="inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                Clear filters
              </button>
            ) : null}
          </div>
        ) : (
          <>
            <div className="overflow-x-auto">
              <table className="min-w-full border-collapse text-left text-sm">
                <thead className="sticky top-0 border-b border-border-hairline bg-surface-muted">
                  {table.getHeaderGroups().map((headerGroup) => (
                    <tr key={headerGroup.id}>
                      {headerGroup.headers.map((header) => (
                        <th
                          key={header.id}
                          scope="col"
                          className="whitespace-nowrap px-4 py-3 text-xs font-semibold uppercase tracking-wide text-ink-muted"
                        >
                          {header.isPlaceholder ? null : (
                            <table.FlexRender header={header} />
                          )}
                        </th>
                      ))}
                    </tr>
                  ))}
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {table.getRowModel().rows.map((row) => (
                    <tr key={row.id} className="align-top hover:bg-canvas">
                      {row.getAllCells().map((cell) => (
                        <td
                          key={cell.id}
                          className="whitespace-nowrap px-4 py-3 text-sm text-ink-body"
                        >
                          <table.FlexRender cell={cell} />
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border-hairline px-4 py-3">
              <p className="text-xs text-ink-muted tabular-nums">
                Showing {rangeStart}–{rangeEnd} of {total} records
              </p>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  disabled={!canGoPrev}
                  onClick={() =>
                    setOffset((prev) => Math.max(0, prev - PAGE_SIZE))
                  }
                  className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                >
                  <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
                  <span>Previous</span>
                </button>
                <button
                  type="button"
                  disabled={!canGoNext}
                  onClick={() => setOffset((prev) => prev + PAGE_SIZE)}
                  className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                >
                  <span>Next</span>
                  <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </div>
            </div>
          </>
        )}
      </section>
    </div>
  );
}
