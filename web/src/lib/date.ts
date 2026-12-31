function pad2(n: number): string {
  return String(n).padStart(2, "0");
}

/** Resolves browser IANA timezone, falling back to "UTC" if missing, "Local", or invalid. */
export function resolveBrowserTimeZone(): string {
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (!tz || tz === "Local") {
      return "UTC";
    }
    new Intl.DateTimeFormat("en-US", { timeZone: tz });
    return tz;
  } catch {
    return "UTC";
  }
}

function getLocalPartsInTz(
  date: Date,
  tz: string,
): {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
} {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: tz,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  }).formatToParts(date);
  const read = (type: Intl.DateTimeFormatPartTypes): number =>
    Number(parts.find((p) => p.type === type)?.value ?? "0");
  return {
    year: read("year"),
    month: read("month"),
    day: read("day"),
    hour: read("hour") % 24,
    minute: read("minute"),
    second: read("second"),
  };
}

/** Formats a Date as YYYY-MM-DD in the given IANA timezone. */
export function formatDateInTz(date: Date, tz: string): string {
  const p = getLocalPartsInTz(date, tz);
  return `${p.year}-${pad2(p.month)}-${pad2(p.day)}`;
}

export function parseIsoDateParts(dateStr: string): [number, number, number] {
  const parts = dateStr.split("-").map(Number);
  const y = parts[0];
  const m = parts[1];
  const d = parts[2];
  if (
    parts.length !== 3 ||
    y === undefined ||
    m === undefined ||
    d === undefined ||
    !Number.isFinite(y) ||
    !Number.isFinite(m) ||
    !Number.isFinite(d)
  ) {
    throw new RangeError(`Invalid YYYY-MM-DD date string: ${dateStr}`);
  }
  return [y, m, d];
}

/** Shifts a YYYY-MM-DD calendar date by deltaDays without local-clock drift. */
export function addDaysToDateStr(dateStr: string, deltaDays: number): string {
  const [y, m, d] = parseIsoDateParts(dateStr);
  const utc = new Date(Date.UTC(y, m - 1, d + deltaDays));
  return `${utc.getUTCFullYear()}-${pad2(utc.getUTCMonth() + 1)}-${pad2(utc.getUTCDate())}`;
}

/** Returns 0 (Sun)..6 (Sat) for a YYYY-MM-DD calendar date. */
export function getDayOfWeek(dateStr: string): number {
  const [y, m, d] = parseIsoDateParts(dateStr);
  return new Date(Date.UTC(y, m - 1, d)).getUTCDay();
}

/** Converts YYYY-MM-DD 00:00:00 in the given IANA timezone to an ISO-8601 UTC timestamp. */
export function startOfDayIsoInTz(dateStr: string, tz: string): string {
  const [y, m, d] = parseIsoDateParts(dateStr);
  const targetLocalMs = Date.UTC(y, m - 1, d, 0, 0, 0);
  const offsetAt = (utcMs: number) => {
    const p = getLocalPartsInTz(new Date(utcMs), tz);
    return (
      Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - utcMs
    );
  };
  const firstPass = targetLocalMs - offsetAt(targetLocalMs);
  const secondPass = targetLocalMs - offsetAt(firstPass);
  return new Date(secondPass).toISOString();
}

/** Converts an inclusive YYYY-MM-DD local date into an exclusive upper-bound UTC ISO timestamp (next day 00:00:00 local). */
export function exclusiveEndOfDayIsoInTz(dateStr: string, tz: string): string {
  return startOfDayIsoInTz(addDaysToDateStr(dateStr, 1), tz);
}

/** Computes the default 30-day lookback `from` ISO timestamp in the browser's IANA timezone. */
export function getLast30DaysFromIso(tz: string): string {
  const today = formatDateInTz(new Date(), tz);
  return startOfDayIsoInTz(addDaysToDateStr(today, -30), tz);
}

/** Returns current local date-time formatted for `<input type="datetime-local">` (`YYYY-MM-DDTHH:mm`). */
export function nowDateTimeLocal(): string {
  const now = new Date();
  const offsetMs = now.getTimezoneOffset() * 60_000;
  return new Date(now.getTime() - offsetMs).toISOString().slice(0, 16);
}

/** Converts a local datetime input string to an ISO-8601 UTC timestamp. */
export function toIsoDateTime(value: string): string {
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) {
    return value;
  }
  return parsed.toISOString();
}

/** Converts a raw date or datetime string to an ISO-8601 UTC timestamp, returning undefined when blank. */
export function toIsoTimestamp(raw: string): string | undefined {
  const trimmed = raw.trim();
  if (!trimmed) {
    return undefined;
  }
  if (/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) {
    return `${trimmed}T00:00:00Z`;
  }
  const parsed = new Date(trimmed);
  if (Number.isNaN(parsed.getTime())) {
    return trimmed;
  }
  return parsed.toISOString();
}

const timestampFormatter = new Intl.DateTimeFormat(undefined, {
  year: "numeric",
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});

/** Formats an ISO date/timestamp string as YYYY-MM-DD in local timezone (pure YYYY-MM-DD preserved verbatim). */
export function formatIsoDate(iso: string | null | undefined): string {
  if (!iso) {
    return "—";
  }
  if (/^\d{4}-\d{2}-\d{2}$/.test(iso)) {
    return iso;
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso.slice(0, 10);
  }
  const yyyy = date.getFullYear();
  const mm = String(date.getMonth() + 1).padStart(2, "0");
  const dd = String(date.getDate()).padStart(2, "0");
  return `${yyyy}-${mm}-${dd}`;
}

/** Formats an ISO timestamp in the user's local timezone (e.g., "Dec 20, 2026, 07:45 AM"). */
export function formatTimestamp(iso: string | null | undefined): string {
  if (!iso) {
    return "—";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return timestampFormatter.format(date);
}
