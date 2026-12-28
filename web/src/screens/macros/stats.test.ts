import { expect, test } from "vitest";

import { addDays, addMonths, type DayTotal, fiberOf, monthPeriod, monthWeeks, ratio, status, trend, trendPeriod } from "./stats";

const day = (date: string, kcal: number, person: "person1" | "person2" = "person1"): DayTotal => ({ date, person, kcal, protein: 100, fat: 0, carbs: 0, fiber: 0, source: "manual", confidence: 100 });

test("dates move over month ends and daylight saving", () => {
  expect(addDays("2026-03-28", 2)).toBe("2026-03-30");
  expect(addDays("2027-01-01", -1)).toBe("2026-12-31");
  expect(addMonths("2026-12-25", 1)).toBe("2027-01-01");
});

test("the calendar loads its month and the trend a year, which is the most that the server gives", () => {
  expect(monthPeriod("2026-02-01")).toEqual({ from: "2026-02-01", to: "2026-02-28" });
  expect(trendPeriod("2026-12-25")).toEqual({ from: "2026-01-01", to: "2026-12-31" });
  const { from, to } = trendPeriod("2028-02-10"); // with a leap day
  expect(addDays(from, 366 - 1)).toBe(to);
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
  expect(ratio({ carbs: 90, fat: 40, protein: 90 })).toEqual({ carbs: 33, fat: 33, protein: 34 });
  expect(ratio({ carbs: 0, fat: 0, protein: 0 })).toEqual({ carbs: 0, fat: 0, protein: 0 });
});

test.each([
  ["both round up", { carbs: 126.25, fat: 55, protein: 0 }, { carbs: 51, fat: 49, protein: 0 }], // 50.5% and 49.5%
  ["hardly any protein", { carbs: 126.25, fat: 54.9, protein: 0.2 }, { carbs: 51, fat: 49, protein: 0 }],
  ["only fat", { carbs: 0, fat: 14, protein: 0 }, { carbs: 0, fat: 100, protein: 0 }],
  ["only protein", { carbs: 0, fat: 0, protein: 30 }, { carbs: 0, fat: 0, protein: 100 }],
])("the ratio adds up to 100: %s", (_name, eaten, expected) => {
  expect(ratio({ ...eaten })).toEqual(expected);
});

test("the trend averages logged days only and keeps the people apart", () => {
  const totals = [day("2026-12-23", 1000), day("2026-12-25", 2000), day("2026-12-25", 9000, "person2")];
  const result = trend(totals, "person1", 2000, "2026-12-25", 7);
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
  expect(trend(totals, "person1", 2000, "2026-12-25", 7).streak).toBe(streak);
});

test("the streak is longer than the days in the chart", () => {
  const totals = Array.from({ length: 45 }, (_, index) => day(addDays("2026-12-25", -index), 2000));
  expect(trend(totals, "person1", 2000, "2026-12-25", 7).streak).toBe(45);
});

test.each<[string, Partial<Parameters<typeof fiberOf>[0]>, ReturnType<typeof fiberOf>]>([
  ["everything is known", { fiber: 18.4 }, { amount: "18 g", note: "" }],
  ["there is none", { fiber: 0 }, { amount: "0 g", note: "" }],
  ["some food has no value", { fiber: 18.4, fiber_unknown_kcal: 320 }, { amount: "at least 18 g", note: "unknown for 320 of 2000 kcal" }],
  ["a part is estimated", { fiber: 18.4, fiber_estimated: 6.2 }, { amount: "18 g", note: "6 g estimated" }],
  ["all of it is estimated", { fiber: 6.2, fiber_estimated: 6.2 }, { amount: "6 g", note: "estimated" }],
  ["nobody knows any of it", { fiber: 0, fiber_unknown_kcal: 2000 }, undefined],
])("fiber when %s", (_name, food, want) => {
  expect(fiberOf({ kcal: 2000, carbs: 0, fat: 0, protein: 0, fiber: 0, ...food })).toEqual(want);
});
