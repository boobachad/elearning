import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ClipboardCheck, Lock, Pencil, Plus, X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  type AttendanceStatus,
  type AttendanceStatusTone,
  apiClient,
  toApiRequestError,
} from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import { TONE_BADGE_CLASS } from "@/components/AttendanceBreakdownBar";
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
import { Switch } from "@/components/ui/switch";
import { queryKeys } from "@/lib/queryKeys";

const TONE_OPTIONS: ReadonlyArray<{
  value: AttendanceStatusTone;
  label: string;
}> = [
  { value: "positive", label: "Positive (green)" },
  { value: "negative", label: "Negative (red)" },
  { value: "warning", label: "Warning (amber)" },
  { value: "neutral", label: "Neutral (slate)" },
];

/**
 * Admin & Management attendance status taxonomy editor for SettingsPage (SSOT §5.5 & §8 Phase 4.3).
 * Supports creating custom statuses, editing label/tone/display order, and deactivating custom statuses
 * with AlertDialog confirmation. System statuses (`PRESENT`, `ABSENT`) cannot be deactivated.
 */
export function AttendanceStatusesSection() {
  const queryClient = useQueryClient();

  const [newCode, setNewCode] = useState("");
  const [newLabel, setNewLabel] = useState("");
  const [newTone, setNewTone] = useState<AttendanceStatusTone>("warning");
  const [newOrder, setNewOrder] = useState("");
  const [formError, setFormError] = useState<string | null>(null);

  const [editingId, setEditingId] = useState<string | null>(null);
  const [editLabel, setEditLabel] = useState("");
  const [editTone, setEditTone] = useState<AttendanceStatusTone>("neutral");
  const [editOrder, setEditOrder] = useState("");
  const [editError, setEditError] = useState<string | null>(null);

  const [pendingDeactivate, setPendingDeactivate] =
    useState<AttendanceStatus | null>(null);

  const statusesQuery = useQuery({
    queryKey: queryKeys.attendanceStatuses(true),
    queryFn: async ({ signal }): Promise<AttendanceStatus[]> => {
      const res = await apiClient.GET("/api/v1/attendance/statuses", {
        params: { query: { include_inactive: true } },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load attendance statuses.",
        );
      }
      return [...res.data.items].sort(
        (a, b) =>
          a.display_order - b.display_order || a.code.localeCompare(b.code),
      );
    },
  });

  const invalidateStatuses = async () => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: queryKeys.attendanceStatuses(true),
      }),
      queryClient.invalidateQueries({
        queryKey: queryKeys.attendanceStatuses(false),
      }),
    ]);
  };

  const createMutation = useMutation({
    mutationFn: async (vars: {
      code: string;
      label: string;
      tone: AttendanceStatusTone;
      displayOrder?: number;
    }) => {
      const res = await apiClient.POST("/api/v1/attendance/statuses", {
        body: {
          code: vars.code,
          label: vars.label,
          tone: vars.tone,
          ...(typeof vars.displayOrder === "number"
            ? { display_order: vars.displayOrder }
            : {}),
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create attendance status.",
        );
      }
      return res.data;
    },
    onSuccess: async (created) => {
      setNewCode("");
      setNewLabel("");
      setNewTone("warning");
      setNewOrder("");
      setFormError(null);
      toast.success(`Added attendance status "${created.label}".`);
      await invalidateStatuses();
    },
    onError: (err) => {
      setFormError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create attendance status.",
      );
    },
  });

  const updateMutation = useMutation({
    mutationFn: async (vars: {
      id: string;
      label: string;
      tone: AttendanceStatusTone;
      displayOrder: number;
      isActive: boolean;
    }) => {
      const res = await apiClient.PATCH("/api/v1/attendance/statuses/{id}", {
        params: { path: { id: vars.id } },
        body: {
          label: vars.label,
          tone: vars.tone,
          display_order: vars.displayOrder,
          is_active: vars.isActive,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update attendance status.",
        );
      }
      return res.data;
    },
    onSuccess: async (updated) => {
      setEditingId(null);
      setEditError(null);
      setPendingDeactivate(null);
      toast.success(`Updated "${updated.label}".`);
      await invalidateStatuses();
    },
    onError: (err) => {
      const msg =
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update attendance status.";
      setEditError(msg);
      toast.error(msg);
    },
  });

  const handleCreate = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setFormError(null);
    const trimmedCode = newCode.trim().toUpperCase();
    const trimmedLabel = newLabel.trim();
    if (!/^[A-Z0-9_]{2,32}$/.test(trimmedCode)) {
      setFormError(
        "Code must be 2–32 characters using uppercase letters, digits, or underscores.",
      );
      return;
    }
    if (trimmedCode === "UNMARKED") {
      setFormError('Code "UNMARKED" is reserved by the system.');
      return;
    }
    if (!trimmedLabel || trimmedLabel.length > 48) {
      setFormError("Label is required (max 48 characters).");
      return;
    }
    let parsedOrder: number | undefined;
    if (newOrder.trim() !== "") {
      const num = Number(newOrder);
      if (!Number.isInteger(num) || num < 0 || num > 999) {
        setFormError("Display order must be a whole number between 0 and 999.");
        return;
      }
      parsedOrder = num;
    }
    createMutation.mutate({
      code: trimmedCode,
      label: trimmedLabel,
      tone: newTone,
      ...(typeof parsedOrder === "number" ? { displayOrder: parsedOrder } : {}),
    });
  };

  const startEdit = (status: AttendanceStatus) => {
    setEditingId(status.id);
    setEditLabel(status.label);
    setEditTone(status.tone);
    setEditOrder(String(status.display_order));
    setEditError(null);
  };

  const handleSaveEdit = (
    event: FormEvent<HTMLFormElement>,
    status: AttendanceStatus,
  ) => {
    event.preventDefault();
    setEditError(null);
    const trimmedLabel = editLabel.trim();
    if (!trimmedLabel || trimmedLabel.length > 48) {
      setEditError("Label is required (max 48 characters).");
      return;
    }
    const parsedOrder = Number(editOrder);
    if (
      !Number.isInteger(parsedOrder) ||
      parsedOrder < 0 ||
      parsedOrder > 999
    ) {
      setEditError("Display order must be a whole number between 0 and 999.");
      return;
    }
    updateMutation.mutate({
      id: status.id,
      label: trimmedLabel,
      tone: editTone,
      displayOrder: parsedOrder,
      isActive: status.is_active,
    });
  };

  const handleToggleActive = (
    status: AttendanceStatus,
    nextActive: boolean,
  ) => {
    if (status.is_system) {
      return;
    }
    if (!nextActive) {
      setPendingDeactivate(status);
      return;
    }
    updateMutation.mutate({
      id: status.id,
      label: status.label,
      tone: status.tone,
      displayOrder: status.display_order,
      isActive: true,
    });
  };

  const statuses = statusesQuery.data ?? [];

  return (
    <div className="space-y-5">
      <section
        aria-labelledby="attendance-statuses-heading"
        className="card-surface overflow-hidden"
      >
        <div className="flex items-center gap-3 border-b border-border-hairline px-5 py-4">
          <span className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm bg-canvas-well text-ink-muted">
            <ClipboardCheck className="h-4 w-4" aria-hidden="true" />
          </span>
          <div>
            <h2
              id="attendance-statuses-heading"
              className="text-sm font-semibold text-ink-strong"
            >
              Attendance statuses
            </h2>
            <p className="text-xs text-ink-muted">
              Configure the status options available during session roll call.
              System statuses (Present, Absent) stay active.
            </p>
          </div>
        </div>

        {statusesQuery.isPending ? (
          <div className="space-y-2.5 p-5" aria-busy="true">
            <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-10 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          </div>
        ) : statusesQuery.isError ? (
          <div className="p-5">
            <AlertBanner
              variant="error"
              message={
                statusesQuery.error instanceof ApiRequestError
                  ? statusesQuery.error.message
                  : "Unable to load attendance statuses."
              }
            />
          </div>
        ) : (
          <ul className="divide-y divide-border-hairline">
            {statuses.map((status) => {
              const isEditing = editingId === status.id;
              return (
                <li key={status.id} className="px-5 py-3.5">
                  {isEditing ? (
                    <form
                      onSubmit={(event) => handleSaveEdit(event, status)}
                      className="space-y-3"
                      noValidate
                    >
                      {editError ? (
                        <AlertBanner variant="error" message={editError} />
                      ) : null}
                      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                        <div className="space-y-1">
                          <label
                            htmlFor={`edit-status-label-${status.id}`}
                            className="block text-xs font-medium text-ink-strong"
                          >
                            Label
                          </label>
                          <input
                            id={`edit-status-label-${status.id}`}
                            type="text"
                            maxLength={48}
                            value={editLabel}
                            onChange={(event) =>
                              setEditLabel(event.target.value)
                            }
                            className="h-9 w-full rounded-sm border border-border-control bg-canvas px-2.5 text-sm text-ink-strong focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                          />
                        </div>
                        <div className="space-y-1">
                          <label
                            htmlFor={`edit-status-tone-${status.id}`}
                            className="block text-xs font-medium text-ink-strong"
                          >
                            Tone
                          </label>
                          <select
                            id={`edit-status-tone-${status.id}`}
                            value={editTone}
                            onChange={(event) =>
                              setEditTone(
                                event.target.value as AttendanceStatusTone,
                              )
                            }
                            className="h-9 w-full rounded-sm border border-border-control bg-canvas px-2.5 text-sm text-ink-strong focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                          >
                            {TONE_OPTIONS.map((opt) => (
                              <option key={opt.value} value={opt.value}>
                                {opt.label}
                              </option>
                            ))}
                          </select>
                        </div>
                        <div className="space-y-1">
                          <label
                            htmlFor={`edit-status-order-${status.id}`}
                            className="block text-xs font-medium text-ink-strong"
                          >
                            Display order
                          </label>
                          <input
                            id={`edit-status-order-${status.id}`}
                            type="number"
                            min={0}
                            max={999}
                            value={editOrder}
                            onChange={(event) =>
                              setEditOrder(event.target.value)
                            }
                            className="h-9 w-full rounded-sm border border-border-control bg-canvas px-2.5 text-sm tabular-nums text-ink-strong focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                          />
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center justify-end gap-2">
                        <button
                          type="button"
                          disabled={updateMutation.isPending}
                          onClick={() => {
                            setEditingId(null);
                            setEditError(null);
                          }}
                          className="btn-tactile inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                        >
                          <X className="h-3.5 w-3.5" aria-hidden="true" />
                          <span>Cancel</span>
                        </button>
                        <button
                          type="submit"
                          disabled={updateMutation.isPending}
                          className="btn-tactile inline-flex h-8 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
                        >
                          Save changes
                        </button>
                      </div>
                    </form>
                  ) : (
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <div className="flex min-w-0 flex-wrap items-center gap-2.5">
                        <span
                          className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${TONE_BADGE_CLASS[status.tone]}`}
                        >
                          {status.label}
                        </span>
                        <span className="font-mono text-xs text-ink-muted">
                          {status.code}
                        </span>
                        <span className="text-xs tabular-nums text-ink-muted">
                          Order {status.display_order}
                        </span>
                        {status.is_system ? (
                          <span className="rounded-xs border border-border-hairline bg-canvas-well px-1.5 py-0.5 text-xs text-ink-muted">
                            System
                          </span>
                        ) : null}
                        {!status.is_active ? (
                          <span className="rounded-xs border border-status-slate-border bg-status-slate-soft px-1.5 py-0.5 text-xs font-medium text-status-slate-text">
                            Inactive
                          </span>
                        ) : null}
                      </div>

                      <div className="flex items-center gap-3">
                        <button
                          type="button"
                          onClick={() => startEdit(status)}
                          aria-label={`Edit ${status.label}`}
                          className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted pointer-coarse:min-h-11"
                        >
                          <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
                          <span>Edit</span>
                        </button>
                        <div className="flex items-center gap-2">
                          {status.is_system ? (
                            <span
                              title="System statuses always stay active"
                              className="inline-flex items-center gap-1 text-xs text-ink-muted"
                            >
                              <Lock className="h-3 w-3" aria-hidden="true" />
                              <span className="hidden sm:inline">Locked</span>
                            </span>
                          ) : null}
                          <Switch
                            id={`status-active-${status.id}`}
                            checked={status.is_active}
                            disabled={
                              status.is_system || updateMutation.isPending
                            }
                            aria-label={`Toggle ${status.label} active state`}
                            onCheckedChange={(checked) =>
                              handleToggleActive(status, checked)
                            }
                          />
                        </div>
                      </div>
                    </div>
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </section>

      <section
        aria-labelledby="create-attendance-status-heading"
        className="card-surface space-y-4 p-6"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm bg-canvas-well text-ink-muted">
            <Plus className="h-4 w-4" aria-hidden="true" />
          </span>
          <div>
            <h2
              id="create-attendance-status-heading"
              className="text-sm font-semibold text-ink-strong"
            >
              Add custom status
            </h2>
            <p className="text-xs text-ink-muted">
              Define an additional status such as Late, Excused, or On Duty.
            </p>
          </div>
        </div>

        {formError ? <AlertBanner variant="error" message={formError} /> : null}

        <form onSubmit={handleCreate} className="space-y-4" noValidate>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <label
                htmlFor="new-status-code"
                className="block text-xs font-medium text-ink-strong"
              >
                Code
              </label>
              <input
                id="new-status-code"
                type="text"
                maxLength={32}
                placeholder="EXCUSED"
                value={newCode}
                onChange={(event) =>
                  setNewCode(event.target.value.toUpperCase())
                }
                className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 font-mono text-sm text-ink-strong focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="new-status-label"
                className="block text-xs font-medium text-ink-strong"
              >
                Label
              </label>
              <input
                id="new-status-label"
                type="text"
                maxLength={48}
                placeholder="Excused"
                value={newLabel}
                onChange={(event) => setNewLabel(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm text-ink-strong focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="new-status-tone"
                className="block text-xs font-medium text-ink-strong"
              >
                Tone
              </label>
              <select
                id="new-status-tone"
                value={newTone}
                onChange={(event) =>
                  setNewTone(event.target.value as AttendanceStatusTone)
                }
                className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm text-ink-strong focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                {TONE_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="new-status-order"
                className="block text-xs font-medium text-ink-strong"
              >
                Display order (optional)
              </label>
              <input
                id="new-status-order"
                type="number"
                min={0}
                max={999}
                placeholder="30"
                value={newOrder}
                onChange={(event) => setNewOrder(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm tabular-nums text-ink-strong focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>
          </div>

          <button
            type="submit"
            disabled={createMutation.isPending}
            className="btn-tactile inline-flex h-10 items-center gap-1.5 rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-60"
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            <span>Add status</span>
          </button>
        </form>
      </section>

      <AlertDialog
        open={Boolean(pendingDeactivate)}
        onOpenChange={(open) => {
          if (!open) {
            setPendingDeactivate(null);
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              Deactivate "{pendingDeactivate?.label}"?
            </AlertDialogTitle>
            <AlertDialogDescription>
              Historical attendance marks using this status remain preserved,
              but instructors will no longer see it as an option for new roll
              calls. You can reactivate it at any time.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={updateMutation.isPending}>
              Cancel
            </AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={updateMutation.isPending}
              onClick={() => {
                if (!pendingDeactivate) {
                  return;
                }
                updateMutation.mutate({
                  id: pendingDeactivate.id,
                  label: pendingDeactivate.label,
                  tone: pendingDeactivate.tone,
                  displayOrder: pendingDeactivate.display_order,
                  isActive: false,
                });
              }}
            >
              Deactivate
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
