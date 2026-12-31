import { flushSync } from "react-dom";
import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

export type ThemePreference = "light" | "dark" | "system";
export type ResolvedTheme = "light" | "dark";

export interface ThemeTransitionOrigin {
  x: number;
  y: number;
}

interface ThemeChangeOptions {
  /** Viewport coordinates from which the circular View Transition reveal expands. */
  origin?: ThemeTransitionOrigin;
  /** Enable View Transition reveal when supported and motion is permitted. */
  animate?: boolean;
}

export const THEME_STORAGE_KEY = "elearn-theme";
const LIGHT_THEME_COLOR = "#f7f6f2";
const DARK_THEME_COLOR = "#0a0a0a";
const THEME_REVEAL_DURATION_MS = 420;
const THEME_REVEAL_EASING = "cubic-bezier(0.22, 1, 0.36, 1)";

let cleanupFrameId: number | null = null;

interface ViewTransitionLike {
  ready: Promise<void>;
  finished: Promise<void>;
}

type DocumentWithViewTransition = Document & {
  startViewTransition?: (updateCallback: () => void) => ViewTransitionLike;
};

function isThemePreference(value: unknown): value is ThemePreference {
  return value === "light" || value === "dark" || value === "system";
}

function resolveTheme(preference: ThemePreference): ResolvedTheme {
  if (preference === "light" || preference === "dark") {
    return preference;
  }
  if (
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-color-scheme: dark)").matches
  ) {
    return "dark";
  }
  return "light";
}

function prefersReducedMotion(): boolean {
  if (
    typeof window === "undefined" ||
    typeof window.matchMedia !== "function"
  ) {
    return false;
  }
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function applyThemeAttributes(resolved: ResolvedTheme): void {
  if (typeof document === "undefined") {
    return;
  }
  const root = document.documentElement;
  root.dataset.theme = resolved;
  root.style.colorScheme = resolved;
  const themeColor = resolved === "dark" ? DARK_THEME_COLOR : LIGHT_THEME_COLOR;
  for (const metaTheme of document.querySelectorAll(
    'meta[name="theme-color"]',
  )) {
    metaTheme.setAttribute("content", themeColor);
  }
}

function applyThemeAtomically(
  preference: ThemePreference,
  options?: { disableTransitions?: boolean },
): ResolvedTheme {
  const resolved = resolveTheme(preference);
  if (typeof document !== "undefined") {
    const root = document.documentElement;
    const previous = root.dataset.theme;
    const shouldFreezeTransitions =
      options?.disableTransitions !== false &&
      previous !== undefined &&
      previous !== resolved;

    if (shouldFreezeTransitions) {
      if (
        cleanupFrameId !== null &&
        typeof window !== "undefined" &&
        typeof window.cancelAnimationFrame === "function"
      ) {
        window.cancelAnimationFrame(cleanupFrameId);
        cleanupFrameId = null;
      }
      root.classList.add("theme-switching");
    }

    applyThemeAttributes(resolved);

    if (shouldFreezeTransitions) {
      // Force a synchronous style flush so every component paints the new theme
      // in the same frame before transitions are re-enabled.
      if (typeof window !== "undefined") {
        void window.getComputedStyle(root).opacity;
      }
      if (
        typeof window !== "undefined" &&
        typeof window.requestAnimationFrame === "function"
      ) {
        cleanupFrameId = window.requestAnimationFrame(() => {
          cleanupFrameId = window.requestAnimationFrame(() => {
            root.classList.remove("theme-switching");
            cleanupFrameId = null;
          });
        });
      } else {
        root.classList.remove("theme-switching");
      }
    }
  }
  return resolved;
}

/**
 * Applies a theme change using the View Transitions API circular clip-path reveal
 * originating from the user's pointer/trigger coordinates, gracefully degrading to
 * an atomic single-frame swap when unsupported, when reduced motion is enabled, or
 * for high-frequency/non-pointer switches (Command Palette, cross-tab storage sync).
 */
function commitThemeChange(
  preference: ThemePreference,
  commitState: (resolved: ResolvedTheme) => void,
  options?: ThemeChangeOptions,
): void {
  const resolved = resolveTheme(preference);

  if (typeof document === "undefined" || typeof window === "undefined") {
    commitState(resolved);
    return;
  }

  const root = document.documentElement;
  const previous = root.dataset.theme;
  const themeActuallyChanges = previous !== undefined && previous !== resolved;
  const doc = document as DocumentWithViewTransition;

  const canAnimate =
    Boolean(options?.animate) &&
    themeActuallyChanges &&
    !prefersReducedMotion() &&
    typeof doc.startViewTransition === "function" &&
    typeof root.animate === "function";

  if (!canAnimate) {
    const applied = applyThemeAtomically(preference);
    commitState(applied);
    return;
  }

  const x = options?.origin?.x ?? window.innerWidth - 40;
  const y = options?.origin?.y ?? 28;
  const maxRadius = Math.hypot(
    Math.max(x, window.innerWidth - x),
    Math.max(y, window.innerHeight - y),
  );

  root.dataset.themeTransition = "true";

  try {
    const transition = doc.startViewTransition?.(() => {
      flushSync(() => {
        applyThemeAttributes(resolved);
        commitState(resolved);
      });
    });

    if (!transition) {
      root.removeAttribute("data-theme-transition");
      const applied = applyThemeAtomically(preference);
      commitState(applied);
      return;
    }

    void transition.ready
      .then(() => {
        root.animate(
          {
            clipPath: [
              `circle(0px at ${x}px ${y}px)`,
              `circle(${maxRadius}px at ${x}px ${y}px)`,
            ],
          },
          {
            duration: THEME_REVEAL_DURATION_MS,
            easing: THEME_REVEAL_EASING,
            pseudoElement: "::view-transition-new(root)",
          },
        );
      })
      .catch(() => {
        // Ignore abort errors when rapid consecutive toggles supersede a transition.
      });

    void transition.finished
      .catch(() => {
        // Ignore transition cancellation errors.
      })
      .finally(() => {
        root.removeAttribute("data-theme-transition");
      });
  } catch {
    root.removeAttribute("data-theme-transition");
    const applied = applyThemeAtomically(preference);
    commitState(applied);
  }
}

interface ThemeState {
  preference: ThemePreference;
  resolvedTheme: ResolvedTheme;
  setPreference: (
    preference: ThemePreference,
    options?: ThemeChangeOptions,
  ) => void;
  toggleTheme: (options?: ThemeChangeOptions) => void;
  syncSystemTheme: () => void;
  syncFromStorage: (raw: string | null) => void;
}

export const useThemeStore = create<ThemeState>()(
  persist(
    (set, get) => ({
      preference: "system",
      resolvedTheme: resolveTheme("system"),
      setPreference: (preference, options) => {
        commitThemeChange(
          preference,
          (resolved) => set({ preference, resolvedTheme: resolved }),
          options,
        );
      },
      toggleTheme: (options) => {
        const next: ThemePreference =
          get().resolvedTheme === "dark" ? "light" : "dark";
        commitThemeChange(
          next,
          (resolved) => set({ preference: next, resolvedTheme: resolved }),
          options,
        );
      },
      syncSystemTheme: () => {
        const resolved = applyThemeAtomically(get().preference);
        set({ resolvedTheme: resolved });
      },
      syncFromStorage: (raw) => {
        if (!raw) {
          return;
        }
        try {
          const parsed = JSON.parse(raw) as {
            state?: { preference?: unknown };
          };
          const next = parsed?.state?.preference;
          if (isThemePreference(next)) {
            const resolved = applyThemeAtomically(next);
            set({ preference: next, resolvedTheme: resolved });
          }
        } catch {
          // Ignore malformed storage values from external edits.
        }
      },
    }),
    {
      name: THEME_STORAGE_KEY,
      version: 1,
      storage: createJSONStorage(() => localStorage),
      partialize: (s) => ({
        preference: s.preference,
      }),
      onRehydrateStorage: () => (state) => {
        if (state) {
          state.syncSystemTheme();
        }
      },
    },
  ),
);
