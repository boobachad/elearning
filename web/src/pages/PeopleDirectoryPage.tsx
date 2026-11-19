import { useQuery } from "@tanstack/react-query";
import {
  createColumnHelper,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { useVirtualizer } from "@tanstack/react-virtual";
import { Search } from "lucide-react";
import { useRef, useState } from "react";
import { Link } from "react-router-dom";
import {
  type AccountStatus,
  apiClient,
  type PersonSummary,
  toApiRequestError,
} from "../api/client";
import { AlertBanner } from "../components/AlertBanner";

type StatusFilter = "ALL" | AccountStatus;

const tableConfigFeatures = tableFeatures({});
const columnHelper = createColumnHelper<
  typeof tableConfigFeatures,
  PersonSummary
>();

const columns = columnHelper.columns([
  columnHelper.accessor("name", {
    header: "Name",
    cell: (info) => (
      <Link
        to={`/persons/${info.row.original.id}`}
        className="font-medium text-primary hover:text-primary-hover hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
      >
        {info.getValue()}
      </Link>
    ),
  }),
  columnHelper.accessor("email", {
    header: "Email",
    cell: (info) => <span className="text-ink-body">{info.getValue()}</span>,
  }),
  columnHelper.accessor("roles", {
    header: "Roles",
    cell: (info) => (
      <div className="flex flex-wrap gap-1">
        {info.getValue().map((role) => (
          <span
            key={role}
            className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong"
          >
            {role}
          </span>
        ))}
      </div>
    ),
  }),
  columnHelper.display({
    id: "identifier",
    header: "Institutional ID",
    cell: (info) => {
      const { enrollment_number: enrollment, employee_id: employeeId } =
        info.row.original;
      const values = [enrollment, employeeId].filter((v): v is string =>
        Boolean(v),
      );
      if (values.length === 0) {
        return <span className="text-ink-muted">—</span>;
      }
      return (
        <span className="font-mono text-xs text-ink-body">
          {values.join(" · ")}
        </span>
      );
    },
  }),
  columnHelper.accessor("account_status", {
    header: "Status",
    cell: (info) => {
      const status = info.getValue();
      const badgeClasses =
        status === "ACTIVE"
          ? "border-status-green-border bg-status-green-soft text-status-green-text"
          : "border-status-red-border bg-status-red-soft text-status-red-text";
      return (
        <span
          className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${badgeClasses}`}
        >
          {status}
        </span>
      );
    },
  }),
]);

const EMPTY_PEOPLE: PersonSummary[] = [];

/** Institutional people directory accessible to all 5 active roles. */
export function PeopleDirectoryPage() {
  const [searchQuery, setSearchQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("ALL");

  const trimmedQuery = searchQuery.trim();

  const { data, isPending, error } = useQuery({
    queryKey: ["people", "directory", trimmedQuery, statusFilter],
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            q: trimmedQuery || undefined,
            status: statusFilter === "ALL" ? undefined : statusFilter,
          },
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load people directory.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  const rows = data ?? EMPTY_PEOPLE;
  const table = useTable({
    features: tableConfigFeatures,
    columns,
    data: rows,
  });

  const tableRows = table.getRowModel().rows;
  const scrollParentRef = useRef<HTMLDivElement | null>(null);
  const rowVirtualizer = useVirtualizer({
    count: tableRows.length,
    getScrollElement: () => scrollParentRef.current,
    estimateSize: () => 48,
    overscan: 8,
    initialRect: { width: 1000, height: 600 },
    observeElementRect: (instance, cb) => {
      const el = instance.scrollElement;
      if (!el) {
        return;
      }
      const measure = () => {
        const rect = el.getBoundingClientRect();
        cb({
          width: rect.width > 0 ? rect.width : 1000,
          height: rect.height > 0 ? rect.height : 600,
        });
      };
      measure();
      if (typeof ResizeObserver === "undefined") {
        return;
      }
      const ro = new ResizeObserver(measure);
      ro.observe(el);
      return () => ro.disconnect();
    },
  });
  const virtualRows = rowVirtualizer.getVirtualItems();
  const totalSize = rowVirtualizer.getTotalSize();
  const paddingTop = virtualRows.length > 0 ? virtualRows[0].start : 0;
  const paddingBottom =
    virtualRows.length > 0
      ? totalSize - virtualRows[virtualRows.length - 1].end
      : 0;

  const hasActiveFilters = Boolean(trimmedQuery) || statusFilter !== "ALL";

  return (
    <div className="space-y-6">
      <header className="border-b border-border-hairline pb-4">
        <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
          People
        </h1>
      </header>

      <section
        aria-label="Search people"
        className="rounded-md border border-border-hairline bg-surface p-4"
      >
        <form
          onSubmit={(event) => event.preventDefault()}
          className="flex flex-col gap-4 sm:flex-row sm:items-end"
        >
          <div className="flex-1 space-y-1.5">
            <label
              htmlFor="people-search"
              className="block text-sm font-medium text-ink-strong"
            >
              Search by name, email, or ID
            </label>
            <div className="relative">
              <Search
                className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-muted"
                aria-hidden="true"
              />
              <input
                id="people-search"
                type="search"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                value={searchQuery}
                onChange={(event) => setSearchQuery(event.target.value)}
                placeholder="Name, email, enrollment number, or employee ID"
                className="h-10 w-full rounded-sm border border-border-control bg-surface pl-9 pr-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>
          </div>

          <div className="w-full space-y-1.5 sm:w-48">
            <label
              htmlFor="people-status"
              className="block text-sm font-medium text-ink-strong"
            >
              Status
            </label>
            <select
              id="people-status"
              value={statusFilter}
              onChange={(event) =>
                setStatusFilter(event.target.value as StatusFilter)
              }
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <option value="ALL">All</option>
              <option value="ACTIVE">ACTIVE</option>
              <option value="DEACTIVATED">DEACTIVATED</option>
            </select>
          </div>

          {hasActiveFilters ? (
            <button
              type="button"
              onClick={() => {
                setSearchQuery("");
                setStatusFilter("ALL");
              }}
              className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              Clear filters
            </button>
          ) : null}
        </form>
      </section>

      {error ? (
        <AlertBanner
          variant="error"
          message={
            error instanceof Error
              ? error.message
              : "Unable to load people directory."
          }
        />
      ) : null}

      <section
        aria-label="People directory"
        className="overflow-hidden rounded-md border border-border-hairline bg-surface"
      >
        {isPending ? (
          <div className="space-y-2 p-4" aria-busy="true">
            <div className="h-9 rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse" />
          </div>
        ) : rows.length === 0 ? (
          <div className="flex flex-col items-start gap-3 p-6">
            <p className="text-sm text-ink-muted">
              {hasActiveFilters
                ? "No people match the current search or status filter."
                : "No people found."}
            </p>
            {hasActiveFilters ? (
              <button
                type="button"
                onClick={() => {
                  setSearchQuery("");
                  setStatusFilter("ALL");
                }}
                className="inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
              >
                Clear filters
              </button>
            ) : null}
          </div>
        ) : (
          <div
            ref={scrollParentRef}
            className="max-h-[600px] overflow-auto overscroll-contain"
          >
            <table className="min-w-full border-collapse text-left text-sm">
              <thead className="sticky top-0 z-10 border-b border-border-hairline bg-surface-muted">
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
                {paddingTop > 0 ? (
                  <tr>
                    <td
                      colSpan={columns.length}
                      style={{ height: `${paddingTop}px` }}
                    />
                  </tr>
                ) : null}
                {virtualRows.map((virtualRow) => {
                  const row = tableRows[virtualRow.index];
                  if (!row) {
                    return null;
                  }
                  return (
                    <tr key={row.id} className="hover:bg-canvas">
                      {row.getAllCells().map((cell) => (
                        <td
                          key={cell.id}
                          className="whitespace-nowrap px-4 py-3 text-sm text-ink-body"
                        >
                          <table.FlexRender cell={cell} />
                        </td>
                      ))}
                    </tr>
                  );
                })}
                {paddingBottom > 0 ? (
                  <tr>
                    <td
                      colSpan={columns.length}
                      style={{ height: `${paddingBottom}px` }}
                    />
                  </tr>
                ) : null}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
