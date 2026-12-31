import { useMutation } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  type AcademicSubBatch,
  ApiRequestError,
  apiClient,
  type RosterMember,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import { NONE_SUB_BATCH_VALUE } from "@/lib/academicGroups";
import { toIsoDateTime } from "@/lib/date";
import { pluralize } from "@/lib/format";

/** Manages intra-cohort sub-batch definitions and student membership assignments. */
export function SubBatchesPanel({
  slug,
  canManage,
  subBatches,
  isPending,
  error,
  members,
  onChanged,
}: {
  slug: string;
  canManage: boolean;
  subBatches: AcademicSubBatch[];
  isPending: boolean;
  error: unknown;
  members: RosterMember[];
  onChanged: () => Promise<void>;
}) {
  const [newName, setNewName] = useState("");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingName, setEditingName] = useState("");
  const [selectedStudentIds, setSelectedStudentIds] = useState<string[]>([]);
  const [bulkTarget, setBulkTarget] = useState("");
  const [bulkEffectiveAt, setBulkEffectiveAt] = useState("");
  const [memberSearch, setMemberSearch] = useState("");
  const [panelError, setPanelError] = useState<string | null>(null);

  const activeMembers = useMemo(
    () => members.filter((member) => member.is_active),
    [members],
  );
  const filteredActiveMembers = useMemo(() => {
    const q = memberSearch.trim().toLowerCase();
    if (!q) return activeMembers;
    return activeMembers.filter(
      (member) =>
        member.name.toLowerCase().includes(q) ||
        (member.enrollment_number ?? "").toLowerCase().includes(q) ||
        (member.sub_batch?.name ?? "unassigned").toLowerCase().includes(q),
    );
  }, [activeMembers, memberSearch]);

  const selectedSet = useMemo(
    () => new Set(selectedStudentIds),
    [selectedStudentIds],
  );

  const selectedTargetName = useMemo(() => {
    if (!bulkTarget || bulkTarget === NONE_SUB_BATCH_VALUE) {
      return null;
    }
    return subBatches.find((sb) => sb.id === bulkTarget)?.name ?? null;
  }, [bulkTarget, subBatches]);

  const bulkTargetOptions = useMemo<ComboboxOption[]>(() => {
    return [
      {
        value: NONE_SUB_BATCH_VALUE,
        label: "Remove from sub-batch (unassign)",
      },
      ...subBatches.map((sb) => ({
        value: sb.id,
        label: sb.name,
      })),
    ];
  }, [subBatches]);

  const createMutation = useMutation({
    mutationFn: async (name: string) => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/{slug}/sub-batches",
        {
          params: { path: { slug } },
          body: { name },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create sub-batch.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      setNewName("");
      toast.success(`Created sub-batch ${data.name}.`);
      await onChanged();
    },
    onError: (err) => {
      setPanelError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create sub-batch.",
      );
    },
  });

  const renameMutation = useMutation({
    mutationFn: async ({
      subBatchId,
      name,
    }: {
      subBatchId: string;
      name: string;
    }) => {
      const res = await apiClient.PATCH(
        "/api/v1/academic-groups/{slug}/sub-batches/{subBatchId}",
        {
          params: { path: { slug, subBatchId } },
          body: { name },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to rename sub-batch.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      setEditingId(null);
      setEditingName("");
      toast.success(`Renamed sub-batch to ${data.name}.`);
      await onChanged();
    },
    onError: (err) => {
      setPanelError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to rename sub-batch.",
      );
    },
  });

  const bulkAssignMutation = useMutation({
    mutationFn: async (subBatchId: string | null) => {
      const res = await apiClient.POST(
        "/api/v1/academic-groups/{slug}/sub-batches/memberships",
        {
          params: { path: { slug } },
          body: {
            assignments: selectedStudentIds.map((studentId) => ({
              student_id: studentId,
              sub_batch_id: subBatchId,
            })),
            effective_at: bulkEffectiveAt.trim()
              ? toIsoDateTime(bulkEffectiveAt)
              : null,
          },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update sub-batch memberships.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      setSelectedStudentIds([]);
      setBulkTarget("");
      setBulkEffectiveAt("");
      toast.success(
        data.skipped_count > 0
          ? `Updated ${data.updated_count} ${pluralize(data.updated_count, "student")} (${data.skipped_count} skipped).`
          : `Updated ${data.updated_count} ${pluralize(data.updated_count, "student")}.`,
      );
      await onChanged();
    },
    onError: (err) => {
      setPanelError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update sub-batch memberships.",
      );
    },
  });

  const creating = createMutation.isPending;
  const renamingId = renameMutation.isPending
    ? (renameMutation.variables?.subBatchId ?? null)
    : null;
  const bulkSubmitting = bulkAssignMutation.isPending;

  const handleCreate = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setPanelError(null);
    const trimmed = newName.trim();
    if (!trimmed) {
      setPanelError("Sub-batch name is required.");
      return;
    }
    createMutation.mutate(trimmed);
  };

  const handleRename = (
    event: FormEvent<HTMLFormElement>,
    subBatchId: string,
  ) => {
    event.preventDefault();
    setPanelError(null);
    const trimmed = editingName.trim();
    if (!trimmed) {
      setPanelError("Sub-batch name is required.");
      return;
    }
    renameMutation.mutate({ subBatchId, name: trimmed });
  };

  const handleBulkAssign = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setPanelError(null);
    if (selectedStudentIds.length === 0) {
      setPanelError("Select at least one active student.");
      return;
    }
    if (!bulkTarget) {
      setPanelError("Select a target sub-batch or remove action.");
      return;
    }

    const subBatchId = bulkTarget === NONE_SUB_BATCH_VALUE ? null : bulkTarget;
    bulkAssignMutation.mutate(subBatchId);
  };

  return (
    <section
      role="tabpanel"
      id="panel-sub-batches"
      aria-labelledby="tab-sub-batches"
      className="space-y-4"
    >
      {panelError ? <AlertBanner variant="error" message={panelError} /> : null}

      <div className="rounded-md border border-border-hairline bg-surface">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline px-4 py-3">
          <h2 className="text-base font-semibold text-ink-strong">
            Sub-batches
          </h2>

          {canManage ? (
            <form
              onSubmit={(event) => {
                void handleCreate(event);
              }}
              className="flex flex-wrap items-end gap-2"
              noValidate
            >
              <div className="space-y-1">
                <label
                  htmlFor="new-sub-batch-name"
                  className="block text-xs font-medium text-ink-strong"
                >
                  Sub-batch name
                </label>
                <input
                  id="new-sub-batch-name"
                  type="text"
                  value={newName}
                  onChange={(event) => setNewName(event.target.value)}
                  placeholder="e.g. A1"
                  className="h-9 rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted"
                />
              </div>
              <button
                type="submit"
                disabled={creating}
                className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
              >
                <Plus className="h-4 w-4" aria-hidden="true" />
                <span>{creating ? "Creating…" : "Create sub-batch"}</span>
              </button>
            </form>
          ) : null}
        </div>

        {isPending ? (
          <p className="p-6 text-sm text-ink-muted">Loading sub-batches...</p>
        ) : error ? (
          <div className="p-4">
            <AlertBanner
              variant="error"
              message={
                error instanceof ApiRequestError
                  ? error.message
                  : "Unable to load sub-batches."
              }
            />
          </div>
        ) : subBatches.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">
            No sub-batches defined for this cohort.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-separate border-spacing-0 text-left text-sm">
              <thead className="bg-surface-muted text-xs font-medium text-ink-muted">
                <tr className="border-b border-border-hairline">
                  <th scope="col" className="px-4 py-3">
                    Sub-batch
                  </th>
                  <th scope="col" className="px-4 py-3">
                    ID
                  </th>
                  <th scope="col" className="px-4 py-3 text-right">
                    Active students
                  </th>
                  {canManage ? (
                    <th scope="col" className="px-4 py-3 text-right">
                      Actions
                    </th>
                  ) : null}
                </tr>
              </thead>
              <tbody className="divide-y divide-border-hairline">
                {subBatches.map((sb) => (
                  <tr key={sb.id} className="hover:bg-canvas">
                    <td className="px-4 py-3 font-medium text-ink-strong">
                      {canManage && editingId === sb.id ? (
                        <form
                          onSubmit={(event) => {
                            void handleRename(event, sb.id);
                          }}
                          className="flex flex-wrap items-center gap-2"
                          noValidate
                        >
                          <input
                            type="text"
                            aria-label={`Rename sub-batch ${sb.name}`}
                            value={editingName}
                            onChange={(event) =>
                              setEditingName(event.target.value)
                            }
                            className="h-8 rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                          />
                          <button
                            type="submit"
                            disabled={renamingId === sb.id}
                            className="inline-flex h-8 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
                          >
                            Save
                          </button>
                          <button
                            type="button"
                            onClick={() => {
                              setEditingId(null);
                              setEditingName("");
                            }}
                            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                          >
                            Cancel
                          </button>
                        </form>
                      ) : (
                        sb.name
                      )}
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-ink-muted">
                      {sb.anchor_id}
                    </td>
                    <td className="px-4 py-3 text-right tabular-nums text-ink-body">
                      {sb.active_student_count}
                    </td>
                    {canManage ? (
                      <td className="px-4 py-3 text-right">
                        {editingId !== sb.id ? (
                          <button
                            type="button"
                            aria-label={`Rename ${sb.name}`}
                            onClick={() => {
                              setEditingId(sb.id);
                              setEditingName(sb.name);
                              setPanelError(null);
                            }}
                            className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                          >
                            Rename
                          </button>
                        ) : null}
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {canManage ? (
        <div className="rounded-md border border-border-hairline bg-surface p-4 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline pb-3">
            <div>
              <h3 className="text-base font-semibold text-ink-strong">
                Assign sub-batch memberships
              </h3>
              <p className="text-xs text-ink-muted">
                Assign, switch, or clear sub-batches for active students in this
                cohort.
              </p>
            </div>

            {activeMembers.length > 0 ? (
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() =>
                    setSelectedStudentIds(
                      filteredActiveMembers.map((member) => member.student_id),
                    )
                  }
                  className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                >
                  {memberSearch.trim()
                    ? `Select filtered (${filteredActiveMembers.length})`
                    : "Select all active"}
                </button>
                {selectedStudentIds.length > 0 ? (
                  <button
                    type="button"
                    onClick={() => setSelectedStudentIds([])}
                    className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                  >
                    Clear selection
                  </button>
                ) : null}
              </div>
            ) : null}
          </div>

          {activeMembers.length === 0 ? (
            <p className="text-sm text-ink-muted">
              No active students in this cohort to assign.
            </p>
          ) : (
            <form
              onSubmit={(event) => {
                void handleBulkAssign(event);
              }}
              className="space-y-4"
              noValidate
            >
              <div className="space-y-1.5">
                <label htmlFor="sub-batch-member-search" className="sr-only">
                  Filter active students
                </label>
                <input
                  id="sub-batch-member-search"
                  type="search"
                  value={memberSearch}
                  onChange={(event) => setMemberSearch(event.target.value)}
                  placeholder="Filter active students by name, enrollment, or sub-batch..."
                  className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted"
                />
              </div>

              <div className="max-h-72 overflow-y-auto grid grid-cols-1 gap-2 sm:grid-cols-2 pr-1">
                {filteredActiveMembers.map((member) => {
                  const checked = selectedSet.has(member.student_id);
                  return (
                    <label
                      key={member.membership_id}
                      className={`flex items-center justify-between gap-3 rounded-sm border px-3 py-2 text-sm cursor-pointer ${
                        checked
                          ? "border-primary bg-surface-tint"
                          : "border-border-hairline bg-canvas hover:bg-surface-muted"
                      }`}
                    >
                      <span className="flex select-none items-center gap-2.5 min-w-0">
                        <input
                          type="checkbox"
                          checked={checked}
                          aria-label={`Select ${member.name}`}
                          onChange={(event) => {
                            const nextChecked = event.target.checked;
                            setSelectedStudentIds((prev) =>
                              nextChecked
                                ? [...prev, member.student_id]
                                : prev.filter((id) => id !== member.student_id),
                            );
                          }}
                          className="h-4 w-4 shrink-0 accent-primary"
                        />
                        <span className="min-w-0">
                          <span
                            title={member.name}
                            className="block truncate font-medium text-ink-strong"
                          >
                            {member.name}
                          </span>
                          <span className="block font-mono text-xs text-ink-muted">
                            {member.enrollment_number}
                          </span>
                        </span>
                      </span>

                      <span className="shrink-0 rounded-xs border border-border-hairline bg-surface px-2 py-0.5 text-xs font-medium text-ink-body">
                        {member.sub_batch
                          ? member.sub_batch.name
                          : "Unassigned"}
                      </span>
                    </label>
                  );
                })}
              </div>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <Combobox
                  id="bulk-sub-batch-target"
                  label="Target sub-batch"
                  value={bulkTarget}
                  options={bulkTargetOptions}
                  onChange={setBulkTarget}
                  clearable={true}
                  placeholder="Select target action..."
                  emptyText="No sub-batches available"
                />

                <div className="space-y-1.5">
                  <label
                    htmlFor="bulk-sub-batch-effective-at"
                    className="block text-sm font-medium text-ink-strong"
                  >
                    Effective date and time (optional)
                  </label>
                  <input
                    id="bulk-sub-batch-effective-at"
                    type="datetime-local"
                    value={bulkEffectiveAt}
                    onChange={(event) => setBulkEffectiveAt(event.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                  />
                </div>
              </div>

              {selectedStudentIds.length > 0 && bulkTarget ? (
                <div className="rounded-sm border border-border-hairline bg-surface-tint px-3.5 py-2.5 text-sm text-ink-strong">
                  {bulkTarget === NONE_SUB_BATCH_VALUE
                    ? `Remove ${selectedStudentIds.length} active ${selectedStudentIds.length === 1 ? "student" : "students"} from their current sub-batch.`
                    : `Assign ${selectedStudentIds.length} active ${selectedStudentIds.length === 1 ? "student" : "students"} to sub-batch ${selectedTargetName ?? ""}.`}
                </div>
              ) : null}

              <div className="flex justify-end">
                <button
                  type="submit"
                  disabled={bulkSubmitting}
                  aria-disabled={
                    bulkSubmitting ||
                    selectedStudentIds.length === 0 ||
                    !bulkTarget
                  }
                  className="btn-tactile inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50 aria-disabled:opacity-50 aria-disabled:cursor-not-allowed"
                >
                  {bulkSubmitting ? "Applying…" : "Apply sub-batch update"}
                </button>
              </div>
            </form>
          )}
        </div>
      ) : null}
    </section>
  );
}
