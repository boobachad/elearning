import { AlertCircle, AlertTriangle, CheckCircle2, Info } from "lucide-react";
import type { ReactNode } from "react";

export type AlertVariant = "info" | "success" | "warning" | "error";

interface AlertBannerProps {
  variant: AlertVariant;
  title?: string;
  message: ReactNode;
  action?: ReactNode;
  className?: string;
}

const VARIANT_CLASSES: Record<AlertVariant, string> = {
  info: "border-border-hairline bg-surface-tint text-ink-strong",
  success:
    "border-status-green-border bg-status-green-soft text-status-green-text",
  warning:
    "border-status-amber-border bg-status-amber-soft text-status-amber-text",
  error: "border-status-red-border bg-status-red-soft text-status-red-text",
};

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

/** Inline alert banner with uniform 1px semantic border and tinted surface. */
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
    <div
      role={role}
      className={`rounded-sm border px-4 py-3 ${VARIANT_CLASSES[variant]} ${className}`.trim()}
    >
      <div className="flex items-start gap-3">
        <div className="mt-0.5">
          <VariantIcon variant={variant} />
        </div>
        <div className="min-w-0 flex-1 space-y-2">
          {title ? <p className="text-sm font-semibold">{title}</p> : null}
          <div className="text-sm leading-snug">{message}</div>
          {action ? (
            <div className="flex flex-wrap items-center gap-2 pt-1">
              {action}
            </div>
          ) : null}
        </div>
      </div>
    </div>
  );
}
