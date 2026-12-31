import { useMutation } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type PersonSummary,
  toApiRequestError,
} from "@/api/client";
import { requiresEmployeeId, requiresEnrollmentNumber } from "@/auth/roles";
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

interface EditPersonDialogProps {
  target: PersonSummary;
  onClose: () => void;
  onSuccess: () => Promise<void>;
}

/** Modal dialog for editing an existing person's profile and institutional identifiers. */
export function EditPersonDialog({
  target,
  onClose,
  onSuccess,
}: EditPersonDialogProps) {
  const [name, setName] = useState(target.name);
  const [email, setEmail] = useState(target.email);
  const [phone, setPhone] = useState(target.phone ?? "");
  const [enrollmentNumber, setEnrollmentNumber] = useState(
    target.enrollment_number ?? "",
  );
  const [employeeId, setEmployeeId] = useState(target.employee_id ?? "");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [touched, setTouched] = useState<{ name: boolean; email: boolean }>({
    name: false,
    email: false,
  });

  const needsEnrollment = requiresEnrollmentNumber(target.roles);
  const needsEmployeeId = requiresEmployeeId(target.roles);
  const emailChanged =
    email.trim().toLowerCase() !== target.email.toLowerCase();

  const updatePersonMutation = useMutation({
    mutationFn: async (params: {
      name: string;
      email: string;
      phone: string | null;
      enrollment_number: string | null;
      employee_id: string | null;
    }) => {
      const res = await apiClient.PATCH("/api/v1/persons/{id}", {
        params: { path: { id: target.id } },
        body: params,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update person.",
        );
      }
      return res.data;
    },
    onSuccess: async (data) => {
      toast.success(`Updated ${data.name}.`);
      await onSuccess();
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update person.",
      );
    },
  });

  const submitting = updatePersonMutation.isPending;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    const trimmedName = name.trim();
    const trimmedEmail = email.trim();
    if (!trimmedName || !trimmedEmail) {
      setTouched({ name: true, email: true });
      setErrorMessage("Name and email are required.");
      document
        .getElementById(!trimmedName ? "edit-person-name" : "edit-person-email")
        ?.focus();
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

    updatePersonMutation.mutate({
      name: trimmedName,
      email: trimmedEmail,
      phone: phone.trim() ? phone.trim() : null,
      enrollment_number: needsEnrollment ? enrollmentNumber.trim() : null,
      employee_id: needsEmployeeId ? employeeId.trim() : null,
    });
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
      <DialogContent
        className="sm:max-w-lg"
        onInteractOutside={(event) => {
          const isDirty =
            name.trim() !== target.name ||
            email.trim() !== target.email ||
            enrollmentNumber.trim() !== (target.enrollment_number ?? "") ||
            employeeId.trim() !== (target.employee_id ?? "");
          if (isDirty || submitting) {
            event.preventDefault();
          }
        }}
      >
        <DialogHeader>
          <DialogTitle>Edit {target.name}</DialogTitle>
          <DialogDescription>
            Update profile details and institutional identifiers.
          </DialogDescription>
        </DialogHeader>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-1.5">
            <label
              htmlFor="edit-person-name"
              className="block text-sm font-medium text-ink-strong"
            >
              Full name
            </label>
            <Input
              id="edit-person-name"
              type="text"
              required
              aria-invalid={
                touched.name && name.trim() === "" ? true : undefined
              }
              aria-describedby={
                touched.name && name.trim() === ""
                  ? "edit-person-name-error"
                  : undefined
              }
              value={name}
              onBlur={() => setTouched((prev) => ({ ...prev, name: true }))}
              onChange={(event) => setName(event.target.value)}
            />
            {touched.name && name.trim() === "" ? (
              <p
                id="edit-person-name-error"
                className="text-xs text-status-red-text"
              >
                Name is required.
              </p>
            ) : null}
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="edit-person-email"
              className="block text-sm font-medium text-ink-strong"
            >
              Email
            </label>
            <Input
              id="edit-person-email"
              type="email"
              required
              aria-invalid={
                touched.email && email.trim() === "" ? true : undefined
              }
              aria-describedby={
                touched.email && email.trim() === ""
                  ? "edit-person-email-error"
                  : undefined
              }
              value={email}
              onBlur={() => setTouched((prev) => ({ ...prev, email: true }))}
              onChange={(event) => setEmail(event.target.value)}
            />
            {touched.email && email.trim() === "" ? (
              <p
                id="edit-person-email-error"
                className="text-xs text-status-red-text"
              >
                Email is required.
              </p>
            ) : null}
            {target.google_linked && emailChanged ? (
              <p className="text-xs text-status-amber-text">
                Changing email will unlink Google SSO until the user signs in
                with the new email.
              </p>
            ) : null}
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="edit-person-phone"
              className="block text-sm font-medium text-ink-strong"
            >
              Phone (optional)
            </label>
            <Input
              id="edit-person-phone"
              type="tel"
              value={phone}
              onChange={(event) => setPhone(event.target.value)}
            />
          </div>

          {needsEnrollment ? (
            <div className="space-y-1.5">
              <label
                htmlFor="edit-person-enrollment"
                className="block text-sm font-medium text-ink-strong"
              >
                Enrollment number
              </label>
              <Input
                id="edit-person-enrollment"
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
                htmlFor="edit-person-employee"
                className="block text-sm font-medium text-ink-strong"
              >
                Employee ID
              </label>
              <Input
                id="edit-person-employee"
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
              Cancel
            </Button>
            <Button type="submit" disabled={submitting}>
              {submitting ? "Saving…" : "Save changes"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
