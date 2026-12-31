import { useCallback, useEffect, useRef, useState } from "react";

export interface UseCopyToClipboardResult {
  /** ID of the most recently copied item (clears after 2s). */
  lastCopiedId: string | null;
  /** Copy text to clipboard; resolves true on success, false on fallback/error. */
  copy: (text: string, id?: string) => Promise<boolean>;
}

/**
 * Shared clipboard hook (SSOT §11.3):
 * Morphs Copy -> Check for 2 seconds only after `navigator.clipboard.writeText()` resolves,
 * isolates state per row via `lastCopiedId`, and falls back to execCommand when clipboard API is unavailable.
 */
export function useCopyToClipboard(resetMs = 2000): UseCopyToClipboardResult {
  const [lastCopiedId, setLastCopiedId] = useState<string | null>(null);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
      }
    };
  }, []);

  const copy = useCallback(
    async (text: string, id = "default"): Promise<boolean> => {
      try {
        if (
          navigator.clipboard &&
          typeof navigator.clipboard.writeText === "function"
        ) {
          await navigator.clipboard.writeText(text);
        } else {
          const area = document.createElement("textarea");
          area.value = text;
          area.setAttribute("readonly", "");
          area.style.position = "fixed";
          area.style.opacity = "0";
          document.body.appendChild(area);
          area.select();
          const ok = document.execCommand("copy");
          document.body.removeChild(area);
          if (!ok) {
            return false;
          }
        }

        if (timerRef.current !== null) {
          window.clearTimeout(timerRef.current);
        }
        setLastCopiedId(id);
        timerRef.current = window.setTimeout(() => {
          setLastCopiedId((curr) => (curr === id ? null : curr));
        }, resetMs);
        return true;
      } catch {
        return false;
      }
    },
    [resetMs],
  );

  return { lastCopiedId, copy };
}
