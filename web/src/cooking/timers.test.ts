import { expect, test } from "vitest";

import { canShorten, elapsed, formatSeconds, type Session, type Timer, timerAlert } from "./timers";

const now = Date.parse("2026-12-25T18:00:00Z");

function session(...secondsLeft: number[]): Session {
  const timers = secondsLeft.map<Timer>((left, index) => ({
    id: index + 1,
    step_num: index + 1,
    label: `Step ${index + 1}`,
    est_sec: 600,
    adjust_sec: 0,
    status: "running",
    ends_at: new Date(now + left * 1000).toISOString(),
  }));
  return { id: 1, recipe_id: 1, recipe_title: "Ramen", status: "active", started_at: "", timers, used: [] };
}

test.each([
  [0, "00:00"],
  [95, "01:35"],
  [3700, "1:01:40"],
  [-5, "+00:05"],
])("formats %i seconds as %s", (seconds, text) => {
  expect(formatSeconds(seconds)).toBe(text);
});

test.each([
  ["nothing is running", [], undefined],
  ["there is plenty of time", [500], undefined],
  ["two minutes are left", [120], "Step 1: 2m left"],
  ["the last minute starts", [60], "Step 1: 1m left"],
  ["another timer is more urgent", [90, 30], "Step 2: 1m left"],
  ["a timer ended", [0, 30], "Step 1: time is up"],
])("alert when %s", (_name, left, text) => {
  expect(timerAlert(session(...left), now)).toBe(text);
});

test("elapsed time does not start below zero", () => {
  const started = { ...session(), started_at: new Date(now).toISOString() };
  expect(elapsed(started, now + 5000)).toBe(5);
  expect(elapsed(started, now - 1500)).toBe(0);
});

test.each<[Timer["status"], number, number, boolean]>([
  ["idle", 180, 0, true],
  ["idle", 180, -120, false],
  ["idle", 45, 0, false],
  ["idle", 60, 60, true],
  ["running", 60, 0, true],
  ["done", 60, 0, true],
])("a timer that is %s with %i seconds and %i adjusted can be shortened: %s", (status, est_sec, adjust_sec, expected) => {
  expect(canShorten({ id: 1, step_num: 1, label: "Step", status, est_sec, adjust_sec })).toBe(expected);
});
