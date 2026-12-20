import "@testing-library/jest-dom/vitest";
import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CountdownClock } from "./CountdownClock";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("CountdownClock", () => {
  it("fires onExpire exactly once when the remaining window reaches zero", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-04-15T12:00:00.000Z"));
    const onExpire = vi.fn();

    render(
      <CountdownClock
        mode="remaining"
        editableUntil="2026-04-15T12:00:03.000Z"
        onExpire={onExpire}
      />,
    );

    expect(screen.getByText("3s remaining")).toBeInTheDocument();
    expect(onExpire).not.toHaveBeenCalled();

    act(() => {
      vi.advanceTimersByTime(3000);
    });

    expect(screen.getByText("0m remaining")).toBeInTheDocument();
    expect(onExpire).toHaveBeenCalledTimes(1);

    act(() => {
      vi.advanceTimersByTime(5000);
    });

    expect(onExpire).toHaveBeenCalledTimes(1);
  });

  it("re-syncs immediately when the document returns to visible", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-04-15T12:00:00.000Z"));
    const onExpire = vi.fn();

    render(
      <CountdownClock
        mode="remaining"
        editableUntil="2026-04-15T12:05:00.000Z"
        onExpire={onExpire}
      />,
    );

    vi.setSystemTime(new Date("2026-04-15T12:06:00.000Z"));
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"));
    });

    expect(onExpire).toHaveBeenCalledTimes(1);
  });
});
