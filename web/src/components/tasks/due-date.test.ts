import { describe, expect, it } from "vitest";
import { dueState } from "./due-date";

// dueState compares "YYYY-MM-DD" strings, so fixed dates are enough and the
// tests do not depend on the clock or the time zone.
describe("dueState", () => {
  it("is overdue before today", () => {
    expect(dueState("2026-12-17", "2026-12-18")).toBe("overdue");
    expect(dueState("2025-12-31", "2026-01-01")).toBe("overdue");
  });

  it("is today on the day itself", () => {
    expect(dueState("2026-12-18", "2026-12-18")).toBe("today");
  });

  it("is upcoming after today", () => {
    expect(dueState("2026-12-19", "2026-12-18")).toBe("upcoming");
    expect(dueState("2027-01-01", "2026-12-31")).toBe("upcoming");
  });

  it("is upcoming while today is unknown (server render)", () => {
    expect(dueState("2000-01-01", null)).toBe("upcoming");
    expect(dueState("2999-12-31", null)).toBe("upcoming");
  });
});
