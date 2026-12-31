import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  ArrowRightLeft,
  Plus,
  RefreshCw,
  Upload,
} from "lucide-react";
import { type ChangeEvent, useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type PersonSummary,
  type PreviewSpecialGroupRosterOverhaulRequest,
  type PreviewSpecialGroupRosterOverhaulResponse,
  type SpecialGroup,
  type SpecialGroupRosterRowError,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import { parseCsvIdentifierColumn } from "@/features/imports/importHelpers";

type OverhaulMode = "target_rosters" | "delta";
type DeltaOpType = "ADD" | "REMOVE" | "MOVE";

interface TargetRosterDraft {
  key: string;
  specialGroupId: string;
  rawIdentifiers: string;
}

interface QueuedDeltaOp {
  key: string;
  opType: DeltaOpType;
  personId: string;
  personLabel: string;
  specialGroupId?: string;
  fromSpecialGroupId?: string;
  toSpecialGroupId?: string;
}

const PICKER_LIMIT = 50;

function parseIdentifiersText(raw: string): string[] {
  return raw
    .split(/[\r\n,]+/)
    .map((token) => token.trim())
    .filter((token) => token.length > 0);
}

function extractRowErrorsFromDetails(
  details: Record<string, unknown> | null,
): SpecialGroupRosterRowError[] {
  if (!details || !Array.isArray(details.row_errors)) return [];
  const out: SpecialGroupRosterRowError[] = [];
  for (const item of details.row_errors) {
    if (typeof item !== "object" || item === null) continue;
    const specialGroupId =
      "special_group_id" in item && typeof item.special_group_id === "string"
        ? item.special_group_id
        : null;
    const identifier =
      "identifier" in item && typeof item.identifier === "string"
        ? item.identifier
        : null;
    const rowIndex =
      "row_index" in item && typeof item.row_index === "number"
        ? item.row_index
        : null;
    const errorCode =
      "error_code" in item && typeof item.error_code === "string"
        ? item.error_code
        : "BAD_REQUEST";
    const errorMessage =
      "error_message" in item && typeof item.error_message === "string"
        ? item.error_message
        : "Validation error";
    out.push({
      special_group_id: specialGroupId,
      identifier,
      row_index: rowIndex,
      error_code: errorCode,
      error_message: errorMessage,
    });
  }
  return out;
}

/** Full-page special group roster overhaul workflow for route /special-groups/:slug/overhaul. */
export function RosterOverhaulPage() {
  const { slug = "" } = useParams<{ slug: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const detailQuery = useQuery({
    queryKey: ["special-groups", "detail", slug],
    enabled: Boolean(slug),
    queryFn: async ({ signal }) => {
      const res = await apiClient.GET("/api/v1/special-groups/{slug}", {
        params: { path: { slug } },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load special group details.",
        );
      }
      return res.data;
    },
  });

  const groupsQuery = useQuery({
    queryKey: ["special-groups", "all-for-overhaul"],
    queryFn: async ({ signal }): Promise<SpecialGroup[]> => {
      const res = await apiClient.GET("/api/v1/special-groups", { signal });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load special groups.",
        );
      }
      return res.data.items;
    },
  });

  const groups = groupsQuery.data ?? [];
  const initialGroupId = detailQuery.data?.id ?? "";

  const [mode, setMode] = useState<OverhaulMode>("target_rosters");
  const [snapshots, setSnapshots] = useState<TargetRosterDraft[]>([
    { key: "snap-1", specialGroupId: "", rawIdentifiers: "" },
  ]);
  const [deltaOpType, setDeltaOpType] = useState<DeltaOpType>("ADD");
  const [deltaPersonId, setDeltaPersonId] = useState("");
  const [deltaPersonSearch, setDeltaPersonSearch] = useState("");
  const [deltaGroupId, setDeltaGroupId] = useState("");
  const [deltaFromGroupId, setDeltaFromGroupId] = useState("");
  const [deltaToGroupId, setDeltaToGroupId] = useState("");
  const [queuedOps, setQueuedOps] = useState<QueuedDeltaOp[]>([]);
  const [preview, setPreview] =
    useState<PreviewSpecialGroupRosterOverhaulResponse | null>(null);
  const [lastPreviewBody, setLastPreviewBody] =
    useState<PreviewSpecialGroupRosterOverhaulRequest | null>(null);
  const [serverRowErrors, setServerRowErrors] = useState<
    SpecialGroupRosterRowError[]
  >([]);
  const [revisionConflict, setRevisionConflict] = useState<string | null>(null);
  const [confirmApplyOpen, setConfirmApplyOpen] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  useEffect(() => {
    if (!initialGroupId) return;
    setSnapshots((prev) => {
      const first = prev[0];
      return prev.length === 1 && first && !first.specialGroupId
        ? [{ ...first, specialGroupId: initialGroupId }]
        : prev;
    });
    setDeltaGroupId((prev) => prev || initialGroupId);
    setDeltaFromGroupId((prev) => prev || initialGroupId);
  }, [initialGroupId]);

  const groupNameById = useMemo(() => {
    const map = new Map<string, string>();
    for (const g of groups) map.set(g.id, g.name);
    return map;
  }, [groups]);

  const trimmedPersonSearch = deltaPersonSearch.trim();

  const peopleQuery = useQuery({
    queryKey: [
      "people",
      "special-group-overhaul",
      deltaOpType,
      trimmedPersonSearch,
    ],
    enabled: mode === "delta",
    queryFn: async ({ signal }): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {
        params: {
          query: {
            ...(deltaOpType !== "REMOVE" ? { status: "ACTIVE" } : {}),
            ...(trimmedPersonSearch ? { q: trimmedPersonSearch } : {}),
            limit: PICKER_LIMIT,
            offset: 0,
          },
        },
        signal,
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
  });

  const personOptions = useMemo<ComboboxOption[]>(
    () =>
      (peopleQuery.data ?? [])
        .filter(
          (p) => deltaOpType === "REMOVE" || p.account_status === "ACTIVE",
        )
        .map((p) => ({
          value: p.id,
          label: `${p.name} (${p.email})`,
          hint:
            p.account_status === "DEACTIVATED"
              ? `${p.enrollment_number ?? p.employee_id ?? "ID"} · DEACTIVATED`
              : (p.enrollment_number ?? p.employee_id ?? undefined),
        })),
    [peopleQuery.data, deltaOpType],
  );

  const invalidatePreviewState = () => {
    setPreview(null);
    setLastPreviewBody(null);
    setServerRowErrors([]);
    setRevisionConflict(null);
  };

  const handleCsvUpload = async (
    snapKey: string,
    event: ChangeEvent<HTMLInputElement>,
  ) => {
    const file = event.target.files?.[0];
    if (!file) return;
    try {
      const text = await file.text();
      const parsed = parseCsvIdentifierColumn(text);
      setSnapshots((prev) =>
        prev.map((s) =>
          s.key === snapKey ? { ...s, rawIdentifiers: parsed.join("\n") } : s,
        ),
      );
      invalidatePreviewState();
    } catch {
      setErrorMessage("Unable to read uploaded CSV file.");
    } finally {
      event.target.value = "";
    }
  };

  const handleQueueDeltaOp = () => {
    setErrorMessage(null);
    if (!deltaPersonId) {
      setErrorMessage("Select a person to queue an operation.");
      return;
    }
    const personLabel =
      personOptions.find((opt) => opt.value === deltaPersonId)?.label ??
      deltaPersonId;

    if (deltaOpType === "MOVE") {
      if (!deltaFromGroupId || !deltaToGroupId) {
        setErrorMessage("Select both source and target special groups.");
        return;
      }
      if (deltaFromGroupId === deltaToGroupId) {
        setErrorMessage("Source and target special groups must differ.");
        return;
      }
      setQueuedOps((prev) => [
        ...prev,
        {
          key: `op-${Date.now()}-${prev.length}`,
          opType: "MOVE",
          personId: deltaPersonId,
          personLabel,
          fromSpecialGroupId: deltaFromGroupId,
          toSpecialGroupId: deltaToGroupId,
        },
      ]);
    } else {
      if (!deltaGroupId) {
        setErrorMessage("Select a target special group.");
        return;
      }
      setQueuedOps((prev) => [
        ...prev,
        {
          key: `op-${Date.now()}-${prev.length}`,
          opType: deltaOpType,
          personId: deltaPersonId,
          personLabel,
          specialGroupId: deltaGroupId,
        },
      ]);
    }
    setDeltaPersonId("");
    invalidatePreviewState();
  };

  const buildPreviewRequest =
    (): PreviewSpecialGroupRosterOverhaulRequest | null => {
      if (mode === "target_rosters") {
        const validSnapshots = snapshots.filter((s) => s.specialGroupId);
        if (validSnapshots.length === 0) {
          setErrorMessage("Select at least one target special group.");
          return null;
        }
        return {
          target_rosters: validSnapshots.map((s) => ({
            special_group_id: s.specialGroupId,
            identifiers: parseIdentifiersText(s.rawIdentifiers),
          })),
        };
      }

      if (queuedOps.length === 0) {
        setErrorMessage("Queue at least one operation before previewing.");
        return null;
      }
      const adds = queuedOps
        .filter((op) => op.opType === "ADD" && op.specialGroupId)
        .map((op) => ({
          special_group_id: op.specialGroupId ?? "",
          person_id: op.personId,
        }));
      const removes = queuedOps
        .filter((op) => op.opType === "REMOVE" && op.specialGroupId)
        .map((op) => ({
          special_group_id: op.specialGroupId ?? "",
          person_id: op.personId,
        }));
      const moves = queuedOps
        .filter(
          (op) =>
            op.opType === "MOVE" &&
            op.fromSpecialGroupId &&
            op.toSpecialGroupId,
        )
        .map((op) => ({
          person_id: op.personId,
          from_special_group_id: op.fromSpecialGroupId ?? "",
          to_special_group_id: op.toSpecialGroupId ?? "",
        }));

      const req: PreviewSpecialGroupRosterOverhaulRequest = {};
      if (adds.length > 0) req.adds = adds;
      if (removes.length > 0) req.removes = removes;
      if (moves.length > 0) req.moves = moves;
      return req;
    };

  const previewMutation = useMutation({
    mutationFn: async (body: PreviewSpecialGroupRosterOverhaulRequest) => {
      const res = await apiClient.POST(
        "/api/v1/special-groups/roster-overhaul/preview",
        { body },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to preview special group roster overhaul.",
        );
      }
      return { body, data: res.data };
    },
    onSuccess: ({ body, data }) => {
      setLastPreviewBody(body);
      setPreview(data);
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to preview special group roster overhaul.",
      );
    },
  });

  const applyMutation = useMutation({
    mutationFn: async ({
      body,
      revision,
    }: {
      body: PreviewSpecialGroupRosterOverhaulRequest;
      revision: string;
    }) => {
      const res = await apiClient.POST(
        "/api/v1/special-groups/roster-overhaul/apply",
        { body: { ...body, expected_revision: revision } },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to apply special group roster overhaul.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(
        `Applied overhaul: +${data.applied_adds} added, -${data.applied_removes} removed, ${data.applied_moves} moved.`,
      );
      await queryClient.invalidateQueries({ queryKey: ["special-groups"] });
      void navigate(`/special-groups/${slug}`);
    },
    onError: (err) => {
      if (err instanceof ApiRequestError) {
        if (err.status === 409 || err.code === "REVISION_CONFLICT") {
          setRevisionConflict(err.message);
        } else {
          const detailsErrors = extractRowErrorsFromDetails(err.details);
          if (detailsErrors.length > 0) setServerRowErrors(detailsErrors);
          setErrorMessage(err.message);
        }
      } else {
        setErrorMessage("Unable to apply special group roster overhaul.");
      }
    },
  });

  const runPreview = (
    explicitBody?: PreviewSpecialGroupRosterOverhaulRequest,
  ) => {
    setErrorMessage(null);
    setServerRowErrors([]);
    setRevisionConflict(null);
    const body = explicitBody ?? buildPreviewRequest();
    if (!body) return;
    previewMutation.mutate(body);
  };

  const activeRowErrors =
    serverRowErrors.length > 0 ? serverRowErrors : (preview?.row_errors ?? []);
  const previewLoading = previewMutation.isPending;
  const applyLoading = applyMutation.isPending;

  return (
    <div className="mx-auto max-w-5xl space-y-6 p-6">
      <div className="space-y-2 border-b border-border-hairline pb-4">
        <Link
          to={`/special-groups/${slug}`}
          className="inline-flex items-center gap-1.5 text-sm font-medium text-ink-muted hover:text-ink-strong"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          <span>Back to {detailQuery.data?.name ?? "special group"}</span>
        </Link>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="page-title text-2xl sm:text-3xl">
              Roster overhaul
              {detailQuery.data ? ` — ${detailQuery.data.name}` : ""}
            </h1>
            <p className="text-sm text-ink-muted">
              Preview multi-group roster snapshots or explicit add, remove, and
              move operations before applying atomically.
            </p>
          </div>
          <div className="inline-flex rounded-sm border border-border-hairline bg-surface-muted p-0.5">
            <Button
              type="button"
              size="sm"
              variant={mode === "target_rosters" ? "default" : "ghost"}
              onClick={() => {
                setMode("target_rosters");
                setErrorMessage(null);
                invalidatePreviewState();
              }}
            >
              Target rosters
            </Button>
            <Button
              type="button"
              size="sm"
              variant={mode === "delta" ? "default" : "ghost"}
              onClick={() => {
                setMode("delta");
                setErrorMessage(null);
                invalidatePreviewState();
              }}
            >
              Delta operations
            </Button>
          </div>
        </div>
      </div>

      {detailQuery.isError ? (
        <AlertBanner
          variant="error"
          message={
            detailQuery.error instanceof Error
              ? detailQuery.error.message
              : "Unable to load special group details."
          }
        />
      ) : null}

      {errorMessage ? (
        <AlertBanner variant="error" message={errorMessage} />
      ) : null}

      {revisionConflict ? (
        <AlertBanner
          variant="warning"
          title="Revision conflict detected"
          message={revisionConflict}
          action={
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={previewLoading}
              onClick={() => runPreview(lastPreviewBody ?? undefined)}
            >
              <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Refresh preview</span>
            </Button>
          }
        />
      ) : null}

      <div className="space-y-4 rounded-md border border-border-hairline bg-surface p-6">
        {mode === "target_rosters" ? (
          <div className="space-y-4">
            {snapshots.map((snap, idx) => (
              <div
                key={snap.key}
                className="space-y-3 rounded-sm border border-border-hairline bg-canvas-well p-4"
              >
                <div className="flex flex-wrap items-end justify-between gap-3">
                  <div className="min-w-56 flex-1 space-y-1.5">
                    <label
                      htmlFor={`overhaul-target-group-${snap.key}`}
                      className="block text-sm font-medium text-ink-strong"
                    >
                      {idx === 0
                        ? "Target special group"
                        : `Target special group ${idx + 1}`}
                    </label>
                    <select
                      id={`overhaul-target-group-${snap.key}`}
                      value={snap.specialGroupId}
                      onChange={(event) => {
                        const nextId = event.target.value;
                        setSnapshots((prev) =>
                          prev.map((item) =>
                            item.key === snap.key
                              ? { ...item, specialGroupId: nextId }
                              : item,
                          ),
                        );
                        invalidatePreviewState();
                      }}
                      className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                    >
                      <option value="">Select special group...</option>
                      {groups.map((g) => (
                        <option key={g.id} value={g.id}>
                          {g.name} ({g.lifecycle_state})
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <label
                      htmlFor={`overhaul-csv-${snap.key}`}
                      className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                    >
                      <Upload className="h-3.5 w-3.5" aria-hidden="true" />
                      <span>Upload CSV</span>
                      <input
                        id={`overhaul-csv-${snap.key}`}
                        type="file"
                        accept=".csv,text/csv,text/plain"
                        onChange={(event) =>
                          void handleCsvUpload(snap.key, event)
                        }
                        className="sr-only"
                      />
                    </label>
                    {snapshots.length > 1 ? (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          setSnapshots((prev) =>
                            prev.filter((item) => item.key !== snap.key),
                          );
                          invalidatePreviewState();
                        }}
                        className="text-status-red-text hover:bg-status-red-soft"
                      >
                        Remove group
                      </Button>
                    ) : null}
                  </div>
                </div>

                <div className="space-y-1.5">
                  <label
                    htmlFor={`overhaul-identifiers-${snap.key}`}
                    className="block text-sm font-medium text-ink-strong"
                  >
                    Identifiers (email, enrollment number, or employee ID)
                  </label>
                  <textarea
                    id={`overhaul-identifiers-${snap.key}`}
                    rows={4}
                    value={snap.rawIdentifiers}
                    onChange={(event) => {
                      const nextRaw = event.target.value;
                      setSnapshots((prev) =>
                        prev.map((item) =>
                          item.key === snap.key
                            ? { ...item, rawIdentifiers: nextRaw }
                            : item,
                        ),
                      );
                      invalidatePreviewState();
                    }}
                    placeholder="One identifier per line or comma-separated"
                    className="w-full rounded-sm border border-border-control bg-surface px-3 py-2 font-mono text-xs text-ink-strong placeholder:text-ink-muted"
                  />
                </div>
              </div>
            ))}

            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() =>
                setSnapshots((prev) => [
                  ...prev,
                  {
                    key: `snap-${Date.now()}-${prev.length}`,
                    specialGroupId: "",
                    rawIdentifiers: "",
                  },
                ])
              }
            >
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Add target group</span>
            </Button>
          </div>
        ) : (
          <div className="space-y-4">
            <div className="grid grid-cols-1 gap-3 rounded-sm border border-border-hairline bg-canvas-well p-4 md:grid-cols-12 md:items-end">
              <div className="space-y-1.5 md:col-span-2">
                <label
                  htmlFor="overhaul-delta-op-type"
                  className="block text-sm font-medium text-ink-strong"
                >
                  Operation
                </label>
                <select
                  id="overhaul-delta-op-type"
                  value={deltaOpType}
                  onChange={(event) => {
                    const value = event.target.value;
                    if (
                      value === "ADD" ||
                      value === "REMOVE" ||
                      value === "MOVE"
                    ) {
                      setDeltaOpType(value);
                      setDeltaPersonId("");
                    }
                  }}
                  className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                >
                  <option value="ADD">Add</option>
                  <option value="REMOVE">Remove</option>
                  <option value="MOVE">Move</option>
                </select>
              </div>

              <div className="md:col-span-4">
                <Combobox
                  id="overhaul-delta-person"
                  label="Person"
                  value={deltaPersonId}
                  options={personOptions}
                  onQueryChange={setDeltaPersonSearch}
                  isLoading={peopleQuery.isFetching}
                  onChange={setDeltaPersonId}
                  placeholder="Search person by name or email"
                />
              </div>

              {deltaOpType === "MOVE" ? (
                <>
                  <div className="space-y-1.5 md:col-span-2">
                    <label
                      htmlFor="overhaul-delta-from"
                      className="block text-sm font-medium text-ink-strong"
                    >
                      From
                    </label>
                    <select
                      id="overhaul-delta-from"
                      value={deltaFromGroupId}
                      onChange={(e) => setDeltaFromGroupId(e.target.value)}
                      className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                    >
                      <option value="">Source...</option>
                      {groups.map((g) => (
                        <option key={g.id} value={g.id}>
                          {g.name}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="space-y-1.5 md:col-span-2">
                    <label
                      htmlFor="overhaul-delta-to"
                      className="block text-sm font-medium text-ink-strong"
                    >
                      To
                    </label>
                    <select
                      id="overhaul-delta-to"
                      value={deltaToGroupId}
                      onChange={(e) => setDeltaToGroupId(e.target.value)}
                      className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                    >
                      <option value="">Target...</option>
                      {groups.map((g) => (
                        <option key={g.id} value={g.id}>
                          {g.name}
                        </option>
                      ))}
                    </select>
                  </div>
                </>
              ) : (
                <div className="space-y-1.5 md:col-span-4">
                  <label
                    htmlFor="overhaul-delta-group"
                    className="block text-sm font-medium text-ink-strong"
                  >
                    Target special group
                  </label>
                  <select
                    id="overhaul-delta-group"
                    value={deltaGroupId}
                    onChange={(e) => setDeltaGroupId(e.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                  >
                    <option value="">Select group...</option>
                    {groups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div className="md:col-span-2">
                <Button
                  type="button"
                  variant="outline"
                  className="h-10 w-full"
                  onClick={handleQueueDeltaOp}
                >
                  <Plus className="h-4 w-4" aria-hidden="true" />
                  <span>Queue</span>
                </Button>
              </div>
            </div>

            {queuedOps.length > 0 ? (
              <div className="overflow-x-auto rounded-sm border border-border-hairline">
                <table className="w-full border-separate border-spacing-0 text-left text-xs">
                  <thead className="bg-surface-muted font-medium text-ink-muted">
                    <tr className="border-b border-border-hairline">
                      <th scope="col" className="px-3 py-2">
                        Operation
                      </th>
                      <th scope="col" className="px-3 py-2">
                        Person
                      </th>
                      <th scope="col" className="px-3 py-2">
                        Groups
                      </th>
                      <th scope="col" className="px-3 py-2 text-right">
                        Action
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border-hairline">
                    {queuedOps.map((op) => (
                      <tr key={op.key}>
                        <td className="px-3 py-2 font-mono font-medium text-ink-strong">
                          {op.opType}
                        </td>
                        <td className="px-3 py-2 text-ink-body">
                          {op.personLabel}
                        </td>
                        <td className="px-3 py-2 text-ink-body">
                          {op.opType === "MOVE" ? (
                            <span className="inline-flex items-center gap-1.5">
                              <span>
                                {groupNameById.get(
                                  op.fromSpecialGroupId ?? "",
                                ) ?? op.fromSpecialGroupId}
                              </span>
                              <ArrowRightLeft
                                className="h-3 w-3 text-ink-muted"
                                aria-hidden="true"
                              />
                              <span>
                                {groupNameById.get(op.toSpecialGroupId ?? "") ??
                                  op.toSpecialGroupId}
                              </span>
                            </span>
                          ) : (
                            (groupNameById.get(op.specialGroupId ?? "") ??
                            op.specialGroupId)
                          )}
                        </td>
                        <td className="px-3 py-2 text-right">
                          <button
                            type="button"
                            onClick={() => {
                              setQueuedOps((prev) =>
                                prev.filter((item) => item.key !== op.key),
                              );
                              invalidatePreviewState();
                            }}
                            className="font-medium text-status-red-text hover:underline"
                          >
                            Remove
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : null}
          </div>
        )}

        {preview ? (
          <div className="space-y-4 border-t border-border-hairline pt-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-ink-strong">
                Preview diff summary
              </h2>
              <span className="rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 font-mono text-xs text-ink-muted">
                revision: {preview.revision.slice(0, 12)}
              </span>
            </div>
            <div className="overflow-x-auto rounded-sm border border-border-hairline">
              <table className="w-full border-separate border-spacing-0 text-left text-sm">
                <thead className="bg-surface-muted text-xs font-medium text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-3 py-2.5">
                      Special group
                    </th>
                    <th scope="col" className="px-3 py-2.5 text-right">
                      Added
                    </th>
                    <th scope="col" className="px-3 py-2.5 text-right">
                      Removed
                    </th>
                    <th scope="col" className="px-3 py-2.5 text-right">
                      Moved in
                    </th>
                    <th scope="col" className="px-3 py-2.5 text-right">
                      Moved out
                    </th>
                    <th scope="col" className="px-3 py-2.5 text-right">
                      Unchanged
                    </th>
                    <th scope="col" className="px-3 py-2.5 text-right">
                      Final count
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline tabular-nums">
                  {preview.groups.map((diff) => (
                    <tr key={diff.special_group_id}>
                      <td className="px-3 py-2.5">
                        <span className="font-medium text-ink-strong">
                          {diff.name}
                        </span>{" "}
                        <span className="font-mono text-xs text-ink-muted">
                          {diff.anchor_id}
                        </span>
                      </td>
                      <td className="px-3 py-2.5 text-right text-status-green-text">
                        +{diff.added}
                      </td>
                      <td className="px-3 py-2.5 text-right text-status-red-text">
                        -{diff.removed}
                      </td>
                      <td className="px-3 py-2.5 text-right text-status-green-text">
                        +{diff.moved_in}
                      </td>
                      <td className="px-3 py-2.5 text-right text-status-amber-text">
                        -{diff.moved_out}
                      </td>
                      <td className="px-3 py-2.5 text-right text-ink-muted">
                        {diff.unchanged}
                      </td>
                      <td className="px-3 py-2.5 text-right font-semibold text-ink-strong">
                        {diff.final_count}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : null}

        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border-hairline pt-4">
          <Button variant="outline" asChild disabled={applyLoading}>
            <Link to={`/special-groups/${slug}`}>Cancel</Link>
          </Button>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={previewLoading || applyLoading}
              onClick={() => runPreview()}
            >
              {previewLoading ? "Previewing..." : "Preview overhaul"}
            </Button>
            {preview ? (
              <Button
                type="button"
                disabled={
                  applyLoading ||
                  previewLoading ||
                  preview.row_errors.length > 0
                }
                onClick={() => {
                  if (!lastPreviewBody) return;
                  setConfirmApplyOpen(true);
                }}
              >
                {applyLoading ? "Applying…" : "Apply overhaul"}
              </Button>
            ) : null}
          </div>
        </div>

        {activeRowErrors.length > 0 ? (
          <div className="space-y-2 rounded-sm border border-status-red-border bg-status-red-soft p-4">
            <p className="text-sm font-semibold text-status-red-text">
              Validation errors ({activeRowErrors.length}) — resolve before
              applying
            </p>
            <div className="overflow-x-auto rounded-sm border border-status-red-border bg-surface">
              <table className="w-full border-separate border-spacing-0 text-left text-xs">
                <thead className="bg-surface-muted font-medium text-ink-muted">
                  <tr className="border-b border-border-hairline">
                    <th scope="col" className="px-3 py-2">
                      Row
                    </th>
                    <th scope="col" className="px-3 py-2">
                      Group
                    </th>
                    <th scope="col" className="px-3 py-2">
                      Identifier
                    </th>
                    <th scope="col" className="px-3 py-2">
                      Code
                    </th>
                    <th scope="col" className="px-3 py-2">
                      Message
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-hairline">
                  {activeRowErrors.map((re) => (
                    <tr
                      key={`${re.special_group_id ?? "none"}-${re.row_index ?? "none"}-${re.error_code}-${re.identifier ?? "none"}`}
                    >
                      <td className="px-3 py-2 tabular-nums text-ink-muted">
                        {typeof re.row_index === "number"
                          ? re.row_index + 1
                          : "—"}
                      </td>
                      <td className="px-3 py-2 text-ink-body">
                        {re.special_group_id
                          ? (groupNameById.get(re.special_group_id) ??
                            re.special_group_id)
                          : "—"}
                      </td>
                      <td className="px-3 py-2 font-mono text-ink-strong">
                        {re.identifier ?? "—"}
                      </td>
                      <td className="px-3 py-2 font-mono font-medium text-status-red-text">
                        {re.error_code}
                      </td>
                      <td className="px-3 py-2 text-ink-body">
                        {re.error_message}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : null}
      </div>

      <AlertDialog open={confirmApplyOpen} onOpenChange={setConfirmApplyOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Apply roster overhaul?</AlertDialogTitle>
            <AlertDialogDescription>
              {preview
                ? `This will apply the previewed changes across ${preview.groups.length} special ${preview.groups.length === 1 ? "group" : "groups"} (revision ${preview.revision.slice(0, 12)}).`
                : "This will update special group memberships."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={applyLoading}>
              Cancel
            </AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={applyLoading || !lastPreviewBody || !preview}
              onClick={() => {
                if (!lastPreviewBody || !preview) return;
                setConfirmApplyOpen(false);
                setErrorMessage(null);
                setServerRowErrors([]);
                setRevisionConflict(null);
                applyMutation.mutate({
                  body: lastPreviewBody,
                  revision: preview.revision,
                });
              }}
            >
              Apply overhaul
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
