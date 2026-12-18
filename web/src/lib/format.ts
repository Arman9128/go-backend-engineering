// Display formats for dates and times, all in one en-US style. Dates and
// times are shown in the browser's local time, except calendar days
// ("YYYY-MM-DD"), which are shown as the same day in every time zone.
// An empty or invalid value gives the fallback instead of throwing.

type DateInput = string | Date | null | undefined;

const dateFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  year: "numeric",
});

const dateTimeFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  year: "numeric",
  hour: "numeric",
  minute: "2-digit",
});

const timeFormat = new Intl.DateTimeFormat("en-US", {
  hour: "numeric",
  minute: "2-digit",
});

const timeWithSecondsFormat = new Intl.DateTimeFormat("en-US", {
  hour: "numeric",
  minute: "2-digit",
  second: "2-digit",
});

const dayFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  timeZone: "UTC",
});

const dayWithYearFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  year: "numeric",
  timeZone: "UTC",
});

const longDateFormat = new Intl.DateTimeFormat("en-US", {
  weekday: "long",
  month: "long",
  day: "numeric",
  year: "numeric",
});

// toDate returns the value as a valid Date, or null.
function toDate(value: DateInput): Date | null {
  if (value === null || value === undefined || value === "") return null;
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

/** formatDate gives the day of a moment, like "Dec 8, 2026". */
export function formatDate(value: DateInput, fallback = "—"): string {
  const date = toDate(value);
  return date ? dateFormat.format(date) : fallback;
}

/** formatDateTime gives a moment with its time, like "Dec 8, 2026, 2:05 PM". */
export function formatDateTime(value: DateInput, fallback = "—"): string {
  const date = toDate(value);
  return date ? dateTimeFormat.format(date) : fallback;
}

/** formatTime gives the time of a moment, like "2:05 PM" or "2:05:07 PM". */
export function formatTime(
  value: DateInput,
  { seconds = false, fallback = "—" }: { seconds?: boolean; fallback?: string } = {},
): string {
  const date = toDate(value);
  if (!date) return fallback;
  return (seconds ? timeWithSecondsFormat : timeFormat).format(date);
}

/**
 * formatDay gives a calendar day "YYYY-MM-DD", like "Dec 8" or, with the
 * year, "Dec 8, 2026". The day is the same in every time zone.
 */
export function formatDay(
  day: string,
  { withYear = false, fallback = "—" }: { withYear?: boolean; fallback?: string } = {},
): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (!match) return fallback;
  const [year, month, date] = match.slice(1).map(Number);
  const value = new Date(Date.UTC(year, month - 1, date));
  // Reject days that do not exist, such as "2026-02-30".
  if (
    value.getUTCFullYear() !== year ||
    value.getUTCMonth() !== month - 1 ||
    value.getUTCDate() !== date
  ) {
    return fallback;
  }
  return (withYear ? dayWithYearFormat : dayFormat).format(value);
}

/** formatLongDate gives a moment's day in full, like "Tuesday, December 8, 2026". */
export function formatLongDate(value: DateInput, fallback = "—"): string {
  const date = toDate(value);
  return date ? longDateFormat.format(date) : fallback;
}
