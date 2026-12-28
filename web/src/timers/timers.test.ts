import { expect, test } from "vitest";

import { counted, dueWarnings, duration, isOver, type KitchenTimer, tintOf, type Warning, warningOfTimer } from "./timers";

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

// Every moment is when the screen looks at the timer, and when the timer ends by then: undefined in a pause.
test.each<[string, number, [now: number, ends?: number][], number[]]>([
  ["once, when a minute is left", 60, [[0, 120], [59, 120], [60, 120], [61, 120], [119, 120]], [60]],
  ["although the clock of the screen goes back a bit", 60, [[0, 120], [60, 120], [59.9, 120], [60.9, 120]], [60]],
  ["although the screen has slept", 60, [[0, 120], [80, 120]], [80]],
  ["not when it is over by then", 60, [[0, 120], [121, 120]], []],
  ["not again after a pause", 60, [[0, 120], [60, 120], [61], [300, 359], [301, 359]], [60]],
  ["not again after a pause at that moment, with a clock that is behind", 60, [[0, 120], [60, 120], [60.2], [299.1, 360], [300.1, 360]], [60]],
  ["after a pause before that", 60, [[0, 120], [30], [300, 390], [329, 390], [330, 390]], [330]],
  ["not with so little time that it is too late", 60, [[0, 120], [30, 120], [31, 60], [32, 60]], []],
  ["again with more time", 60, [[0, 120], [60, 120], [70, 180], [120, 180]], [60, 120]],
  ["not when it was never longer than that", 200, [[0, 120], [1, 120], [2, 120]], []],
  ["not without a wish", 0, [[0, 120], [60, 120], [119, 120]], []],
])("somebody hears that a timer is almost over: %s", (_name, left, moments, want) => {
  let waiting: Warning[] = [];
  const heard = moments.filter(([now, ends]) => {
    const { due, later } = dueWarnings(warningOfTimer({ ...countdown, ends_at: ends === undefined ? undefined : at(ends), left_seconds: ends === undefined ? 1 : undefined, warn_seconds: left }), waiting, start + now * 1000);
    waiting = later;
    return due.length > 0;
  });
  expect(heard.map(([now]) => now)).toEqual(want);
});

test("somebody hears about a stopwatch when it has got so far, and not again after a pause", () => {
  const warned = { ...stopwatch, warn_seconds: 60 };
  const later = { ...warned, started_at: at(240) }; // 60 s were counted at 60, and it goes on at 300
  let waiting: Warning[] = [];
  const heard = [[0, warned], [59, warned], [60, warned], [61, { ...warned, stopped_at: at(60) }], [299.1, later], [300.1, later], [600, later]] as const;
  expect(
    heard.map(([seconds, timer]) => {
      const { due, later } = dueWarnings(warningOfTimer(timer), waiting, start + seconds * 1000);
      waiting = later;
      return due.length;
    }),
  ).toEqual([0, 0, 1, 0, 0, 0, 0]);
});

test.each([
  [60, "en", "1 minute"],
  [90, "en", "1 minute 30 seconds"],
  [120, "de", "2 Minuten"],
  [45, "ru", "45 секунд"],
])("%d seconds in %s are %s", (seconds, language, want) => {
  expect(duration(seconds, language)).toBe(want);
});
