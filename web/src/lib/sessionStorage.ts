const ELEARN_SESSION_PREFIX = "elearn:";
const LEGACY_SESSION_PREFIXES = ["newelearn_block_draft:"];

/** Builds a person-scoped sessionStorage key so drafts and staged IDs never leak across accounts. */
export function scopedSessionKey(
  personId: string | null | undefined,
  suffix: string,
): string {
  const scope =
    personId && personId.trim().length > 0 ? personId.trim() : "anon";
  return `${ELEARN_SESSION_PREFIX}${scope}:${suffix}`;
}

/** Removes all user-scoped elearning entries from sessionStorage on logout, user change, or 401 expiry. */
export function clearElearnSessionStorage(): void {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return;
  }
  try {
    const keysToRemove: string[] = [];
    for (let i = 0; i < window.sessionStorage.length; i += 1) {
      const key = window.sessionStorage.key(i);
      if (!key) {
        continue;
      }
      if (
        key.startsWith(ELEARN_SESSION_PREFIX) ||
        LEGACY_SESSION_PREFIXES.some((prefix) => key.startsWith(prefix))
      ) {
        keysToRemove.push(key);
      }
    }
    for (const key of keysToRemove) {
      window.sessionStorage.removeItem(key);
    }
  } catch {
    // Ignore storage access errors in restricted frames.
  }
}
