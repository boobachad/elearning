import { useEffect, useState } from "react";

interface DelayedSkeletonProps {
  delayMs?: number;
  label?: string;
}

/** Suppresses loading skeleton flash for transitions completing under 150ms. */
export function DelayedSkeleton({
  delayMs = 150,
  label = "Loading workspace",
}: DelayedSkeletonProps) {
  const [visible, setVisible] = useState(delayMs <= 0);

  useEffect(() => {
    if (delayMs <= 0) {
      setVisible(true);
      return;
    }
    const timer = window.setTimeout(() => {
      setVisible(true);
    }, delayMs);
    return () => {
      window.clearTimeout(timer);
    };
  }, [delayMs]);

  if (!visible) {
    return null;
  }

  return (
    <section
      className="w-full space-y-4 rounded-md border border-border-hairline bg-surface p-6"
      aria-busy="true"
      aria-label={label}
    >
      <div className="h-5 w-40 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
      <div className="space-y-2.5">
        <div className="h-4 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
        <div className="h-4 w-5/6 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
        <div className="h-4 w-2/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
      </div>
    </section>
  );
}
