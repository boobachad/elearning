import type * as React from "react";
import { cn } from "@/lib/utils";

function isApplePlatform(): boolean {
  if (typeof navigator === "undefined") return false;
  const platform =
    (navigator as Navigator & { userAgentData?: { platform?: string } })
      .userAgentData?.platform ??
    navigator.platform ??
    "";
  return /mac|iphone|ipad|ipod/i.test(platform);
}

export function Kbd({
  className,
  meta = false,
  children,
  ...props
}: React.ComponentProps<"kbd"> & {
  meta?: boolean;
}) {
  const modifier = meta ? (isApplePlatform() ? "⌘" : "Ctrl+") : null;

  return (
    <kbd
      data-slot="kbd"
      className={cn(
        "hidden pointer-fine:inline-flex items-center gap-0.5 rounded-sm border border-border-hairline bg-surface-muted px-1.5 py-0.5 font-mono text-xs leading-none font-medium text-ink-muted",
        className,
      )}
      {...props}
    >
      {modifier}
      {children}
    </kbd>
  );
}
