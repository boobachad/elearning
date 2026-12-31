import type { PersonSummary } from "@/api/client";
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

interface DeactivatePersonDialogProps {
  target: PersonSummary;
  onClose: () => void;
  onConfirm: (person: PersonSummary) => Promise<void>;
  submitting: boolean;
  errorMessage: string | null;
}

/** Confirmation AlertDialog for deactivating an active person account. */
export function DeactivatePersonDialog({
  target,
  onClose,
  onConfirm,
  submitting,
  errorMessage,
}: DeactivatePersonDialogProps) {
  return (
    <AlertDialog
      open
      onOpenChange={(nextOpen) => {
        if (!nextOpen && !submitting) {
          onClose();
        }
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Deactivate {target.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            This revokes active sessions for{" "}
            <span className="font-mono text-ink-strong">{target.email}</span>{" "}
            and prevents future sign-ins until reactivated. Historical academic
            and attendance records remain intact.
          </AlertDialogDescription>
        </AlertDialogHeader>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <AlertDialogFooter>
          <AlertDialogCancel disabled={submitting} onClick={onClose}>
            Cancel
          </AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={submitting}
            onClick={(event) => {
              event.preventDefault();
              void onConfirm(target);
            }}
          >
            Deactivate person
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
