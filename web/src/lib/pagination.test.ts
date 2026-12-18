import { describe, expect, it } from "vitest";
import { clampPage, lastPage, pageOffset, parsePageParam } from "./pagination";

describe("lastPage", () => {
  it("is 1 for an empty list", () => {
    expect(lastPage(0, 20)).toBe(1);
  });

  it("counts a partly filled page", () => {
    expect(lastPage(1, 20)).toBe(1);
    expect(lastPage(20, 20)).toBe(1);
    expect(lastPage(21, 20)).toBe(2);
    expect(lastPage(40, 20)).toBe(2);
    expect(lastPage(41, 20)).toBe(3);
  });
});

describe("pageOffset", () => {
  it("counts the items before the page", () => {
    expect(pageOffset(1, 20)).toBe(0);
    expect(pageOffset(2, 20)).toBe(20);
    expect(pageOffset(5, 12)).toBe(48);
  });
});

describe("clampPage", () => {
  it("keeps a page inside the range", () => {
    expect(clampPage(2, 3)).toBe(2);
    expect(clampPage(1, 3)).toBe(1);
    expect(clampPage(3, 3)).toBe(3);
  });

  it("moves a page below the range to the first page", () => {
    expect(clampPage(0, 3)).toBe(1);
    expect(clampPage(-4, 3)).toBe(1);
  });

  it("moves a page past the range to the last page", () => {
    expect(clampPage(4, 3)).toBe(3);
    expect(clampPage(99, 1)).toBe(1);
  });
});

describe("parsePageParam", () => {
  it("reads a positive integer of up to six digits", () => {
    expect(parsePageParam("1")).toBe(1);
    expect(parsePageParam("3")).toBe(3);
    expect(parsePageParam("999999")).toBe(999999);
  });

  it.each(["0", "abc", "1234567", "012", "", "-1", "1.5", " 2", "2 "])(
    "reads %j as page 1",
    (value) => {
      expect(parsePageParam(value)).toBe(1);
    },
  );

  it("reads a repeated parameter or a missing one as page 1", () => {
    expect(parsePageParam(["2", "3"])).toBe(1);
    expect(parsePageParam(["2"])).toBe(1);
    expect(parsePageParam([])).toBe(1);
    expect(parsePageParam(undefined)).toBe(1);
  });
});
