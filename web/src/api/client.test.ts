import createClient from "openapi-fetch";
import { expect, test, vi } from "vitest";

import type { paths } from "./schema";

vi.hoisted(() => vi.stubGlobal("window", { location: { origin: "http://kitchen" } }));
const { unwrap } = await import("./client");

/** Runs the answer through the real openapi-fetch. */
function answer(status: number, body: string | null, headers: Record<string, string> = {}) {
  const api = createClient<paths>({
    baseUrl: "http://kitchen",
    fetch: () => Promise.resolve(new Response(body, { status, headers })),
  });
  return unwrap(api.GET("/api/home"));
}

test.each([
  ["empty answer of a proxy", 502, "", { "Content-Length": "0" }, "Something went wrong (HTTP 502)"],
  ["empty answer without a length", 502, "", {}, "Something went wrong (HTTP 502)"],
  ["plain text", 403, "cross-origin request detected\n", {}, "cross-origin request detected"],
  ["problem+json", 422, '{"title":"Unprocessable Entity","detail":"invalid: title is empty"}', {}, "invalid: title is empty"],
  ["problem+json without a detail", 404, '{"title":"Not Found"}', {}, "Not Found"],
])("%s becomes a readable error", async (_name, status, body, headers, message) => {
  await expect(answer(status, body, headers)).rejects.toThrow(new Error(message));
});

test("returns the data, or nothing for an empty success", async () => {
  await expect(answer(200, '{"events":[],"tasks":[]}')).resolves.toEqual({ events: [], tasks: [] });
  await expect(answer(204, null)).resolves.toBeUndefined();
});
