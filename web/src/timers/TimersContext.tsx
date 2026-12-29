import { createContext, type ReactNode, useContext } from "react";

import { api, change, unwrap } from "../api/client";
import { useData } from "../api/useData";
import type { KitchenTimer } from "./timers";

const TimersContext = createContext<KitchenTimer[]>([]);

/** Loads the timers that do not belong to a recipe once for the whole app. */
export function TimersProvider({ children }: { children: ReactNode }) {
  const { data } = useData("timers", async () => (await unwrap(api.GET("/api/timers"))).timers);
  return <TimersContext value={data ?? []}>{children}</TimersContext>;
}

export const useTimers = () => useContext(TimersContext);

/** The height of the bubble with the timers, which floats above the bottom bar. Whatever else floats there is higher by that. */
export const useBubbleSpace = () => (useTimers().length > 0 ? 68 : 0);

/** How much of the screen that bubble covers from below. What fills the whole screen, such as a dialog, ends above that. */
export function useCovered() {
  const height = useBubbleSpace();
  return height > 0 ? 88 + height : 0;
}

/** Without seconds, it is a stopwatch. A countdown can wait until somebody starts it. */
export const startTimer = (name: string, seconds?: number, waits?: boolean, warn_seconds?: number) =>
  change("timers", api.POST("/api/timers", { body: { name: name.trim() || undefined, seconds, waits, warn_seconds } }));

const params = (id: number) => ({ path: { id } });

export const extendTimer = (id: number, seconds: number) =>
  change("timers", api.PATCH("/api/timers/{id}", { params: params(id), body: { add_seconds: seconds } }));

export const runTimer = (id: number, running: boolean) => change("timers", api.PATCH("/api/timers/{id}", { params: params(id), body: { running } }));

export const removeTimer = (id: number) => change("timers", api.DELETE("/api/timers/{id}", { params: params(id) }));
