import type { Schemas } from "../api/client";
import { color } from "../theme";

export type KitchenTimer = Schemas["KitchenTimer"];

// Light enough for dark text. None of them is like the red of a timer that is over, or the orange of the dish on the stove.
const tints = ["#5eead4", "#c4b5fd", "#fde68a", "#93c5fd", "#bef264"] as const;

export const isOver = ({ ends_at }: KitchenTimer, now: number) => ends_at !== undefined && Date.parse(ends_at) <= now;

/** Seconds left of a countdown, negative in overtime, or seconds that a stopwatch has counted. Mirrors KitchenTimer.Counted on the server. */
export function counted({ started_at, ends_at, stopped_at }: KitchenTimer, now: number): number {
  const started = Date.parse(started_at);
  // The clock of a screen ticks once a second, so a new timer can start a moment after "now". Two minutes must not begin with 02:01.
  if (ends_at !== undefined) return Math.round((Date.parse(ends_at) - Math.max(now, started)) / 1000);
  return Math.max(0, Math.floor(((stopped_at === undefined ? now : Date.parse(stopped_at)) - started) / 1000));
}

/** Every timer keeps its colour, until it is over. */
export function tintOf(timer: KitchenTimer, now: number): string {
  if (isOver(timer, now)) return color.red;
  if (timer.stopped_at !== undefined) return color.muted;
  return tints[timer.id % tints.length] ?? tints[0];
}
