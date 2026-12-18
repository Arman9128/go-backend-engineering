// Page arithmetic shared by the paginated lists. Pages are numbered from 1.
// Plain functions without "use client", so server pages can use them too.

// lastPage is the number of the last page; an empty list still has page 1.
export function lastPage(total: number, size: number): number {
  return Math.max(1, Math.ceil(total / size));
}

// pageOffset is the number of items before the page.
export function pageOffset(page: number, size: number): number {
  return (page - 1) * size;
}

// clampPage keeps a page number between 1 and the last page.
export function clampPage(page: number, last: number): number {
  return Math.min(Math.max(page, 1), last);
}

// parsePageParam reads the ?page= search parameter: a positive integer of
// at most six digits without leading zeros. Anything else, a repeated
// parameter included, is page 1.
export function parsePageParam(value: string | string[] | undefined): number {
  return typeof value === "string" && /^[1-9]\d{0,5}$/.test(value) ? Number(value) : 1;
}
