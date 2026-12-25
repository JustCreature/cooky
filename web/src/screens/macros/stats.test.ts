import { expect, test } from "vitest";

import { addDays, addMonths, type DayTotal, monthWeeks, ratio, status, trend } from "./stats";

const day = (date: string, kcal: number, person: "me" | "wife" = "me"): DayTotal => ({ date, person, kcal, protein: 100, fat: 0, carbs: 0 });

test("dates move over month ends and daylight saving", () => {
  expect(addDays("2026-03-28", 2)).toBe("2026-03-30");
  expect(addDays("2027-01-01", -1)).toBe("2026-12-31");
  expect(addMonths("2026-12-25", 1)).toBe("2027-01-01");
});

test("months start on Monday", () => {
  const weeks = monthWeeks("2026-12-25"); // December 1st is a Tuesday
  expect(weeks).toHaveLength(5);
  expect(weeks[0]?.slice(0, 2)).toEqual([undefined, "2026-12-01"]);
  expect(weeks[4]?.slice(3)).toEqual(["2026-12-31", undefined, undefined, undefined]);
  expect(monthWeeks("2027-02-01")).toHaveLength(4); // exactly four weeks
});

test.each([
  [undefined, "none"],
  [1699, "under"],
  [1700, "good"],
  [2100, "good"],
  [2101, "over"],
] as const)("%s of 2000 kcal is %s", (kcal, expected) => {
  expect(status(kcal, 2000)).toBe(expected);
});

test("the ratio counts calories, not grams", () => {
  expect(ratio({ kcal: 0, carbs: 90, fat: 40, protein: 90 })).toEqual({ carbs: 33, fat: 33, protein: 34 });
  expect(ratio({ kcal: 0, carbs: 0, fat: 0, protein: 0 })).toEqual({ carbs: 0, fat: 0, protein: 0 });
});

test("the trend averages logged days only and keeps the people apart", () => {
  const totals = [day("2026-12-23", 1000), day("2026-12-25", 2000), day("2026-12-25", 9000, "wife")];
  const result = trend(totals, "me", 2000, "2026-12-25", 7);
  expect(result.days).toHaveLength(7);
  expect(result.days[5]).toEqual({ date: "2026-12-24", kcal: 0 });
  expect(result.averageKcal).toBe(1500);
});

test.each([
  ["counts today when it is on target", 2000, 3],
  ["does not break before today is finished", 400, 2],
  ["breaks when today is over the goal", 3000, 0],
])("the streak %s", (_name, kcal, streak) => {
  const totals = [day("2026-12-22", 5000), day("2026-12-23", 1900), day("2026-12-24", 2000), day("2026-12-25", kcal)];
  expect(trend(totals, "me", 2000, "2026-12-25", 7).streak).toBe(streak);
});
