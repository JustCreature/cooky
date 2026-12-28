import type { Schemas } from "../../api/client";

export type Improvised = Schemas["Improvisation"];

/** What changes together with an improvisation: the fridge and the diary follow it. */
export const everywhere = "cooking recipes fridge macros";

/** Nobody shall believe that these are all of the calories, when something is missing. */
export const kcalOf = (kcal: number, unknown: string[]) => `${Math.round(kcal)} kcal${unknown.length > 0 ? `, without ${unknown.join(", ")}` : ""}`;
