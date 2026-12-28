import { expect, test } from "vitest";

import { almostOver, counted, duration, isOver, type KitchenTimer, tintOf } from "./timers";

const start = Date.parse("2026-12-28T18:00:00Z");
const at = (seconds: number) => new Date(start + seconds * 1000).toISOString();
const countdown: KitchenTimer = { id: 1, name: "Eggs", started_at: at(0), ends_at: at(120), seconds: 120 };
const stopwatch: KitchenTimer = { id: 2, name: "Dough", started_at: at(0), seconds: 0 };

test.each<[string, KitchenTimer, number, number, boolean]>([
  ["a countdown runs down", countdown, 30, 90, false],
  ["a countdown starts with its whole time, although the clock of the screen is behind", countdown, -0.9, 120, false],
  ["a countdown is over at zero", countdown, 120, 0, true],
  ["a countdown counts the overtime", countdown, 185, -65, true],
  ["a stopwatch counts up", stopwatch, 61.9, 61, false],
  ["a stopwatch does not start below zero", stopwatch, -0.9, 0, false],
  ["a stopped stopwatch keeps its time", { ...stopwatch, stopped_at: at(42) }, 500, 42, false],
  ["a paused countdown keeps its time", { ...countdown, ends_at: undefined, left_seconds: 42 }, 500, 42, false],
])("%s", (_name, timer, seconds, want, over) => {
  expect(counted(timer, start + seconds * 1000)).toBe(want);
  expect(isOver(timer, start + seconds * 1000)).toBe(over);
});

test("timers next to each other look different, and the ones that are over look alike", () => {
  const colors = [1, 2, 3, 4, 5].map((id) => tintOf({ ...countdown, id }, start));
  expect(new Set(colors).size).toBe(5);
  const late = [1, 2, 3].map((id) => tintOf({ ...countdown, id }, start + 121_000));
  expect(new Set(late).size).toBe(1);
  expect(colors).not.toContain(late[0]);
});

test("somebody hears about a timer that is almost over, until it is over", () => {
  const warned = { ...countdown, warn_seconds: 60 };
  const heard = [59, 60, 119.7, 120].map((seconds) => almostOver([warned, countdown, stopwatch], start + seconds * 1000).length);
  expect(heard).toEqual([0, 1, 1, 0]);
});

test.each([
  [60, "en", "1 minute"],
  [90, "en", "1 minute 30 seconds"],
  [120, "de", "2 Minuten"],
  [45, "ru", "45 секунд"],
])("%d seconds in %s are %s", (seconds, language, want) => {
  expect(duration(seconds, language)).toBe(want);
});
