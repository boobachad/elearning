import type { PersonSummary } from "@/api/client";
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

interface DeactivatePersonDialogProps {
  target: PersonSummary;
  onClose: () => void;
  onConfirm: (person: PersonSummary) => Promise<void>;
  submitting: boolean;
  errorMessage: string | null;
}

/** Confirmation dialog for deactivating an active person account. */
export function DeactivatePersonDialog({
  target,
  onClose,
  onConfirm,
  submitting,
  errorMessage,
}: DeactivatePersonDialogProps) {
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
          <DialogTitle>Deactivate {target.name}?</DialogTitle>
          <DialogDescription>
            Deactivate {target.name}? They will be signed out immediately.
          </DialogDescription>
        </DialogHeader>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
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
          <Button
            type="button"
            variant="destructive"
            disabled={submitting}
            onClick={() => {
              void onConfirm(target);
            }}
          >
            Deactivate person
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
