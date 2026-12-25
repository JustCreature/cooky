import { useEffect, useState } from "react";

const pad = (value: number) => String(value).padStart(2, "0");

export const clockTime = (date: Date) => `${pad(date.getHours())}:${pad(date.getMinutes())}`;

/** Local calendar day as YYYY-MM-DD. */
export const dayKey = (date: Date) => `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;

export const longDate = (date: Date) =>
  date.toLocaleDateString("en-US", { weekday: "long", month: "short", day: "numeric" });

/** The current time. Renders again only when the minute changes. */
export function useMinute(): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const timer = setInterval(() => {
      const next = new Date();
      setNow((previous) => (clockTime(previous) === clockTime(next) && dayKey(previous) === dayKey(next) ? previous : next));
    }, 1000);
    return () => clearInterval(timer);
  }, []);
  return now;
}
