import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { THEME_STORAGE_KEY, useThemeStore } from "./useThemeStore";

describe("useThemeStore", () => {
  const originalStartViewTransition = (
    document as Document & { startViewTransition?: unknown }
  ).startViewTransition;
  const originalAnimate = document.documentElement.animate;
  const originalMatchMedia = window.matchMedia;

  beforeEach(() => {
    localStorage.clear();
    document.documentElement.removeAttribute("data-theme");
    document.documentElement.removeAttribute("data-theme-transition");
    document.documentElement.style.colorScheme = "";
    useThemeStore.setState({ preference: "system", resolvedTheme: "light" });
  });

  afterEach(() => {
    Object.defineProperty(document, "startViewTransition", {
      value: originalStartViewTransition,
      configurable: true,
      writable: true,
    });
    Object.defineProperty(document.documentElement, "animate", {
      value: originalAnimate,
      configurable: true,
      writable: true,
    });
    Object.defineProperty(window, "matchMedia", {
      value: originalMatchMedia,
      configurable: true,
      writable: true,
    });
  });

  it("persists preference and updates document theme and colorScheme", () => {
    useThemeStore.getState().setPreference("dark");

    expect(useThemeStore.getState().preference).toBe("dark");
    expect(useThemeStore.getState().resolvedTheme).toBe("dark");
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(document.documentElement.style.colorScheme).toBe("dark");
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toContain('"dark"');

    useThemeStore.getState().setPreference("light");
    expect(useThemeStore.getState().resolvedTheme).toBe("light");
    expect(document.documentElement.dataset.theme).toBe("light");
    expect(document.documentElement.style.colorScheme).toBe("light");
  });

  it("syncs theme changes received from another browser tab via storage", () => {
    useThemeStore.getState().setPreference("light");
    useThemeStore
      .getState()
      .syncFromStorage(JSON.stringify({ state: { preference: "dark" } }));

    expect(useThemeStore.getState().preference).toBe("dark");
    expect(useThemeStore.getState().resolvedTheme).toBe("dark");
    expect(document.documentElement.dataset.theme).toBe("dark");
  });

  it("uses View Transitions API circular clip-path reveal when supported and motion is allowed", async () => {
    useThemeStore.getState().setPreference("light");
    const animateMock = vi.fn();
    const startViewTransitionMock = vi.fn((cb: () => void) => {
      cb();
      return {
        ready: Promise.resolve(),
        finished: Promise.resolve(),
      };
    });

    Object.defineProperty(document, "startViewTransition", {
      value: startViewTransitionMock,
      configurable: true,
      writable: true,
    });
    Object.defineProperty(document.documentElement, "animate", {
      value: animateMock,
      configurable: true,
      writable: true,
    });
    Object.defineProperty(window, "matchMedia", {
      value: vi.fn().mockReturnValue({ matches: false }),
      configurable: true,
      writable: true,
    });

    useThemeStore
      .getState()
      .setPreference("dark", { origin: { x: 100, y: 40 }, animate: true });

    await Promise.resolve();
    await Promise.resolve();

    expect(startViewTransitionMock).toHaveBeenCalledTimes(1);
    expect(animateMock).toHaveBeenCalledWith(
      expect.objectContaining({
        clipPath: [
          "circle(0px at 100px 40px)",
          expect.stringMatching(/^circle\(\d+(\.\d+)?px at 100px 40px\)$/),
        ],
      }),
      expect.objectContaining({
        pseudoElement: "::view-transition-new(root)",
      }),
    );
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(document.documentElement.dataset.themeTransition).toBeUndefined();
  });

  it("skips View Transition animation when prefers-reduced-motion is enabled", () => {
    useThemeStore.getState().setPreference("light");
    const startViewTransitionMock = vi.fn();
    Object.defineProperty(document, "startViewTransition", {
      value: startViewTransitionMock,
      configurable: true,
      writable: true,
    });
    Object.defineProperty(document.documentElement, "animate", {
      value: vi.fn(),
      configurable: true,
      writable: true,
    });
    Object.defineProperty(window, "matchMedia", {
      value: vi.fn((query: string) => ({
        matches: query === "(prefers-reduced-motion: reduce)",
      })),
      configurable: true,
      writable: true,
    });

    useThemeStore
      .getState()
      .setPreference("dark", { origin: { x: 100, y: 40 }, animate: true });

    expect(startViewTransitionMock).not.toHaveBeenCalled();
    expect(document.documentElement.dataset.theme).toBe("dark");
  });
});
