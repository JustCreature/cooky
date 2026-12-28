import type { Schemas } from "../api/client";
import { color } from "../theme";

export type KitchenTimer = Schemas["KitchenTimer"];

// Light enough for dark text. None of them is like the red of a timer that is over, or the orange of the dish on the stove.
const tints = ["#5eead4", "#c4b5fd", "#fde68a", "#93c5fd", "#bef264"] as const;

export const countsDown = ({ ends_at, left_seconds }: KitchenTimer) => ends_at !== undefined || left_seconds !== undefined;

/** Somebody has paused it, or not started it yet. */
export const isPaused = ({ left_seconds, stopped_at }: KitchenTimer) => left_seconds !== undefined || stopped_at !== undefined;

export const isOver = ({ ends_at }: KitchenTimer, now: number) => ends_at !== undefined && Date.parse(ends_at) <= now;

/** Seconds left of a countdown, negative in overtime, or seconds that a stopwatch has counted. Mirrors KitchenTimer.Counted on the server. */
export function counted({ started_at, ends_at, left_seconds, stopped_at }: KitchenTimer, now: number): number {
  if (left_seconds !== undefined) return left_seconds;
  const started = Date.parse(started_at);
  // The clock of a screen ticks once a second, so a new timer can start a moment after "now". Two minutes must not begin with 02:01.
  if (ends_at !== undefined) return Math.round((Date.parse(ends_at) - Math.max(now, started)) / 1000);
  return Math.max(0, Math.floor(((stopped_at === undefined ? now : Date.parse(stopped_at)) - started) / 1000));
}

/** Every timer keeps its colour, until it is over. */
export function tintOf(timer: KitchenTimer, now: number): string {
  if (isOver(timer, now)) return color.red;
  if (isPaused(timer)) return color.muted;
  return tints[timer.id % tints.length] ?? tints[0];
}

/** Countdowns of which so little is left that somebody wants to hear it now. */
export const almostOver = (timers: KitchenTimer[], now: number) =>
  timers.filter((timer) => timer.warn_seconds && timer.ends_at !== undefined && !isOver(timer, now) && counted(timer, now) <= timer.warn_seconds);

/** 90 is "1 minute 30 seconds", in any language. */
export function duration(seconds: number, language: string): string {
  const say = (value: number, unit: string) => new Intl.NumberFormat(language, { style: "unit", unit, unitDisplay: "long" }).format(value);
  const [minutes, rest] = [Math.floor(seconds / 60), seconds % 60];
  return [minutes > 0 && say(minutes, "minute"), (rest > 0 || minutes === 0) && say(rest, "second")].filter(Boolean).join(" ");
}
