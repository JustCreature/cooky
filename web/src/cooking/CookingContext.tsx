import { createContext, type ReactNode, useContext, useEffect, useState } from "react";

import { api, change, type Schemas, unwrap } from "../api/client";
import { useData } from "../api/useData";
import { showError } from "../ui/toast";
import type { Improvised, Session } from "./timers";

interface Cooking {
  /** The recipe on the stove. */
  session?: Session;
  /** Dishes without a recipe. The one on the stove comes first and has "cooking_since". */
  improvisations: Improvised[];
  /** Server clock minus device clock, in milliseconds. */
  offset: number;
}

const nothing: Cooking = { improvisations: [], offset: 0 };
const CookingContext = createContext(nothing);

/** Loads what is being cooked once for the whole app. */
export function CookingProvider({ children }: { children: ReactNode }) {
  const { data } = useData<Cooking>("cooking", async () => {
    const improvised = unwrap(api.GET("/api/improvisations"));
    const { session, now } = await unwrap(api.GET("/api/cooking/active"));
    const offset = Date.parse(now) - Date.now();
    return { session, improvisations: await improvised, offset };
  });
  return <CookingContext value={data ?? nothing}>{children}</CookingContext>;
}

export const useCooking = () => useContext(CookingContext);

/** The improvisation on the stove. */
export const useImprovised = () => useCooking().improvisations.find(({ cooking_since }) => cooking_since !== undefined);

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
  return change("cooking", api.POST("/api/cooking/start", { body: { recipe_id: recipeId } }));
}

export function abandonCooking() {
  change("cooking", api.POST("/api/cooking/finish", { body: { outcome: "abandoned" } })).catch(showError);
}
