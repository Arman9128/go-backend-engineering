import { describe, expect, it } from "vitest";
import { readError } from "./api-error";

function jsonResponse(body: unknown, status: number) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("readError", () => {
  it("returns the API's error message", async () => {
    const response = jsonResponse({ error: "Board not found" }, 404);
    await expect(readError(response, "Unable to load board")).resolves.toBe(
      "Board not found",
    );
  });

  it("falls back with the status when the body has no error", async () => {
    const response = jsonResponse({}, 500);
    await expect(readError(response, "Unable to load board")).resolves.toBe(
      "Unable to load board (HTTP 500)",
    );
  });

  it("falls back when the error is empty", async () => {
    const response = jsonResponse({ error: "" }, 400);
    await expect(readError(response, "Unable to save")).resolves.toBe(
      "Unable to save (HTTP 400)",
    );
  });

  it("falls back when the body is not JSON", async () => {
    const response = new Response("<html>Bad gateway</html>", {
      status: 503,
      headers: { "Content-Type": "text/html" },
    });
    await expect(readError(response, "Unable to save")).resolves.toBe(
      "Unable to save (HTTP 503)",
    );
  });

  it("falls back when the body is empty", async () => {
    const response = new Response(null, { status: 502 });
    await expect(readError(response, "Unable to save")).resolves.toBe(
      "Unable to save (HTTP 502)",
    );
  });
});
