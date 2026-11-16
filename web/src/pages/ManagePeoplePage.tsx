import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type PersonSummary,
  type Role,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import {
  assignableRolesForActor,
  canMutatePerson,
  canUnlinkGoogle,
  requiresEmployeeId,
  requiresEnrollmentNumber,
} from "../auth/roles";
import { AlertBanner } from "../components/AlertBanner";

function modalDialogRef(dialog: HTMLDialogElement | null) {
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

function AddPersonDialog({
  actorRole,
  onClose,
  onSuccess,
}: {
  actorRole: Role;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const availableRoles = assignableRolesForActor(actorRole);

  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [phone, setPhone] = useState("");
  const [selectedRoles, setSelectedRoles] = useState<Role[]>([]);
  const [enrollmentNumber, setEnrollmentNumber] = useState("");
  const [employeeId, setEmployeeId] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const needsEnrollment = requiresEnrollmentNumber(selectedRoles);
  const needsEmployeeId = requiresEmployeeId(selectedRoles);

  const resetAndClose = () => {
    setName("");
    setEmail("");
    setPhone("");
    setSelectedRoles([]);
    setEnrollmentNumber("");
    setEmployeeId("");
    setErrorMessage(null);
    onClose();
  };

  const toggleRole = (role: Role) => {
    setSelectedRoles((prev) =>
      prev.includes(role) ? prev.filter((r) => r !== role) : [...prev, role],
    );
  };

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const trimmedName = name.trim();
    const trimmedEmail = email.trim();
    if (!trimmedName || !trimmedEmail) {
      setErrorMessage("Name and email are required.");
      return;
    }
    if (selectedRoles.length === 0) {
      setErrorMessage("Select at least one role.");
      return;
    }
    if (needsEnrollment && !enrollmentNumber.trim()) {
      setErrorMessage("Enrollment number is required for STUDENT role.");
      return;
    }
    if (needsEmployeeId && !employeeId.trim()) {
      setErrorMessage(
        "Employee ID is required for FACULTY or GUEST_INSTRUCTOR role.",
      );
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/persons", {
        body: {
          name: trimmedName,
          email: trimmedEmail,
          phone: phone.trim() ? phone.trim() : null,
          roles: selectedRoles,
          enrollment_number: needsEnrollment ? enrollmentNumber.trim() : null,
          employee_id: needsEmployeeId ? employeeId.trim() : null,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create person.",
        );
      }
      toast.success("Person created.");
      await onSuccess();
      resetAndClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create person.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="add-person-title"
      onCancel={(event) => {
        event.preventDefault();
        resetAndClose();
      }}
      className="m-auto w-full max-w-lg rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-5">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="add-person-title"
            className="text-lg font-semibold text-ink-strong"
          >
            Add person
          </h2>
          <button
            type="button"
            onClick={resetAndClose}
            aria-label="Close dialog"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-1.5">
            <label
              htmlFor="create-person-name"
              className="block text-sm font-medium text-ink-strong"
            >
              Name
            </label>
            <input
              id="create-person-name"
              type="text"
              required
              value={name}
              onChange={(event) => setName(event.target.value)}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="create-person-email"
              className="block text-sm font-medium text-ink-strong"
            >
              Email
            </label>
            <input
              id="create-person-email"
              type="email"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              required
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="create-person-phone"
              className="block text-sm font-medium text-ink-strong"
            >
              Phone (optional)
            </label>
            <input
              id="create-person-phone"
              type="tel"
              value={phone}
              onChange={(event) => setPhone(event.target.value)}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium text-ink-strong">
              Roles
            </legend>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {availableRoles.map((role) => (
                <label
                  key={role}
                  className="flex items-center gap-2 rounded-sm border border-border-hairline px-3 py-2 text-sm text-ink-strong hover:bg-surface-muted"
                >
                  <input
                    type="checkbox"
                    checked={selectedRoles.includes(role)}
                    onChange={() => toggleRole(role)}
                    className="h-4 w-4 accent-primary"
                  />
                  <span>{role}</span>
                </label>
              ))}
            </div>
          </fieldset>

          {needsEnrollment ? (
            <div className="space-y-1.5">
              <label
                htmlFor="create-person-enrollment"
                className="block text-sm font-medium text-ink-strong"
              >
                Enrollment number
              </label>
              <input
                id="create-person-enrollment"
                type="text"
                required
                value={enrollmentNumber}
                onChange={(event) => setEnrollmentNumber(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 font-mono text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>
          ) : null}

          {needsEmployeeId ? (
            <div className="space-y-1.5">
              <label
                htmlFor="create-person-employee-id"
                className="block text-sm font-medium text-ink-strong"
              >
                Employee ID
              </label>
              <input
                id="create-person-employee-id"
                type="text"
                required
                value={employeeId}
                onChange={(event) => setEmployeeId(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 font-mono text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>
          ) : null}

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            <button
              type="button"
              onClick={resetAndClose}
              className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
            >
              Create person
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function AddRoleDialog({
  target,
  actorRole,
  onClose,
  onSuccess,
}: {
  target: PersonSummary;
  actorRole: Role;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}) {
  const grantableRoles = assignableRolesForActor(actorRole).filter(
    (role) => !target.roles.includes(role),
  );

  const [selectedRole, setSelectedRole] = useState<Role | "">(
    grantableRoles[0] ?? "",
  );
  const [enrollmentNumber, setEnrollmentNumber] = useState("");
  const [employeeId, setEmployeeId] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const effectiveRole = selectedRole || grantableRoles[0] || "";
  const needsEnrollment =
    effectiveRole === "STUDENT" && !target.enrollment_number;
  const needsEmployeeId =
    (effectiveRole === "FACULTY" || effectiveRole === "GUEST_INSTRUCTOR") &&
    !target.employee_id;

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (!effectiveRole) {
      setErrorMessage("Select a role to grant.");
      return;
    }
    if (needsEnrollment && !enrollmentNumber.trim()) {
      setErrorMessage("Enrollment number is required for STUDENT role.");
      return;
    }
    if (needsEmployeeId && !employeeId.trim()) {
      setErrorMessage(
        "Employee ID is required for FACULTY or GUEST_INSTRUCTOR role.",
      );
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/persons/{id}/roles", {
        params: { path: { id: target.id } },
        body: {
          role: effectiveRole,
          enrollment_number: needsEnrollment ? enrollmentNumber.trim() : null,
          employee_id: needsEmployeeId ? employeeId.trim() : null,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to grant role.",
        );
      }
      toast.success(`Granted ${effectiveRole} to ${target.name}.`);
      await onSuccess();
      onClose();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError ? err.message : "Unable to grant role.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="add-role-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <div className="flex items-center justify-between border-b border-border-hairline pb-3">
          <h2
            id="add-role-title"
            className="text-lg font-semibold text-ink-strong"
          >
            Add role for {target.name}
          </h2>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close dialog"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-1.5">
            <label
              htmlFor="grant-role-select"
              className="block text-sm font-medium text-ink-strong"
            >
              Role
            </label>
            <select
              id="grant-role-select"
              value={effectiveRole}
              onChange={(event) => setSelectedRole(event.target.value as Role)}
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              {grantableRoles.map((role) => (
                <option key={role} value={role}>
                  {role}
                </option>
              ))}
            </select>
          </div>

          {needsEnrollment ? (
            <div className="space-y-1.5">
              <label
                htmlFor="grant-role-enrollment"
                className="block text-sm font-medium text-ink-strong"
              >
                Enrollment number
              </label>
              <input
                id="grant-role-enrollment"
                type="text"
                required
                value={enrollmentNumber}
                onChange={(event) => setEnrollmentNumber(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 font-mono text-sm text-ink-strong"
              />
            </div>
          ) : null}

          {needsEmployeeId ? (
            <div className="space-y-1.5">
              <label
                htmlFor="grant-role-employee-id"
                className="block text-sm font-medium text-ink-strong"
              >
                Employee ID
              </label>
              <input
                id="grant-role-employee-id"
                type="text"
                required
                value={employeeId}
                onChange={(event) => setEmployeeId(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 font-mono text-sm text-ink-strong"
              />
            </div>
          ) : null}

          <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
            <button
              type="button"
              onClick={onClose}
              className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting || grantableRoles.length === 0}
              className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60"
            >
              Grant role
            </button>
          </div>
        </form>
      </div>
    </dialog>
  );
}

function DeactivatePersonDialog({
  target,
  onClose,
  onConfirm,
  submitting,
  errorMessage,
}: {
  target: PersonSummary;
  onClose: () => void;
  onConfirm: (person: PersonSummary) => Promise<void>;
  submitting: boolean;
  errorMessage: string | null;
}) {
  return (
    <dialog
      ref={modalDialogRef}
      aria-labelledby="deactivate-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <div className="space-y-4">
        <h2
          id="deactivate-title"
          className="text-lg font-semibold text-ink-strong"
        >
          Deactivate {target.name}?
        </h2>
        <p className="text-sm text-ink-body">
          Deactivate {target.name}? They will be signed out immediately.
        </p>
        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}
        <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
          <button
            type="button"
            disabled={submitting}
            onClick={onClose}
            className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={submitting}
            onClick={() => {
              void onConfirm(target);
            }}
            className="inline-flex h-10 items-center justify-center rounded-sm bg-status-red-text px-4 text-sm font-medium text-surface hover:opacity-90 disabled:opacity-60"
          >
            Deactivate person
          </button>
        </div>
      </div>
    </dialog>
  );
}

/** People governance workspace guarded to ADMIN and MANAGEMENT active roles. */
export function ManagePeoplePage() {
  const { person: actor } = useAuth();
  const queryClient = useQueryClient();

  const [addPersonOpen, setAddPersonOpen] = useState(false);
  const [addRoleTarget, setAddRoleTarget] = useState<PersonSummary | null>(
    null,
  );
  const [deactivateTarget, setDeactivateTarget] =
    useState<PersonSummary | null>(null);
  const [deactivateError, setDeactivateError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [mutating, setMutating] = useState(false);

  const {
    data: people = [],
    isPending,
    error,
  } = useQuery({
    queryKey: ["people", "manage"],
    queryFn: async (): Promise<PersonSummary[]> => {
      const res = await apiClient.GET("/api/v1/people", {});
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load people.",
        );
      }
      return res.data.items;
    },
    retry: false,
  });

  if (!actor) {
    return null;
  }

  const actorRole = actor.active_role;
  const showUnlinkGoogle = canUnlinkGoogle(actorRole);

  const invalidatePeople = async () => {
    await queryClient.invalidateQueries({ queryKey: ["people"] });
  };

  const handleDeactivate = async (target: PersonSummary) => {
    setMutating(true);
    setDeactivateError(null);
    try {
      const res = await apiClient.POST("/api/v1/persons/{id}/deactivate", {
        params: { path: { id: target.id } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to deactivate person.",
        );
      }
      toast.success(`${target.name} deactivated.`);
      setDeactivateError(null);
      setDeactivateTarget(null);
      await invalidatePeople();
    } catch (err) {
      setDeactivateError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to deactivate person.",
      );
    } finally {
      setMutating(false);
    }
  };

  const handleRemoveRole = async (target: PersonSummary, role: Role) => {
    setMutating(true);
    setActionError(null);
    try {
      const res = await apiClient.DELETE("/api/v1/persons/{id}/roles/{role}", {
        params: { path: { id: target.id, role } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to remove role.",
        );
      }
      toast.success(`Removed ${role} from ${target.name}.`);
      await invalidatePeople();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError ? err.message : "Unable to remove role.",
      );
    } finally {
      setMutating(false);
    }
  };

  const handleUnlinkGoogle = async (target: PersonSummary) => {
    setMutating(true);
    setActionError(null);
    try {
      const res = await apiClient.DELETE("/api/v1/persons/{id}/google", {
        params: { path: { id: target.id } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to unlink Google account.",
        );
      }
      toast.success(`Unlinked Google sign-in for ${target.name}.`);
      await invalidatePeople();
    } catch (err) {
      setActionError(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to unlink Google account.",
      );
    } finally {
      setMutating(false);
    }
  };

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
          Manage people
        </h1>

        <button
          type="button"
          onClick={() => setAddPersonOpen(true)}
          className="inline-flex h-10 items-center gap-2 rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        >
          <Plus className="h-4 w-4" aria-hidden="true" />
          <span>Add person</span>
        </button>
      </header>

      {actionError ? (
        <AlertBanner variant="error" message={actionError} />
      ) : null}
      {error ? (
        <AlertBanner
          variant="error"
          message={
            error instanceof Error ? error.message : "Unable to load people."
          }
        />
      ) : null}

      <section
        aria-label="Manage people directory"
        className="overflow-x-auto rounded-md border border-border-hairline bg-surface"
      >
        {isPending ? (
          <div className="space-y-2 p-4" aria-busy="true">
            <div className="h-9 rounded-xs bg-surface-muted animate-pulse" />
            <div className="h-10 rounded-xs bg-surface-muted animate-pulse" />
          </div>
        ) : people.length === 0 ? (
          <p className="p-6 text-sm text-ink-muted">No people records yet.</p>
        ) : (
          <table className="min-w-full border-collapse text-left text-sm">
            <thead className="sticky top-0 bg-surface-muted border-b border-border-hairline">
              <tr>
                <th
                  scope="col"
                  className="px-4 py-3 text-xs font-semibold uppercase tracking-wide text-ink-muted"
                >
                  Person
                </th>
                <th
                  scope="col"
                  className="px-4 py-3 text-xs font-semibold uppercase tracking-wide text-ink-muted"
                >
                  Status
                </th>
                <th
                  scope="col"
                  className="px-4 py-3 text-xs font-semibold uppercase tracking-wide text-ink-muted"
                >
                  Roles
                </th>
                <th
                  scope="col"
                  className="px-4 py-3 text-xs font-semibold uppercase tracking-wide text-ink-muted"
                >
                  Actions
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border-hairline">
              {people.map((person) => {
                const isSelf = person.id === actor.id;
                const mutable = canMutatePerson(actorRole, person.roles);
                const grantable = assignableRolesForActor(actorRole).filter(
                  (role) => !person.roles.includes(role),
                );
                const canDeactivateTarget =
                  person.account_status === "ACTIVE" && !isSelf;
                return (
                  <tr key={person.id} className="hover:bg-canvas align-top">
                    <td className="px-4 py-3">
                      <Link
                        to={`/persons/${person.id}`}
                        className="font-medium text-primary hover:text-primary-hover hover:underline"
                      >
                        {person.name}
                      </Link>
                      <p className="text-xs text-ink-muted">{person.email}</p>
                    </td>
                    <td className="whitespace-nowrap px-4 py-3">
                      <span
                        className={`inline-flex items-center rounded-xs border px-2 py-0.5 text-xs font-medium ${
                          person.account_status === "ACTIVE"
                            ? "border-status-green-border bg-status-green-soft text-status-green-text"
                            : "border-status-red-border bg-status-red-soft text-status-red-text"
                        }`}
                      >
                        {person.account_status}
                      </span>
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex flex-wrap gap-1.5">
                        {person.roles.map((role) => (
                          <span
                            key={role}
                            className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong"
                          >
                            <span>{role}</span>
                            {mutable && person.roles.length > 1 ? (
                              <button
                                type="button"
                                disabled={mutating}
                                aria-label={`Remove ${role} from ${person.name}`}
                                onClick={() => {
                                  void handleRemoveRole(person, role);
                                }}
                                className="rounded-xs p-0.5 text-ink-muted hover:bg-surface hover:text-status-red-text disabled:opacity-60"
                              >
                                <X className="h-3 w-3" aria-hidden="true" />
                              </button>
                            ) : null}
                          </span>
                        ))}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-4 py-3">
                      {mutable ? (
                        <div className="flex flex-wrap items-center gap-2">
                          {grantable.length > 0 ? (
                            <button
                              type="button"
                              disabled={mutating}
                              onClick={() => setAddRoleTarget(person)}
                              className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60"
                            >
                              Add role
                            </button>
                          ) : null}
                          {showUnlinkGoogle ? (
                            <button
                              type="button"
                              disabled={mutating || !person.google_linked}
                              onClick={() => {
                                void handleUnlinkGoogle(person);
                              }}
                              className="inline-flex h-8 items-center rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:cursor-not-allowed disabled:border-border-hairline disabled:bg-surface-muted disabled:text-ink-muted"
                            >
                              {person.google_linked
                                ? "Unlink Google"
                                : "Google not linked"}
                            </button>
                          ) : null}
                          {canDeactivateTarget ? (
                            <button
                              type="button"
                              disabled={mutating}
                              onClick={() => {
                                setDeactivateError(null);
                                setDeactivateTarget(person);
                              }}
                              className="inline-flex h-8 items-center rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-60"
                            >
                              Deactivate
                            </button>
                          ) : null}
                        </div>
                      ) : (
                        <span className="text-xs text-ink-muted">
                          Protected
                        </span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </section>

      {addPersonOpen ? (
        <AddPersonDialog
          actorRole={actorRole}
          onClose={() => setAddPersonOpen(false)}
          onSuccess={invalidatePeople}
        />
      ) : null}

      {addRoleTarget ? (
        <AddRoleDialog
          key={addRoleTarget.id}
          target={addRoleTarget}
          actorRole={actorRole}
          onClose={() => setAddRoleTarget(null)}
          onSuccess={invalidatePeople}
        />
      ) : null}

      {deactivateTarget ? (
        <DeactivatePersonDialog
          target={deactivateTarget}
          onClose={() => {
            setDeactivateError(null);
            setDeactivateTarget(null);
          }}
          onConfirm={handleDeactivate}
          submitting={mutating}
          errorMessage={deactivateError}
        />
      ) : null}
    </div>
  );
}
