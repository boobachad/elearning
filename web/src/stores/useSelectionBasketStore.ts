import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import type { AcademicGroup } from "@/api/client";

interface SelectionBasketState {
  ownerPersonId: string | null;
  groupsById: Record<string, AcademicGroup>;
  setOwner: (personId: string | null) => void;
  toggleGroup: (group: AcademicGroup) => void;
  addGroups: (groups: AcademicGroup[]) => void;
  removeGroup: (groupId: string) => void;
  syncResolved: (groups: AcademicGroup[]) => void;
  clear: () => void;
}

export const useSelectionBasketStore = create<SelectionBasketState>()(
  persist(
    (set) => ({
      ownerPersonId: null,
      groupsById: {},
      setOwner: (personId) =>
        set((state) =>
          state.ownerPersonId === personId
            ? state
            : { ownerPersonId: personId, groupsById: {} },
        ),
      toggleGroup: (group) =>
        set((state) => {
          const next = { ...state.groupsById };
          if (next[group.id]) {
            delete next[group.id];
          } else {
            next[group.id] = group;
          }
          return { groupsById: next };
        }),
      addGroups: (groups) =>
        set((state) => {
          const next = { ...state.groupsById };
          for (const g of groups) {
            next[g.id] = g;
          }
          return { groupsById: next };
        }),
      removeGroup: (groupId) =>
        set((state) => {
          const next = { ...state.groupsById };
          delete next[groupId];
          return { groupsById: next };
        }),
      syncResolved: (groups) =>
        set(() => {
          const next: Record<string, AcademicGroup> = {};
          for (const g of groups) {
            next[g.id] = g;
          }
          return { groupsById: next };
        }),
      clear: () => set({ groupsById: {} }),
    }),
    {
      name: "elearn-selection-basket",
      version: 1,
      storage: createJSONStorage(() => sessionStorage),
      partialize: (s) => ({
        ownerPersonId: s.ownerPersonId,
        groupsById: s.groupsById,
      }),
    },
  ),
);
