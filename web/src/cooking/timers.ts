import type { Schemas } from "../api/client";

export type Session = Schemas["Session"];
export type Timer = Schemas["Timer"];
export type Improvised = Schemas["ImprovisationSummary"];

/** Seconds left, negative in overtime. Mirrors Timer.Remaining on the server. */
export function remaining(timer: Timer, now: number): number {
  if (timer.status === "running" && timer.ends_at) return Math.round((Date.parse(timer.ends_at) - now) / 1000);
  if (timer.status === "paused") return timer.paused_remaining_sec ?? 0;
  return timer.est_sec + timer.adjust_sec;
}

/** Whether -1m has an effect. The server keeps at least a minute on a timer that was not started yet. */
export function canShorten(timer: Timer): boolean {
  return timer.status !== "idle" || timer.est_sec + timer.adjust_sec > 60;
}

/** Seconds since cooking started. Not negative, because the server time is only known up to the network delay. */
export function elapsed(session: Session, now: number): number {
  return Math.max(0, (now - Date.parse(session.started_at)) / 1000);
}

/** Seconds that people have cooked an improvisation until now. */
export function spent({ spent_sec, cooking_since }: Improvised, now: number): number {
  return spent_sec + (cooking_since === undefined ? 0 : Math.max(0, (now - Date.parse(cooking_since)) / 1000));
}

/** 95 becomes "01:35", 3700 becomes "1:01:40", and overtime gets a plus: -5 becomes "+00:05". */
export function formatSeconds(seconds: number): string {
  const total = Math.abs(Math.trunc(seconds));
  const pad = (value: number) => String(value).padStart(2, "0");
  const hours = Math.floor(total / 3600);
  const text = `${pad(Math.floor(total / 60) % 60)}:${pad(total % 60)}`;
  return `${seconds <= -1 ? "+" : ""}${hours > 0 ? `${hours}:` : ""}${text}`;
}

/** Running timers, the most urgent one first. */
export function runningTimers(session: Session, now: number): Timer[] {
  return session.timers
    .filter((timer) => timer.status === "running")
    .sort((a, b) => remaining(a, now) - remaining(b, now));
}

/** Timers in overtime, also paused ones: going on with one of them is no new alarm. */
export function overdue(session: Session, now: number): Timer[] {
  return session.timers.filter((timer) => (timer.status === "running" || timer.status === "paused") && remaining(timer, now) <= 0);
}

/** Text for the alert above the cooking pill, or undefined when nothing is due within two minutes. */
export function timerAlert(session: Session, now: number): string | undefined {
  const [timer] = runningTimers(session, now);
  if (!timer) return undefined;
  const left = remaining(timer, now);
  if (left <= 0) return `${timer.label}: time is up`;
  if (left > 120) return undefined;
  return left > 60 ? `${timer.label}: 2m left` : `${timer.label}: 1m left`;
}
