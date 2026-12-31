import { useMutation } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type Role,
  toApiRequestError,
} from "@/api/client";
import {
  assignableRolesForActor,
  requiresEmployeeId,
  requiresEnrollmentNumber,
} from "@/auth/roles";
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
import { formatRole } from "@/lib/format";

interface CreatePersonDialogProps {
  open: boolean;
  actorRole: Role;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}

/** Modal dialog for creating a new institutional person record. */
export function CreatePersonDialog({
  open,
  actorRole,
  onClose,
  onSuccess,
}: CreatePersonDialogProps) {
  const availableRoles = assignableRolesForActor(actorRole);

  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [phone, setPhone] = useState("");
  const [selectedRoles, setSelectedRoles] = useState<Role[]>([]);
  const [enrollmentNumber, setEnrollmentNumber] = useState("");
  const [employeeId, setEmployeeId] = useState("");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [touched, setTouched] = useState<{ name: boolean; email: boolean }>({
    name: false,
    email: false,
  });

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

  const createMutation = useMutation({
    mutationFn: async (params: {
      name: string;
      email: string;
      phone: string | null;
      roles: Role[];
      enrollment_number: string | null;
      employee_id: string | null;
    }) => {
      const res = await apiClient.POST("/api/v1/persons", {
        body: params,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create person.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      toast.success("Person created.");
      await onSuccess();
      resetAndClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create person.",
      );
    },
  });

  const submitting = createMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const trimmedName = name.trim();
    const trimmedEmail = email.trim();
    if (!trimmedName || !trimmedEmail) {
      setTouched({ name: true, email: true });
      setErrorMessage("Name and email are required.");
      document
        .getElementById(
          !trimmedName ? "create-person-name" : "create-person-email",
        )
        ?.focus();
      return;
    }
    if (selectedRoles.length === 0) {
      setErrorMessage("Select at least one role.");
      return;
    }
    if (needsEnrollment && !enrollmentNumber.trim()) {
      setErrorMessage("Enrollment number is required for the Student role.");
      return;
    }
    if (needsEmployeeId && !employeeId.trim()) {
      setErrorMessage(
        "Employee ID is required for Faculty or Guest Instructor roles.",
      );
      return;
    }

    createMutation.mutate({
      name: trimmedName,
      email: trimmedEmail,
      phone: phone.trim() ? phone.trim() : null,
      roles: selectedRoles,
      enrollment_number: needsEnrollment ? enrollmentNumber.trim() : null,
      employee_id: needsEmployeeId ? employeeId.trim() : null,
    });
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen && !submitting) {
          resetAndClose();
        }
      }}
    >
      <DialogContent
        onInteractOutside={(event) => {
          if (name.trim().length > 0 || email.trim().length > 0) {
            event.preventDefault();
          }
        }}
        className="sm:max-w-lg"
      >
        <DialogHeader>
          <DialogTitle>Create person</DialogTitle>
          <DialogDescription>
            Add a new institutional account and assign its initial roles.
          </DialogDescription>
        </DialogHeader>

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
            <Input
              id="create-person-name"
              type="text"
              required
              aria-invalid={
                touched.name && name.trim() === "" ? true : undefined
              }
              aria-describedby={
                touched.name && name.trim() === ""
                  ? "create-person-name-error"
                  : undefined
              }
              value={name}
              onBlur={() => setTouched((prev) => ({ ...prev, name: true }))}
              onChange={(event) => setName(event.target.value)}
            />
            {touched.name && name.trim() === "" ? (
              <p
                id="create-person-name-error"
                className="text-xs text-status-red-text"
              >
                Name is required.
              </p>
            ) : null}
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="create-person-email"
              className="block text-sm font-medium text-ink-strong"
            >
              Email
            </label>
            <Input
              id="create-person-email"
              type="email"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              required
              aria-invalid={
                touched.email && email.trim() === "" ? true : undefined
              }
              aria-describedby={
                touched.email && email.trim() === ""
                  ? "create-person-email-error"
                  : undefined
              }
              value={email}
              onBlur={() => setTouched((prev) => ({ ...prev, email: true }))}
              onChange={(event) => setEmail(event.target.value)}
            />
            {touched.email && email.trim() === "" ? (
              <p
                id="create-person-email-error"
                className="text-xs text-status-red-text"
              >
                Email is required.
              </p>
            ) : null}
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="create-person-phone"
              className="block text-sm font-medium text-ink-strong"
            >
              Phone (optional)
            </label>
            <Input
              id="create-person-phone"
              type="tel"
              value={phone}
              onChange={(event) => setPhone(event.target.value)}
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
                  className="flex cursor-pointer items-center gap-2 rounded-sm border border-border-hairline px-3 py-2 text-sm text-ink-strong hover:bg-surface-muted"
                >
                  <input
                    type="checkbox"
                    checked={selectedRoles.includes(role)}
                    onChange={() => toggleRole(role)}
                    className="h-4 w-4 accent-primary"
                  />
                  <span>{formatRole(role)}</span>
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
              <Input
                id="create-person-enrollment"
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
                htmlFor="create-person-employee-id"
                className="block text-sm font-medium text-ink-strong"
              >
                Employee ID
              </label>
              <Input
                id="create-person-employee-id"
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
              onClick={resetAndClose}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={submitting}>
              {submitting ? "Creating…" : "Create person"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
