import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useHybridInfiniteScroll } from "@/hooks/useHybridInfiniteScroll";

type ObserverCallback = IntersectionObserverCallback;

function HybridScrollHarness({
  hasNextPage = true,
  isFetching,
  fetchNextPage,
}: {
  hasNextPage?: boolean;
  isFetching: boolean;
  fetchNextPage: () => void;
}) {
  const { sentinelRef, showLoadMoreButton, autoFetchCount, loadMore } =
    useHybridInfiniteScroll({
      hasNextPage,
      isFetching,
      fetchNextPage,
      maxAutoFetches: 2,
    });
  return (
    <div>
      <output data-testid="count">{autoFetchCount}</output>
      <div ref={sentinelRef} data-testid="sentinel" />
      {showLoadMoreButton ? (
        <button type="button" onClick={loadMore}>
          Load more
        </button>
      ) : null}
    </div>
  );
}

describe("useHybridInfiniteScroll", () => {
  let lastCallback: ObserverCallback | null = null;
  let lastObserver: IntersectionObserver | null = null;
  const originalIO = globalThis.IntersectionObserver;

  beforeEach(() => {
    lastCallback = null;
    class MockIntersectionObserver implements IntersectionObserver {
      readonly root = null;
      readonly rootMargin = "";
      readonly thresholds = [0];
      constructor(cb: ObserverCallback) {
        lastCallback = cb;
        lastObserver = this;
      }
      observe() {}
      unobserve() {}
      disconnect() {}
      takeRecords(): IntersectionObserverEntry[] {
        return [];
      }
    }
    globalThis.IntersectionObserver = MockIntersectionObserver;
  });

  afterEach(() => {
    globalThis.IntersectionObserver = originalIO;
  });

  function triggerIntersection() {
    if (!lastCallback) {
      throw new Error("Expected IntersectionObserver callback");
    }
    act(() => {
      if (lastObserver) {
        lastCallback?.(
          [{ isIntersecting: true } as IntersectionObserverEntry],
          lastObserver,
        );
      }
    });
  }

  it("auto-fetches up to 2 batches then switches to manual Load more button", () => {
    const fetchNextPage = vi.fn();

    const { rerender } = render(
      <HybridScrollHarness isFetching={false} fetchNextPage={fetchNextPage} />,
    );

    // Batch 1 auto-fetch
    triggerIntersection();
    expect(fetchNextPage).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("count")).toHaveTextContent("1");
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();

    // Simulate fetch cycle completing so observer re-attaches
    rerender(
      <HybridScrollHarness isFetching={true} fetchNextPage={fetchNextPage} />,
    );
    rerender(
      <HybridScrollHarness isFetching={false} fetchNextPage={fetchNextPage} />,
    );

    // Batch 2 auto-fetch -> hits cap (2) -> switches to manual button
    triggerIntersection();
    expect(fetchNextPage).toHaveBeenCalledTimes(2);
    expect(screen.getByTestId("count")).toHaveTextContent("2");
    expect(
      screen.getByRole("button", { name: "Load more" }),
    ).toBeInTheDocument();

    // Manual button fetches batch 3
    fireEvent.click(screen.getByRole("button", { name: "Load more" }));
    expect(fetchNextPage).toHaveBeenCalledTimes(3);
  });

  it("ignores intersections while fetching and hides Load more when no next page exists", () => {
    const fetchNextPage = vi.fn();

    const { rerender } = render(
      <HybridScrollHarness isFetching={true} fetchNextPage={fetchNextPage} />,
    );

    // Observer should not trigger fetchNextPage while a request is already in flight
    expect(fetchNextPage).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();

    // When hasNextPage is false, Load more button remains hidden
    rerender(
      <HybridScrollHarness
        isFetching={false}
        hasNextPage={false}
        fetchNextPage={fetchNextPage}
      />,
    );
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
  });
});
