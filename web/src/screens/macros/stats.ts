import type { Schemas } from "../../api/client";
import { blend, type Origin } from "../../ui/origin";

export type Macros = Pick<Schemas["MacroEntry"], "kcal" | "protein" | "fat" | "carbs" | "fiber" | "fiber_estimated" | "fiber_unknown_kcal">;
export type DayTotal = Schemas["DayTotal"];
export type Profile = Schemas["Profile"];
export type Person = Profile["person"];
export type Status = "none" | "under" | "good" | "over";

const msPerDay = 86_400_000;

/** Moves a YYYY-MM-DD date. Works in UTC, so daylight saving cannot skip or repeat a day. */
export const addDays = (date: string, days: number) => new Date(Date.parse(date) + days * msPerDay).toISOString().slice(0, 10);

/** The first day of the month that is some months away from the month of a date. */
export function addMonths(month: string, count: number): string {
  const date = new Date(`${month.slice(0, 7)}-01`);
  date.setUTCMonth(date.getUTCMonth() + count);
  return date.toISOString().slice(0, 10);
}

/** The first and last day of a month. */
export const monthPeriod = (month: string) => ({ from: addMonths(month, 0), to: addDays(addMonths(month, 1), -1) });

/**
 * The days that the trend and the streak look at: twelve calendar months up to the month of a day, because the server
 * gives at most a year. The days of one month share a period, so tapping through them does not load it again.
 */
export const trendPeriod = (date: string) => ({ from: addMonths(date, -11), to: monthPeriod(date).to });

/** All days of a month in weeks from Monday to Sunday. Cells outside the month are undefined. */
export function monthWeeks(month: string): (string | undefined)[][] {
  const first = `${month.slice(0, 7)}-01`;
  const offset = (new Date(first).getUTCDay() + 6) % 7;
  const length = Math.round((Date.parse(addMonths(first, 1)) - Date.parse(first)) / msPerDay);
  return Array.from({ length: Math.ceil((offset + length) / 7) }, (_, week) =>
    Array.from({ length: 7 }, (_, day) => {
      const index = week * 7 + day - offset;
      return index >= 0 && index < length ? addDays(first, index) : undefined;
    }),
  );
}

export const formatDate = (date: string, options: Intl.DateTimeFormatOptions) =>
  new Date(date).toLocaleDateString("en-US", { ...options, timeZone: "UTC" });

/** Close to the goal is good: from 15% below to 5% above it. */
export function status(kcal: number | undefined, goal: number): Status {
  if (!kcal) return "none";
  if (kcal > goal * 1.05) return "over";
  return kcal < goal * 0.85 ? "under" : "good";
}

export function sum(items: Macros[]): Macros {
  const total = { kcal: 0, protein: 0, fat: 0, carbs: 0, fiber: 0, fiber_estimated: 0, fiber_unknown_kcal: 0 };
  for (const item of items) {
    total.kcal += item.kcal;
    total.protein += item.protein;
    total.fat += item.fat;
    total.carbs += item.carbs;
    total.fiber += item.fiber;
    total.fiber_estimated += item.fiber_estimated ?? 0;
    total.fiber_unknown_kcal += item.fiber_unknown_kcal ?? 0;
  }
  return total;
}

/** "18 g", or "at least 18 g" when nobody knows the fiber of some of the food. Undefined when nobody knows any of it. */
export function fiberOf({ kcal, fiber, fiber_estimated: estimated = 0, fiber_unknown_kcal: unknown = 0 }: Macros): { amount: string; note: string } | undefined {
  const some = unknown >= 0.5;
  if (some && fiber < 0.05) return undefined;
  const notes = [
    estimated >= 0.5 && `${estimated > fiber - 0.5 ? "" : `${Math.round(estimated)} g `}estimated`,
    some && `unknown for ${Math.round(unknown)} of ${Math.round(kcal)} kcal`,
  ];
  return { amount: `${some ? "at least " : ""}${Math.round(fiber)} g`, note: notes.filter(Boolean).join(" · ") };
}

/** Share of the calories that come from carbs, fat and protein. Whole percent that add up to 100. */
export function ratio({ carbs, fat, protein }: Pick<Macros, "carbs" | "fat" | "protein">): { carbs: number; fat: number; protein: number } {
  const total = carbs * 4 + fat * 9 + protein * 4;
  if (total === 0) return { carbs: 0, fat: 0, protein: 0 };
  const c = Math.round((carbs * 400) / total);
  const f = Math.min(100 - c, Math.round((fat * 900) / total)); // 50.5 and 49.5 would both be rounded up
  return { carbs: c, fat: f, protein: 100 - c - f };
}

export interface Trend {
  days: { date: string; kcal: number }[];
  /** Averages count only days with entries, because an empty day usually means that nobody logged. */
  averageKcal: number;
  averageProtein: number;
  /** Of all logged days together. */
  origin?: Origin;
  /** Days on target in a row up to the last day. A last day that is not finished yet does not break it. */
  streak: number;
}

export function trend(totals: DayTotal[], person: Person, goal: number, last: string, length: number): Trend {
  const byDate = new Map(totals.filter((day) => day.person === person).map((day) => [day.date, day]));
  const dates = Array.from({ length }, (_, index) => addDays(last, index - length + 1));
  const logged = dates.flatMap((date) => byDate.get(date) ?? []);
  const onTarget = (date: string) => status(byDate.get(date)?.kcal, goal) === "good";
  let streak = onTarget(last) ? 1 : 0;
  if (streak === 1 || status(byDate.get(last)?.kcal, goal) !== "over") {
    for (let date = addDays(last, -1); onTarget(date); date = addDays(date, -1)) streak++;
  }
  const total = sum(logged);
  return {
    days: dates.map((date) => ({ date, kcal: byDate.get(date)?.kcal ?? 0 })),
    averageKcal: logged.length > 0 ? total.kcal / logged.length : 0,
    averageProtein: logged.length > 0 ? total.protein / logged.length : 0,
    origin: blend(logged),
    streak,
  };
}
