import createClient from "openapi-fetch";

import type { components, paths } from "./schema";
import { live } from "./useLive";

export type Schemas = components["schemas"];

export const api = createClient<paths>({ baseUrl: window.location.origin });

interface Result<T> {
  data?: T;
  error?: Schemas["ErrorModel"];
}

/** Returns the data of an API call, or throws an Error with a readable message. */
export async function unwrap<T>(request: Promise<Result<T>>): Promise<T> {
  const { data, error } = await request;
  if (error) throw new Error(error.detail ?? error.title ?? "Something went wrong");
  return data as T;
}

/** Runs a change and refreshes everything that shows the topic, even while the live connection is down. */
export async function change<T>(topic: string, request: Promise<Result<T>>): Promise<T> {
  const data = await unwrap(request);
  live.notify(topic);
  return data;
}
