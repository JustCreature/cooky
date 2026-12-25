import { expect, test } from "vitest";

import { mealOf } from "./meal";

const at = (day: number, hour: number, minute = 0) => new Date(2026, 11, day, hour, minute); // local time

test.each([
  ["breakfast", at(24, 8), at(24, 8, 30), "2026-12-24", "breakfast"],
  ["lunch", at(24, 10, 30), at(24, 11), "2026-12-24", "lunch"],
  ["dinner", at(24, 15), at(24, 16), "2026-12-24", "dinner"],
  ["ready just before midnight", at(24, 23), at(24, 23, 59), "2026-12-24", "dinner"],
  ["ready after midnight", at(24, 23, 30), at(25, 0, 5), "2026-12-24", "dinner"],
  ["ready late at night", at(24, 22), at(25, 4, 59), "2026-12-24", "dinner"],
  ["cooked at night", at(25, 0, 30), at(25, 1), "2026-12-25", "snack"],
  ["in the oven overnight", at(24, 22), at(25, 5), "2026-12-25", "breakfast"],
] as const)("%s", (_name, startedAt, now, date, meal) => {
  expect(mealOf(startedAt, now)).toEqual({ date, meal });
});
