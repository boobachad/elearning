import { create } from "zustand";

interface BreadcrumbState {
  labels: Record<string, string>;
  setLabel: (segment: string, label: string) => void;
  clearLabel: (segment: string) => void;
}

export const useBreadcrumbStore = create<BreadcrumbState>((set) => ({
  labels: {},
  setLabel: (segment, label) => {
    const trimmed = label.trim();
    if (!segment || !trimmed) {
      return;
    }
    set((state) => {
      if (state.labels[segment] === trimmed) {
        return state;
      }
      return {
        labels: {
          ...state.labels,
          [segment]: trimmed,
        },
      };
    });
  },
  clearLabel: (segment) => {
    if (!segment) {
      return;
    }
    set((state) => {
      if (!(segment in state.labels)) {
        return state;
      }
      const next = { ...state.labels };
      delete next[segment];
      return { labels: next };
    });
  },
}));
