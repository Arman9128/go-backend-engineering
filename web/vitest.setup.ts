import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

// Without Vitest globals Testing Library does not register its own cleanup.
afterEach(() => {
  cleanup();
});

// jsdom does not implement scrollIntoView; Select calls it for the active
// option.
if (!Element.prototype.scrollIntoView) {
  Element.prototype.scrollIntoView = function scrollIntoView() {};
}
