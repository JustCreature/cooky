import { createContext, type ReactNode, useContext, useEffect, useState } from "react";

import { api, change, type Schemas, unwrap } from "../api/client";
import { useData } from "../api/useData";
import { showError } from "../ui/toast";
import type { Session } from "./timers";

interface Cooking {
  session?: Session;
  /** Server clock minus device clock, in milliseconds. */
  offset: number;
}

const CookingContext = createContext<Cooking>({ offset: 0 });

/** Loads the active cooking session once for the whole app. */
export function CookingProvider({ children }: { children: ReactNode }) {
  const { data } = useData<Cooking>("cooking", async () => {
    const { session, now } = await unwrap(api.GET("/api/cooking/active"));
    return { session, offset: Date.parse(now) - Date.now() };
  });
  return <CookingContext value={data ?? { offset: 0 }}>{children}</CookingContext>;
}

export const useCooking = () => useContext(CookingContext);

/** Server time in milliseconds. Renders the caller again every second. */
export function useServerNow(): number {
  const { offset } = useCooking();
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  return now + offset;
}

type Action = Schemas["TimerInputBody"]["action"];

export function controlTimer(id: number, action: Action, deltaSec?: number) {
  const body = { action, delta_sec: deltaSec };
  change("cooking", api.POST("/api/cooking/timers/{id}", { params: { path: { id } }, body })).catch(showError);
}

export function startCooking(recipeId: number) {
  change("cooking", api.POST("/api/cooking/start", { body: { recipe_id: recipeId } })).catch(showError);
}

export function finishCooking(outcome: "completed" | "abandoned") {
  change("cooking", api.POST("/api/cooking/finish", { body: { outcome } })).catch(showError);
}
