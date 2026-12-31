import { keepPreviousData, useInfiniteQuery } from "@tanstack/react-query";
import {
  createColumnHelper,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { ChevronLeft, ChevronRight, Search, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import {
  type AuditLogEntry,
  type AuditLogListResponse,
  type AuditOutcomeFilter,
  apiClient,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { Kbd } from "@/components/ui/kbd";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetTitle,
} from "@/components/ui/sheet";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { useHybridInfiniteScroll } from "@/hooks/useHybridInfiniteScroll";
import {
  exclusiveEndOfDayIsoInTz,
  resolveBrowserTimeZone,
  startOfDayIsoInTz,
} from "@/lib/date";
import { formatAuditOutcome, formatRole, pluralize } from "@/lib/format";
import { queryKeys } from "@/lib/queryKeys";

const PAGE_SIZE = 25;

const tableConfigFeatures = tableFeatures({});
const columnHelper = createColumnHelper<
  typeof tableConfigFeatures,
  AuditLogEntry
>();

import { formatTimestamp } from "@/lib/date";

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

function toFromDateTime(dateValue: string, tz: string): string | undefined {
  if (!dateValue) {
    return undefined;
  }
  return startOfDayIsoInTz(dateValue, tz);
}

function toToDateTime(dateValue: string, tz: string): string | undefined {
  if (!dateValue) {
    return undefined;
  }
  return exclusiveEndOfDayIsoInTz(dateValue, tz);
}

const columns = columnHelper.columns([
  columnHelper.accessor("created_at", {
    header: "Timestamp",
    cell: (info) => {
      const raw = info.getValue();
      return (
        <span
          title={`UTC: ${raw}`}
          className="font-mono text-xs tabular-nums text-ink-body"
        >
          {formatTimestamp(raw)}
        </span>
      );
    },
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
          {formatAuditOutcome(outcome)}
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
              {formatRole(entry.actor_active_role)}
            </span>
          </div>
          {entry.actor_email && entry.actor_name ? (
            <p className="text-xs text-ink-muted">{entry.actor_email}</p>
          ) : null}
          {entry.actor_id ? (
            <p
              title={entry.actor_id}
              className="max-w-36 truncate font-mono text-xs text-ink-muted"
            >
              {entry.actor_id}
            </p>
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
          <p
            title={entry.target_id}
            className="max-w-36 truncate font-mono text-xs text-ink-muted"
          >
            {entry.target_id}
          </p>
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
      return (
        <span
          title={reqId}
          className="block max-w-24 truncate font-mono text-xs text-ink-muted"
        >
          {reqId}
        </span>
      );
    },
  }),
  columnHelper.accessor("metadata", {
    header: "Details",
    cell: (info) => {
      const summary = formatMetadataSummary(info.getValue());
      return (
        <span
          title={summary}
          className="block max-w-36 truncate font-mono text-xs text-ink-muted"
        >
          {summary}
        </span>
      );
    },
  }),
]);

const EMPTY_ITEMS: AuditLogEntry[] = [];

function AuditInspectorDialog({
  entries,
  selectedIndex,
  onSelectIndex,
  onClose,
}: {
  entries: readonly AuditLogEntry[];
  selectedIndex: number;
  onSelectIndex: (nextIndex: number) => void;
  onClose: () => void;
}) {
  const entry = entries[selectedIndex];
  const { lastCopiedId, copy } = useCopyToClipboard();

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.altKey) {
        return;
      }
      const target = event.target instanceof HTMLElement ? event.target : null;
      const tag = target?.tagName;
      if (
        tag === "INPUT" ||
        tag === "TEXTAREA" ||
        tag === "SELECT" ||
        target?.isContentEditable
      ) {
        return;
      }
      if (event.key === "j" || event.key === "J") {
        if (selectedIndex < entries.length - 1) {
          event.preventDefault();
          onSelectIndex(selectedIndex + 1);
        }
      } else if (event.key === "k" || event.key === "K") {
        if (selectedIndex > 0) {
          event.preventDefault();
          onSelectIndex(selectedIndex - 1);
        }
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [entries.length, onSelectIndex, selectedIndex]);

  if (!entry) {
    return null;
  }

  return (
    <Sheet
      open={true}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) {
          onClose();
        }
      }}
    >
      <SheetContent
        side="right"
        showCloseButton={false}
        aria-label={`Audit record ${entry.operation}`}
        className="gap-0 p-0 sm:max-w-lg text-ink-body"
      >
        <SheetTitle className="sr-only">
          {`Audit record ${entry.operation}`}
        </SheetTitle>
        <SheetDescription className="sr-only">
          Audit record details and metadata for {entry.operation}
        </SheetDescription>
        <div className="flex h-full flex-col pb-safe">
          <header className="flex items-center justify-between gap-3 border-b border-border-hairline px-5 py-4">
            <div className="min-w-0">
              <p className="eyebrow-label tabular-nums">
                Record {selectedIndex + 1} of {entries.length}
              </p>
              <h2
                title={entry.operation}
                className="truncate font-mono text-base font-semibold text-ink-strong"
              >
                {entry.operation}
              </h2>
            </div>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                disabled={selectedIndex <= 0}
                onClick={() => onSelectIndex(selectedIndex - 1)}
                aria-label="Previous record (K)"
                title="Previous record (K)"
                className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-40"
              >
                <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
                <Kbd>K</Kbd>
              </button>
              <button
                type="button"
                disabled={selectedIndex >= entries.length - 1}
                onClick={() => onSelectIndex(selectedIndex + 1)}
                aria-label="Next record (J)"
                title="Next record (J)"
                className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-40"
              >
                <Kbd>J</Kbd>
                <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
              </button>
              <button
                type="button"
                onClick={onClose}
                aria-label="Close inspector"
                className="btn-tactile inline-flex h-8 w-8 pointer-coarse:min-h-11 pointer-coarse:min-w-11 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </button>
            </div>
          </header>

          <div className="flex-1 space-y-5 overflow-y-auto p-5">
            <dl className="grid grid-cols-1 gap-4 rounded-md border border-border-hairline bg-canvas-well p-4 sm:grid-cols-2">
              <div>
                <dt className="text-xs font-medium text-ink-muted">Outcome</dt>
                <dd className="mt-1">
                  <span
                    className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${
                      entry.outcome === "SUCCESS"
                        ? "border-status-green-border bg-status-green-soft text-status-green-text"
                        : "border-status-red-border bg-status-red-soft text-status-red-text"
                    }`}
                  >
                    {formatAuditOutcome(entry.outcome)}
                  </span>
                </dd>
              </div>
              <div>
                <dt className="text-xs font-medium text-ink-muted">
                  Timestamp
                </dt>
                <dd className="mt-1 font-mono text-xs tabular-nums text-ink-strong">
                  {formatTimestamp(entry.created_at)}
                </dd>
                <dd className="mt-0.5 font-mono text-xs tabular-nums text-ink-muted">
                  UTC: {entry.created_at}
                </dd>
              </div>
              <div>
                <dt className="text-xs font-medium text-ink-muted">Actor</dt>
                <dd className="mt-1 text-sm font-medium text-ink-strong">
                  {entry.actor_name || entry.actor_email || "Anonymous"} (
                  {formatRole(entry.actor_active_role)})
                </dd>
                {entry.actor_id ? (
                  <dd className="mt-0.5 font-mono text-xs text-ink-muted">
                    {entry.actor_id}
                  </dd>
                ) : null}
              </div>
              <div>
                <dt className="text-xs font-medium text-ink-muted">Target</dt>
                <dd className="mt-1 text-sm font-medium text-ink-strong">
                  {entry.target_type}
                </dd>
                <dd className="mt-0.5 font-mono text-xs text-ink-muted">
                  {entry.target_id}
                </dd>
              </div>
              <div className="sm:col-span-2">
                <dt className="text-xs font-medium text-ink-muted">
                  Request ID
                </dt>
                <dd className="mt-1 flex items-center gap-2 font-mono text-xs text-ink-strong">
                  <span className="truncate">{entry.request_id || "—"}</span>
                  {entry.request_id ? (
                    <button
                      type="button"
                      onClick={() => void copy(entry.request_id, entry.id)}
                      className="btn-tactile inline-flex h-6 pointer-coarse:min-h-11 shrink-0 items-center rounded-sm border border-border-control bg-surface px-2 font-sans text-xs font-medium text-ink-strong hover:bg-surface-muted"
                    >
                      {lastCopiedId === entry.id ? "Copied" : "Copy"}
                    </button>
                  ) : null}
                </dd>
              </div>
            </dl>

            <section className="space-y-2">
              <h3 className="eyebrow-label">Metadata</h3>
              <pre className="overflow-x-auto rounded-md border border-border-hairline bg-canvas p-4 font-mono text-xs text-ink-strong">
                {entry ? JSON.stringify(entry.metadata, null, 2) : ""}
              </pre>
            </section>
          </div>
        </div>
      </SheetContent>
    </Sheet>
  );
}

/** Append-only audit log explorer restricted to ADMIN and MANAGEMENT active roles. */
export function AuditLogsPage() {
  const browserTz = useMemo(() => resolveBrowserTimeZone(), []);
  const [searchParams, setSearchParams] = useSearchParams();
  const rawOutcome = searchParams.get("outcome");
  const outcome: AuditOutcomeFilter =
    rawOutcome === "SUCCESS" || rawOutcome === "FAILURE" ? rawOutcome : "ALL";
  const operationPrefix = searchParams.get("op") ?? "";
  const searchQuery = searchParams.get("q") ?? "";
  const fromDate = searchParams.get("from") ?? "";
  const toDate = searchParams.get("to") ?? "";
  const [selectedIndex, setSelectedIndex] = useState<number | null>(null);
  const entryParam = searchParams.get("entry");

  const updateParams = useCallback(
    (updater: (next: URLSearchParams) => void, resetOffset = true) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          updater(next);
          if (resetOffset) {
            next.delete("offset");
          }
          return next;
        },
        { replace: true },
      );
    },
    [setSearchParams],
  );

  const setOutcome = (val: AuditOutcomeFilter) =>
    updateParams((next) => {
      if (val !== "ALL") next.set("outcome", val);
      else next.delete("outcome");
    });
  const setOperationPrefix = (val: string) =>
    updateParams((next) => {
      if (val) next.set("op", val);
      else next.delete("op");
    });
  const setSearchQuery = (val: string) =>
    updateParams((next) => {
      if (val) next.set("q", val);
      else next.delete("q");
    });
  const setFromDate = (val: string) =>
    updateParams((next) => {
      if (val) next.set("from", val);
      else next.delete("from");
    });
  const setToDate = (val: string) =>
    updateParams((next) => {
      if (val) next.set("to", val);
      else next.delete("to");
    });

  const [debouncedOperation, setDebouncedOperation] = useState(
    operationPrefix.trim(),
  );
  const [debouncedQuery, setDebouncedQuery] = useState(searchQuery.trim());

  useEffect(() => {
    const trimmed = operationPrefix.trim();
    if (!trimmed) {
      setDebouncedOperation("");
      return;
    }
    const timer = window.setTimeout(() => setDebouncedOperation(trimmed), 250);
    return () => window.clearTimeout(timer);
  }, [operationPrefix]);

  useEffect(() => {
    const trimmed = searchQuery.trim();
    if (!trimmed) {
      setDebouncedQuery("");
      return;
    }
    const timer = window.setTimeout(() => setDebouncedQuery(trimmed), 250);
    return () => window.clearTimeout(timer);
  }, [searchQuery]);

  const trimmedOperation = debouncedOperation;
  const trimmedQuery = debouncedQuery;
  const fromIso = toFromDateTime(fromDate, browserTz);
  const toIso = toToDateTime(toDate, browserTz);

  const dateRangeInvalid =
    Boolean(fromDate) && Boolean(toDate) && fromDate > toDate;

  const auditFilterResetKey = `${outcome}|${trimmedOperation}|${trimmedQuery}|${fromIso ?? ""}|${toIso ?? ""}`;

  const auditQuery = useInfiniteQuery({
    queryKey: queryKeys.auditLogsInfinite({
      operation: trimmedOperation,
      outcome,
      targetType: "",
      actorId: "",
      from: fromIso ?? "",
      to: toIso ?? "",
      q: trimmedQuery,
    }),
    enabled: !dateRangeInvalid,
    initialPageParam: 0,
    queryFn: async ({
      pageParam,
      signal,
    }): Promise<AuditLogListResponse & { nextOffset: number | null }> => {
      const res = await apiClient.GET("/api/v1/audit-logs", {
        params: {
          query: {
            outcome,
            ...(trimmedOperation ? { operation: trimmedOperation } : {}),
            ...(trimmedQuery ? { q: trimmedQuery } : {}),
            ...(fromIso !== undefined ? { from: fromIso } : {}),
            ...(toIso !== undefined ? { to: toIso } : {}),
            limit: PAGE_SIZE,
            offset: pageParam,
          },
        },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load audit logs.",
        );
      }
      const loaded = pageParam + res.data.items.length;
      return {
        ...res.data,
        nextOffset:
          loaded < res.data.total && res.data.items.length > 0 ? loaded : null,
      };
    },
    placeholderData: keepPreviousData,
    getNextPageParam: (lastPage) => lastPage.nextOffset,
  });

  const { isPending, error } = auditQuery;
  const rows = useMemo(
    () => auditQuery.data?.pages.flatMap((page) => page.items) ?? EMPTY_ITEMS,
    [auditQuery.data],
  );
  const total = auditQuery.data?.pages[0]?.total ?? 0;
  const remainingCount = Math.max(0, total - rows.length);

  const { sentinelRef, showLoadMoreButton } = useHybridInfiniteScroll({
    hasNextPage: Boolean(auditQuery.hasNextPage),
    isFetching: auditQuery.isFetchingNextPage,
    fetchNextPage: auditQuery.fetchNextPage,
    resetKey: auditFilterResetKey,
  });

  const tableColumns = useMemo(
    () =>
      columnHelper.columns([
        ...columns,
        columnHelper.display({
          id: "inspect",
          header: "Inspect",
          cell: (info) => (
            <button
              type="button"
              onClick={() => {
                setSelectedIndex(info.row.index);
                updateParams((next) => {
                  next.set("entry", info.row.original.id);
                }, true);
              }}
              aria-label={`Inspect ${info.row.original.operation} record`}
              className="btn-tactile inline-flex h-7 pointer-coarse:min-h-11 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
            >
              Inspect
            </button>
          ),
        }),
      ]),
    [updateParams],
  );

  const table = useTable({
    features: tableConfigFeatures,
    columns: tableColumns,
    data: rows,
    getRowId: (row) => row.id,
  });

  const tableRows = table.getRowModel().rows;

  const appliedEntryRef = useRef<string | null>(null);
  useEffect(() => {
    if (!entryParam) {
      appliedEntryRef.current = null;
      return;
    }
    if (appliedEntryRef.current === entryParam || rows.length === 0) {
      return;
    }
    const idx = rows.findIndex((item) => item.id === entryParam);
    if (idx >= 0) {
      appliedEntryRef.current = entryParam;
      setSelectedIndex(idx);
    }
  }, [entryParam, rows]);

  const hasActiveFilters =
    outcome !== "ALL" ||
    Boolean(trimmedOperation) ||
    Boolean(trimmedQuery) ||
    Boolean(fromDate) ||
    Boolean(toDate);

  const clearAllFilters = () => {
    updateParams((next) => {
      next.delete("outcome");
      next.delete("op");
      next.delete("q");
      next.delete("from");
      next.delete("to");
      next.delete("offset");
    }, false);
  };

  return (
    <div className="space-y-6">
      <header className="border-b border-border-hairline pb-4">
        <h1 className="page-title text-2xl sm:text-3xl">Audit logs</h1>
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
                const value = event.target.value;
                if (
                  value === "ALL" ||
                  value === "SUCCESS" ||
                  value === "FAILURE"
                ) {
                  setOutcome(value);
                }
              }}
              className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <option value="ALL">All</option>
              <option value="SUCCESS">Success</option>
              <option value="FAILURE">Failure</option>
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
              }}
              placeholder="e.g. auth., session."
              className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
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
                }}
                placeholder="Actor name, email, operation, or target ID"
                className="h-9 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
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
              }}
              className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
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
              }}
              className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 lg:col-span-6">
            <span className="text-xs text-ink-muted">
              {browserTz === "UTC"
                ? "Date filters use UTC."
                : `Date filters use your local timezone (${browserTz}).`}
            </span>
            {hasActiveFilters ? (
              <button
                type="button"
                onClick={clearAllFilters}
                className="inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3.5 text-sm font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                Clear filters
              </button>
            ) : null}
          </div>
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
            <div className="h-9 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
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
            <div
              aria-busy={auditQuery.isFetching}
              className={`max-h-150 overflow-auto overscroll-contain transition-opacity duration-150 ${
                auditQuery.isPlaceholderData ? "opacity-60" : ""
              }`}
            >
              <table className="min-w-full border-separate border-spacing-0 text-left text-sm">
                <thead className="sticky top-0 z-10 border-b border-border-hairline bg-surface-muted">
                  {table.getHeaderGroups().map((headerGroup) => (
                    <tr key={headerGroup.id}>
                      {headerGroup.headers.map((header) => (
                        <th
                          key={header.id}
                          scope="col"
                          className="whitespace-nowrap px-3 py-2.5 text-xs font-medium text-ink-muted"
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
                  {tableRows.map((row) => (
                    <tr key={row.id} className="align-top hover:bg-canvas">
                      {row.getAllCells().map((cell) => (
                        <td
                          key={cell.id}
                          className="whitespace-nowrap px-3 py-2.5 text-sm text-ink-body"
                        >
                          <table.FlexRender cell={cell} />
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <div
              role="status"
              aria-live="polite"
              className="flex flex-wrap items-center justify-between gap-3 border-t border-border-hairline px-4 py-3"
            >
              <p className="text-xs text-ink-muted tabular-nums">
                Showing <span className="tabular-nums">{rows.length}</span> of{" "}
                <span className="tabular-nums">{total}</span>{" "}
                {pluralize(total, "record")}
              </p>
              {auditQuery.isFetchingNextPage ? (
                <span className="text-xs text-ink-muted">Loading more…</span>
              ) : showLoadMoreButton && remainingCount > 0 ? (
                <button
                  type="button"
                  onClick={() => void auditQuery.fetchNextPage()}
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Load more ({remainingCount} remaining)
                </button>
              ) : null}
            </div>
            <div ref={sentinelRef} className="h-px w-full" aria-hidden="true" />
          </>
        )}
      </section>

      {selectedIndex !== null ? (
        <AuditInspectorDialog
          entries={rows}
          selectedIndex={selectedIndex}
          onSelectIndex={setSelectedIndex}
          onClose={() => {
            setSelectedIndex(null);
            updateParams((next) => {
              next.delete("entry");
            }, true);
          }}
        />
      ) : null}
    </div>
  );
}
