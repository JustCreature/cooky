import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { Live } from "./live";

class FakeSource {
  onmessage: ((message: { data: string }) => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  close() {
    this.closed = true;
  }
  send(type: string) {
    this.onmessage?.({ data: JSON.stringify({ type }) });
  }
}

let sources: FakeSource[];
let live: Live;

beforeEach(() => {
  vi.useFakeTimers();
  sources = [];
  live = new Live({
    retryMs: 1000,
    open: () => {
      const source = new FakeSource();
      sources.push(source);
      return source as unknown as EventSource;
    },
  });
  live.connect();
});
afterEach(() => vi.useRealTimers());

test("goes offline on error, retries, and reports the reconnect so data is refetched", () => {
  const events: string[] = [];
  live.onEvent((type) => events.push(type));
  sources[0]?.send("connected");
  expect(live.connected).toBe(true);

  sources[0]?.onerror?.();
  expect(live.connected).toBe(false);
  vi.advanceTimersByTime(1000);
  sources[1]?.send("connected");

  expect(live.connected).toBe(true);
  expect(events).toEqual(["connected", "connected"]);
});

test("never keeps two connections, even when woken up during a retry", () => {
  sources[0]?.onerror?.();
  live.connect();
  vi.advanceTimersByTime(5000);
  expect(sources).toHaveLength(2);
  expect(sources.filter((source) => !source.closed)).toHaveLength(1);
});

test("close ends the connection and cancels a planned retry", () => {
  sources[0]?.send("connected");
  live.close();
  expect(sources[0]?.closed).toBe(true);
  expect(live.connected).toBe(false);

  live.connect();
  sources[1]?.onerror?.();
  live.close();
  vi.advanceTimersByTime(5000);
  expect(sources).toHaveLength(2);
});
