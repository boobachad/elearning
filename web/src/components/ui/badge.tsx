import { cva, type VariantProps } from "class-variance-authority";
import type * as React from "react";
import { cn } from "@/lib/utils";

const badgeVariants = cva(
  "inline-flex shrink-0 items-center whitespace-nowrap rounded-pill border px-2 py-0.5 text-xs font-semibold transition-colors",
  {
    variants: {
      variant: {
        default: "border-transparent bg-primary text-primary-foreground",
        secondary: "border-border-hairline bg-surface-muted text-ink-strong",
        destructive:
          "border-status-red-border bg-status-red-soft text-status-red-text",
        outline: "border-border-control text-ink-body",
        success:
          "border-status-green-border bg-status-green-soft text-status-green-text",
        warning:
          "border-status-amber-border bg-status-amber-soft text-status-amber-text",
        muted:
          "border-status-slate-border bg-status-slate-soft text-status-slate-text",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  },
);

export type BadgeProps = React.ComponentProps<"span"> &
  VariantProps<typeof badgeVariants>;

export function Badge({ className, variant, ...props }: BadgeProps) {
  return (
    <span
      data-slot="badge"
      className={cn(badgeVariants({ variant }), className)}
      {...props}
    />
  );
}
