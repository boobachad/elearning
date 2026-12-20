import { useCallback, useEffect, useState } from "react";
import { scopedSessionKey } from "@/lib/sessionStorage";

export const MAX_TEXT_BLOCK_LENGTH = 32768;

function countCharacters(value: string): number {
  return Array.from(value).length;
}

export function getDraftKey(
  personId: string | null,
  sessionSlug: string,
  blockId: string,
): string {
  return scopedSessionKey(personId, `block_draft:${sessionSlug}:${blockId}`);
}

function readLocalDraft(key: string): string | null {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return null;
  }
  try {
    return window.sessionStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeLocalDraft(key: string, value: string): void {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return;
  }
  try {
    window.sessionStorage.setItem(key, value);
  } catch {
    // Ignore storage access failures in restricted browser/test contexts.
  }
}

export function clearLocalDraft(key: string): void {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return;
  }
  try {
    window.sessionStorage.removeItem(key);
  } catch {
    // Ignore storage access failures in restricted browser/test contexts.
  }
}

function getDraftValidationError(draft: string): string | null {
  if (draft.trim().length === 0) {
    return "Text block content cannot be empty.";
  }
  if (countCharacters(draft) > MAX_TEXT_BLOCK_LENGTH) {
    return "Text block exceeds 32,768 characters.";
  }
  return null;
}

/** Manages local sessionStorage-backed Markdown draft state and validation for a text block editor. */
export function useBlockDraft(
  personId: string | null,
  sessionSlug: string,
  draftSlot: string | null,
) {
  const [content, setContentState] = useState("");
  const [touched, setTouched] = useState(false);

  const storageKey = draftSlot
    ? getDraftKey(personId, sessionSlug, draftSlot)
    : null;

  const setContent = useCallback(
    (nextValue: string) => {
      setContentState(nextValue);
      setTouched(true);
      if (storageKey) {
        writeLocalDraft(storageKey, nextValue);
      }
    },
    [storageKey],
  );

  const initialize = useCallback(
    (slot: string, fallbackValue: string) => {
      const key = getDraftKey(personId, sessionSlug, slot);
      const saved = readLocalDraft(key);
      setContentState(saved ?? fallbackValue);
      setTouched(false);
    },
    [personId, sessionSlug],
  );

  const clear = useCallback(
    (explicitSlot?: string) => {
      const slotToClear = explicitSlot ?? draftSlot;
      if (slotToClear) {
        clearLocalDraft(getDraftKey(personId, sessionSlug, slotToClear));
      }
      setContentState("");
      setTouched(false);
    },
    [draftSlot, personId, sessionSlug],
  );

  useEffect(() => {
    if (!draftSlot) {
      setTouched(false);
    }
  }, [draftSlot]);

  return {
    content,
    touched,
    charCount: countCharacters(content),
    validationError: getDraftValidationError(content),
    setContent,
    setTouched,
    initialize,
    clear,
  };
}
