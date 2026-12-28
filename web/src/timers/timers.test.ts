import { expect, test } from "vitest";

import { counted, isOver, type KitchenTimer, tintOf } from "./timers";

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
