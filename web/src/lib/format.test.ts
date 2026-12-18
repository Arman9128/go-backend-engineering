import { describe, expect, it } from "vitest";
import { formatDate, formatDateTime, formatDay, formatLongDate, formatTime } from "./format";

// Newer ICU versions put a narrow no-break space before AM/PM; compare with
// plain spaces so the tests do not depend on the ICU version.
function plain(text: string): string {
  return text.replace(/\s/g, " ");
}

// Local-time inputs are built from components, so the expected output is the
// same in every time zone.
const afternoon = new Date(2026, 11, 8, 14, 5, 7);
const morning = new Date(2026, 0, 3, 9, 30, 0);
const midnight = new Date(2026, 11, 8, 0, 5, 0);

describe("formatDate", () => {
  it("shows the short month, unpadded day and year", () => {
    expect(formatDate(afternoon)).toBe("Dec 8, 2026");
    expect(formatDate(morning)).toBe("Jan 3, 2026");
    expect(formatDate(new Date(2026, 9, 25))).toBe("Oct 25, 2026");
  });

  it("accepts a string", () => {
    expect(formatDate(afternoon.toISOString())).toBe("Dec 8, 2026");
  });

  it("gives the fallback for empty or invalid input", () => {
    expect(formatDate("")).toBe("—");
    expect(formatDate(null)).toBe("—");
    expect(formatDate(undefined)).toBe("—");
    expect(formatDate("not a date")).toBe("—");
    expect(formatDate(new Date(Number.NaN))).toBe("—");
    expect(formatDate("not a date", "Recently updated")).toBe("Recently updated");
    expect(formatDate("", "Recently created")).toBe("Recently created");
  });
});

describe("formatDateTime", () => {
  it("shows the date with the year and a 12-hour time", () => {
    expect(plain(formatDateTime(afternoon))).toBe("Dec 8, 2026, 2:05 PM");
    expect(plain(formatDateTime(morning))).toBe("Jan 3, 2026, 9:30 AM");
    expect(plain(formatDateTime(midnight))).toBe("Dec 8, 2026, 12:05 AM");
  });

  it("accepts a string", () => {
    expect(plain(formatDateTime(afternoon.toISOString()))).toBe("Dec 8, 2026, 2:05 PM");
  });

  it("gives the fallback for empty or invalid input", () => {
    expect(formatDateTime(null)).toBe("—");
    expect(formatDateTime(undefined)).toBe("—");
    expect(formatDateTime("")).toBe("—");
    expect(formatDateTime("2026-13-45T99:00:00")).toBe("—");
    expect(formatDateTime("garbage", "n/a")).toBe("n/a");
  });
});

describe("formatTime", () => {
  it("shows the hour unpadded with AM or PM", () => {
    expect(plain(formatTime(afternoon))).toBe("2:05 PM");
    expect(plain(formatTime(morning))).toBe("9:30 AM");
    expect(plain(formatTime(new Date(2026, 11, 8, 14, 0)))).toBe("2:00 PM");
  });

  it("shows seconds when asked", () => {
    expect(plain(formatTime(afternoon, { seconds: true }))).toBe("2:05:07 PM");
    expect(plain(formatTime(morning, { seconds: true }))).toBe("9:30:00 AM");
  });

  it("gives the fallback for empty or invalid input", () => {
    expect(formatTime(null)).toBe("—");
    expect(formatTime("")).toBe("—");
    expect(formatTime("never", { seconds: true })).toBe("—");
    expect(formatTime("never", { fallback: "unknown" })).toBe("unknown");
  });
});

describe("formatDay", () => {
  it("shows the day without the year by default", () => {
    expect(formatDay("2026-12-08")).toBe("Dec 8");
    expect(formatDay("2026-01-01")).toBe("Jan 1");
  });

  it("shows the year when asked", () => {
    expect(formatDay("2026-12-08", { withYear: true })).toBe("Dec 8, 2026");
    expect(formatDay("2025-12-31", { withYear: true })).toBe("Dec 31, 2025");
  });

  it("keeps the calendar day at the edges of the day and year", () => {
    // Reading these as local midnight would shift them by a day, but only when
    // the test machine is not on UTC; on a UTC machine these cases cannot tell.
    expect(formatDay("2026-01-01", { withYear: true })).toBe("Jan 1, 2026");
    expect(formatDay("2026-12-31", { withYear: true })).toBe("Dec 31, 2026");
    expect(formatDay("2028-02-29", { withYear: true })).toBe("Feb 29, 2028");
  });

  it("gives the fallback for invalid days", () => {
    expect(formatDay("")).toBe("—");
    expect(formatDay("2026-12-8")).toBe("—");
    expect(formatDay("2026-02-30")).toBe("—");
    expect(formatDay("2026-13-01")).toBe("—");
    expect(formatDay("2026-12-08T00:00:00Z")).toBe("—");
    expect(formatDay("nope", { withYear: true, fallback: "None" })).toBe("None");
  });
});

describe("formatLongDate", () => {
  it("shows the weekday, full month, day and year", () => {
    expect(formatLongDate(afternoon)).toBe("Tuesday, December 8, 2026");
    expect(formatLongDate(morning)).toBe("Saturday, January 3, 2026");
  });

  it("gives the fallback for empty or invalid input", () => {
    expect(formatLongDate(null)).toBe("—");
    expect(formatLongDate("invalid")).toBe("—");
    expect(formatLongDate("invalid", "")).toBe("");
  });
});
