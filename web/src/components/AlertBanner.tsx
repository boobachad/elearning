import { AlertCircle, AlertTriangle, CheckCircle2, Info } from "lucide-react";
import type { ReactNode } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { cn } from "@/lib/utils";

type AlertVariant = "info" | "success" | "warning" | "error";

interface AlertBannerProps {
  variant: AlertVariant;
  title?: string;
  message: ReactNode;
  action?: ReactNode;
  className?: string;
}

const ALERT_VARIANT_MAP = {
  info: "default",
  success: "success",
  warning: "warning",
  error: "destructive",
} as const;

function VariantIcon({ variant }: { variant: AlertVariant }) {
  switch (variant) {
    case "success":
      return <CheckCircle2 className="h-5 w-5 shrink-0" aria-hidden="true" />;
    case "warning":
      return <AlertTriangle className="h-5 w-5 shrink-0" aria-hidden="true" />;
    case "error":
      return <AlertCircle className="h-5 w-5 shrink-0" aria-hidden="true" />;
    default:
      return <Info className="h-5 w-5 shrink-0" aria-hidden="true" />;
  }
}

/** Inline alert banner wrapping shadcn/ui Alert with Editorial Academic Ledger semantic variants. */
export function AlertBanner({
  variant,
  title,
  message,
  action,
  className = "",
}: AlertBannerProps) {
  const role =
    variant === "error" || variant === "warning" ? "alert" : "status";
  return (
    <Alert
      role={role}
      variant={ALERT_VARIANT_MAP[variant]}
      className={cn("rounded-sm", className)}
    >
      <div className="flex items-start gap-3">
        <div className="mt-0.5">
          <VariantIcon variant={variant} />
        </div>
        <div className="min-w-0 flex-1 space-y-2">
          {title ? (
            <AlertTitle className="mb-0 text-sm">{title}</AlertTitle>
          ) : null}
          <AlertDescription className="text-sm leading-snug">
            {message}
          </AlertDescription>
          {action ? (
            <div className="flex flex-wrap items-center gap-2 pt-1">
              {action}
            </div>
          ) : null}
        </div>
      </div>
    </Alert>
  );
}
