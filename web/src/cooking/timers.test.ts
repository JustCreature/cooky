import { expect, test } from "vitest";

import { formatSeconds, type Session, type Timer, timerAlert } from "./timers";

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
  return { id: 1, recipe_id: 1, recipe_title: "Ramen", status: "active", started_at: "", timers };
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
