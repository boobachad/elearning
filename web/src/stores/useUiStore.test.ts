import { beforeEach, describe, expect, it, vi } from "vitest";
import { useUiStore } from "./useUiStore";

describe("useUiStore", () => {
  beforeEach(() => {
    localStorage.clear();
    useUiStore.setState({ commandPaletteOpen: false, sidebarCollapsed: false });
  });

  it("persists sidebarCollapsed across a fresh module reload while keeping commandPaletteOpen ephemeral", async () => {
    useUiStore.getState().toggleCommandPalette();
    useUiStore.getState().toggleSidebar();

    // Simulate a fresh page load by resetting the module cache so Zustand rehydrates from storage.
    vi.resetModules();
    const { useUiStore: reloadedStore } = await import("./useUiStore");

    expect(reloadedStore.getState().sidebarCollapsed).toBe(true);
    expect(reloadedStore.getState().commandPaletteOpen).toBe(false);
  });
});
