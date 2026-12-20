import { useMutation } from "@tanstack/react-query";
import { X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type PersonSummary,
  type Role,
  toApiRequestError,
} from "@/api/client";
import { assignableRolesForActor } from "@/auth/roles";
import { AlertBanner } from "@/components/AlertBanner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";

interface ManageRolesDialogProps {
  target: PersonSummary;
  actorRole: Role;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}

/** Modal dialog for granting and removing roles for a person. */
export function ManageRolesDialog({
  target,
  actorRole,
  onClose,
  onSuccess,
}: ManageRolesDialogProps) {
  const assignableRoles = assignableRolesForActor(actorRole);
  const grantableRoles = assignableRoles.filter(
    (role) => !target.roles.includes(role),
  );

  const [selectedRole, setSelectedRole] = useState<Role | "">(
    grantableRoles[0] ?? "",
  );
  const [enrollmentNumber, setEnrollmentNumber] = useState("");
  const [employeeId, setEmployeeId] = useState("");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const effectiveRole: Role | "" =
    selectedRole && grantableRoles.includes(selectedRole)
      ? selectedRole
      : (grantableRoles[0] ?? "");
  const needsEnrollment =
    effectiveRole === "STUDENT" && !target.enrollment_number;
  const needsEmployeeId =
    (effectiveRole === "FACULTY" || effectiveRole === "GUEST_INSTRUCTOR") &&
    !target.employee_id;

  const grantRoleMutation = useMutation({
    mutationFn: async (role: Role) => {
      const res = await apiClient.POST("/api/v1/persons/{id}/roles", {
        params: { path: { id: target.id } },
        body: {
          role,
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
      return role;
    },
    onSuccess: async (role) => {
      toast.success(`Granted ${role} to ${target.name}.`);
      setEnrollmentNumber("");
      setEmployeeId("");
      setSelectedRole("");
      await onSuccess();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError ? err.message : "Unable to grant role.",
      );
    },
  });

  const removeRoleMutation = useMutation({
    mutationFn: async (role: Role) => {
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
      return role;
    },
    onSuccess: async (role) => {
      toast.success(`Removed ${role} from ${target.name}.`);
      await onSuccess();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError ? err.message : "Unable to remove role.",
      );
    },
  });

  const submitting =
    grantRoleMutation.isPending || removeRoleMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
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

    grantRoleMutation.mutate(effectiveRole);
  };

  return (
    <Dialog
      open
      onOpenChange={(nextOpen) => {
        if (!nextOpen && !submitting) {
          onClose();
        }
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Manage roles for {target.name}</DialogTitle>
          <DialogDescription>
            Grant or remove institutional roles assigned to this account.
          </DialogDescription>
        </DialogHeader>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <div className="space-y-2">
          <p className="text-sm font-medium text-ink-strong">Current roles</p>
          <div className="flex flex-wrap gap-1.5">
            {target.roles.map((role) => (
              <span
                key={role}
                className="inline-flex items-center gap-1 rounded-xs border border-border-hairline bg-surface-muted px-2 py-1 text-xs font-medium text-ink-strong"
              >
                <span>{role}</span>
                {target.roles.length > 1 && assignableRoles.includes(role) ? (
                  <button
                    type="button"
                    disabled={submitting}
                    aria-label={`Remove ${role} from ${target.name}`}
                    onClick={() => {
                      setErrorMessage(null);
                      removeRoleMutation.mutate(role);
                    }}
                    className="rounded-xs p-0.5 text-ink-muted hover:bg-surface hover:text-status-red-text disabled:opacity-60"
                  >
                    <X className="h-3 w-3" aria-hidden="true" />
                  </button>
                ) : null}
              </span>
            ))}
          </div>
          {target.roles.length <= 1 ? (
            <p className="text-xs text-ink-muted">
              At least one role must remain assigned to this person.
            </p>
          ) : null}
        </div>

        {grantableRoles.length > 0 ? (
          <form
            onSubmit={handleSubmit}
            className="space-y-4 border-t border-border-hairline pt-4"
            noValidate
          >
            <div className="space-y-1.5">
              <label
                htmlFor="grant-role-select"
                className="block text-sm font-medium text-ink-strong"
              >
                Grant role
              </label>
              <select
                id="grant-role-select"
                value={effectiveRole}
                onChange={(event) => {
                  const matched = grantableRoles.find(
                    (role) => role === event.target.value,
                  );
                  if (matched) {
                    setSelectedRole(matched);
                  }
                }}
                className="h-9 w-full rounded-sm border border-input bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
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
                <Input
                  id="grant-role-enrollment"
                  type="text"
                  required
                  value={enrollmentNumber}
                  onChange={(event) => setEnrollmentNumber(event.target.value)}
                  className="font-mono"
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
                <Input
                  id="grant-role-employee-id"
                  type="text"
                  required
                  value={employeeId}
                  onChange={(event) => setEmployeeId(event.target.value)}
                  className="font-mono"
                />
              </div>
            ) : null}

            <DialogFooter className="border-t border-border-hairline pt-4">
              <Button
                type="button"
                variant="outline"
                disabled={submitting}
                onClick={onClose}
              >
                Done
              </Button>
              <Button type="submit" disabled={submitting}>
                Grant role
              </Button>
            </DialogFooter>
          </form>
        ) : (
          <DialogFooter className="border-t border-border-hairline pt-4">
            <Button
              type="button"
              variant="outline"
              disabled={submitting}
              onClick={onClose}
            >
              Done
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}
