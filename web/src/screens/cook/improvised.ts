import type { Schemas } from "../../api/client";

export type Improvised = Schemas["Improvisation"];

/** What changes together with an improvisation: the fridge and the diary follow it. */
export const everywhere = "cooking recipes fridge macros";

/** Nobody shall believe that these are all of the calories, when something is missing. */
export const kcalOf = (kcal: number, unknown: string[]) => `${Math.round(kcal)} kcal${unknown.length > 0 ? `, without ${unknown.join(", ")}` : ""}`;

/** The percent of a dish that somebody has eaten, also when that was at more than one meal. */
export const shareOf = (person: "person1" | "person2", eaten: Improvised["eaten"]) =>
  Math.min(100, Math.round(eaten.filter((share) => share.person === person).reduce((sum, { percent }) => sum + percent, 0)));
