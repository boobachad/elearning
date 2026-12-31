import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

export const DEFAULT_FILE_PREVIEW_WIDTH = 560;
export const MIN_FILE_PREVIEW_WIDTH = 320;
export const MAX_FILE_PREVIEW_WIDTH = 860;

export function clampFilePreviewWidth(width: number): number {
  const maxAllowed =
    typeof window !== "undefined"
      ? Math.min(Math.round(window.innerWidth * 0.62), MAX_FILE_PREVIEW_WIDTH)
      : MAX_FILE_PREVIEW_WIDTH;
  return Math.max(
    MIN_FILE_PREVIEW_WIDTH,
    Math.min(Math.round(width), Math.max(MIN_FILE_PREVIEW_WIDTH, maxAllowed)),
  );
}

interface UiState {
  commandPaletteOpen: boolean;
  sidebarCollapsed: boolean;
  sidebarPreviewAutoCollapsed: boolean;
  filePreviewDocked: boolean;
  filePreviewWidth: number;
  setCommandPaletteOpen: (open: boolean) => void;
  toggleCommandPalette: () => void;
  toggleSidebar: () => void;
  setSidebarPreviewAutoCollapsed: (collapsed: boolean) => void;
  setFilePreviewDocked: (docked: boolean) => void;
  setFilePreviewWidth: (width: number) => void;
}

export const useUiStore = create<UiState>()(
  persist(
    (set) => ({
      commandPaletteOpen: false,
      sidebarCollapsed: false,
      sidebarPreviewAutoCollapsed: false,
      filePreviewDocked: false,
      filePreviewWidth: DEFAULT_FILE_PREVIEW_WIDTH,
      setCommandPaletteOpen: (open) => set({ commandPaletteOpen: open }),
      toggleCommandPalette: () =>
        set((state) => ({ commandPaletteOpen: !state.commandPaletteOpen })),
      toggleSidebar: () =>
        set((state) => ({
          sidebarCollapsed: !state.sidebarCollapsed,
          sidebarPreviewAutoCollapsed: false,
        })),
      setFilePreviewDocked: (docked) => set({ filePreviewDocked: docked }),
      setFilePreviewWidth: (width) =>
        set({ filePreviewWidth: clampFilePreviewWidth(width) }),
      setSidebarPreviewAutoCollapsed: (collapsed) =>
        set((state) => {
          if (collapsed) {
            if (state.sidebarCollapsed) {
              return state;
            }
            return {
              sidebarCollapsed: true,
              sidebarPreviewAutoCollapsed: true,
            };
          }
          if (!state.sidebarPreviewAutoCollapsed) {
            return state;
          }
          return {
            sidebarCollapsed: false,
            sidebarPreviewAutoCollapsed: false,
          };
        }),
    }),
    {
      name: "elearn-ui-prefs",
      version: 2,
      storage: createJSONStorage(() => localStorage),
      partialize: (s) => ({
        sidebarCollapsed: s.sidebarCollapsed,
        filePreviewWidth: s.filePreviewWidth,
      }),
    },
  ),
);
