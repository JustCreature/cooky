import type { Schemas } from "../../api/client";

type Reason = Schemas["Missing"]["reason"];

/** Why nobody knows the calories of an ingredient, in a few words. */
export function lackOf(reason: Reason, amount = ""): string {
  if (reason === "product") return "not in the fridge";
  if (reason === "nutrition") return "nutrition unknown";
  return `weight of a ${amount.endsWith(" pack") ? "package" : "piece"} unknown`;
}

/** "at least 80 kcal, 3 of 5 ingredients unknown", or undefined when nothing is missing. */
export function atLeast({ kcal, parts = [] }: Pick<Schemas["MacroEntry"], "kcal" | "parts">): string | undefined {
  const unknown = parts.filter(({ missing }) => missing !== undefined).length;
  return unknown > 0 ? `at least ${Math.round(kcal)} kcal, ${unknown} of ${parts.length} ${parts.length === 1 ? "ingredient" : "ingredients"} unknown` : undefined;
}

/** What a change of the diary has put back into the fridge, or undefined when that is nothing. */
export function returned({ fridge }: Pick<Schemas["Receipt"], "fridge">): string | undefined {
  const back = fridge.flatMap(({ name, returned }) => (returned === undefined ? [] : `${returned} ${name}`));
  return back.length > 0 ? `Back in the fridge: ${back.join(", ")}` : undefined;
}
