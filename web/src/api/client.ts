import createClient from "openapi-fetch";

import { place } from "../shell/tabs";
import type { components, paths } from "./schema";
import { live } from "./useLive";

export type Schemas = components["schemas"];

export const api = createClient<paths>({ baseUrl: window.location.origin });

// The journal of the server says where somebody has changed something.
api.use({ onRequest: ({ request }) => request.headers.set("X-Page", place()) });

interface Result<T> {
  data?: T;
  error?: unknown; // the API answers with an ErrorModel, but proxies and middleware send text or nothing
  response: Response;
}

/** Returns the data of an API call, or throws an Error with a readable message. */
export async function unwrap<T>(request: Promise<Result<T>>): Promise<T> {
  const { data, error, response } = await request;
  if (!response.ok) throw new Error(errorText(error) || `Something went wrong (HTTP ${response.status})`);
  return data as T;
}

function errorText(error: unknown): string | undefined {
  if (typeof error === "string") return error.trim();
  const { detail, title } = (error ?? {}) as Partial<Schemas["ErrorModel"]>;
  return detail ?? title;
}

/** Runs a change and refreshes everything that shows the topic, or topics, even while the live connection is down. */
export async function change<T>(topic: string, request: Promise<Result<T>>): Promise<T> {
  const data = await unwrap(request);
  topic.split(" ").forEach(live.notify);
  return data;
}
