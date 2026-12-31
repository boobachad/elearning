import { useCallback, useEffect, useRef, useState } from "react";

export interface UseHybridInfiniteScrollOptions {
  /** Whether more pages are available from the server. */
  hasNextPage: boolean;
  /** Whether any page fetch is currently in flight. */
  isFetching: boolean;
  /** Callback to request the next page (typically `fetchNextPage` from `useInfiniteQuery`). */
  fetchNextPage: () => unknown;
  /** Maximum number of automatic IntersectionObserver fetches before requiring an explicit click (default: 2). */
  maxAutoFetches?: number;
  /** Reset key (e.g., serialized filter signature) that resets the auto-fetch counter when filters change. */
  resetKey?: string;
}

export interface UseHybridInfiniteScrollResult {
  /** Ref to attach to a single sentinel element placed OUTSIDE the rendered list/table. */
  sentinelRef: (node: HTMLElement | null) => void;
  /** True once automatic fetches have reached `maxAutoFetches` and manual Load More is active. */
  manualOnly: boolean;
  /** True when more pages remain and manual Load More button should be shown. */
  showLoadMoreButton: boolean;
  /** Number of automatic fetches performed for the current filter key. */
  autoFetchCount: number;
  /** Trigger the next page manually (resets the auto-fetch counter for another cycle if desired, or simply fetches). */
  loadMore: () => void;
}

/**
 * Hybrid infinite scroll hook (SSOT §3 Track 7):
 * - Automatically loads up to `maxAutoFetches` (default 2) additional pages via IntersectionObserver
 *   when the sentinel enters the viewport (guarded by `hasNextPage && !isFetching`).
 * - Transitions cleanly to an explicit "Load more (N remaining)" button thereafter so keyboard and
 *   screen-reader users can still reach footers and pagination never runs away.
 */
export function useHybridInfiniteScroll({
  hasNextPage,
  isFetching,
  fetchNextPage,
  maxAutoFetches = 2,
  resetKey = "",
}: UseHybridInfiniteScrollOptions): UseHybridInfiniteScrollResult {
  const [autoFetchCount, setAutoFetchCount] = useState(0);
  const [sentinelNode, setSentinelNode] = useState<HTMLElement | null>(null);
  const prevResetKeyRef = useRef(resetKey);

  useEffect(() => {
    if (prevResetKeyRef.current !== resetKey) {
      prevResetKeyRef.current = resetKey;
      setAutoFetchCount(0);
    }
  }, [resetKey]);

  const manualOnly = autoFetchCount >= maxAutoFetches;

  const sentinelRef = useCallback((node: HTMLElement | null) => {
    setSentinelNode(node);
  }, []);

  useEffect(() => {
    if (
      !sentinelNode ||
      !hasNextPage ||
      isFetching ||
      manualOnly ||
      typeof IntersectionObserver === "undefined"
    ) {
      return;
    }

    let triggered = false;
    const observer = new IntersectionObserver(
      (entries) => {
        const entry = entries[0];
        if (!entry?.isIntersecting || triggered) {
          return;
        }
        triggered = true;
        setAutoFetchCount((c) => c + 1);
        void fetchNextPage();
      },
      { rootMargin: "200px 0px" },
    );

    observer.observe(sentinelNode);
    return () => {
      observer.disconnect();
    };
  }, [sentinelNode, hasNextPage, isFetching, manualOnly, fetchNextPage]);

  const loadMore = useCallback(() => {
    if (!hasNextPage || isFetching) {
      return;
    }
    void fetchNextPage();
  }, [hasNextPage, isFetching, fetchNextPage]);

  return {
    sentinelRef,
    manualOnly,
    showLoadMoreButton: hasNextPage && manualOnly,
    autoFetchCount,
    loadMore,
  };
}
