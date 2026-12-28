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

/** What somebody wants to hear about a timer that runs, before it is over. */
export interface Warning {
  id: number;
  name: string;
  /** What they hear: how much is left then, or how much a stopwatch has counted. */
  seconds: number;
  /** The moment for it, and the end of a countdown, in milliseconds. */
  at: number;
  ends?: number;
}

export function warningOf(id: number, name: string, ends_at: string | undefined, seconds = 0): Warning[] {
  if (ends_at === undefined || seconds === 0) return [];
  const ends = Date.parse(ends_at);
  return [{ id, name, seconds, at: ends - seconds * 1000, ends }];
}

/** The same for a timer that does not belong to a recipe. Mirrors KitchenTimer.WarnAt on the server. */
export function warningOfTimer(timer: KitchenTimer): Warning[] {
  const { id, name, started_at, ends_at, warn_seconds } = timer;
  if (countsDown(timer)) return warningOf(id, name, ends_at, warn_seconds);
  return !warn_seconds || isPaused(timer) ? [] : [{ id, name, seconds: warn_seconds, at: Date.parse(started_at) + warn_seconds * 1000 }];
}

const soon = 1500; // milliseconds. The clock of a screen ticks once a second, so what has just started again can seem to be a moment before its warning

/**
 * Which warnings are due now, and which ones come later. Only what has waited for its moment is ever due. After a pause, with less time or
 * after a reset, a timer can run with less time than that from the start, and then its warning is over. Mirrors WarnAt on the server.
 */
export function dueWarnings(warnings: Warning[], waiting: Warning[], now: number) {
  const waited = warnings.filter(({ id, at }) => waiting.some((other) => other.id === id && other.at === at));
  return {
    due: waited.filter(({ at, ends }) => at <= now && (ends === undefined || now < ends)),
    later: warnings.filter((warning) => warning.at > now + soon || (warning.at > now && waited.includes(warning))),
  };
}

/** 90 is "1 minute 30 seconds", in any language. */
export function duration(seconds: number, language: string): string {
  const say = (value: number, unit: string) => new Intl.NumberFormat(language, { style: "unit", unit, unitDisplay: "long" }).format(value);
  const [minutes, rest] = [Math.floor(seconds / 60), seconds % 60];
  return [minutes > 0 && say(minutes, "minute"), (rest > 0 || minutes === 0) && say(rest, "second")].filter(Boolean).join(" ");
}
