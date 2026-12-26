import type { Schemas } from "../../api/client";

export type Item = Schemas["ShoppingItem"];

/** The items of a list that are the same thing to buy, for example eggs for two recipes. */
export interface Need {
  key: string;
  name: string;
  detail: string;
  isBought: boolean;
  ids: number[];
}

/** Things that nobody needs for a recipe. */
export const noRecipe = 0;

/** The recipes that still need something, by title. Items without a recipe come last. */
export function recipesOf(items: Item[]): { id: number; title: string }[] {
  const titles = new Map<number, string>();
  for (const { recipe_id: id, recipe_title: title } of items) {
    if (id !== undefined) titles.set(id, title ?? "");
  }
  if (titles.size === 0) return [];
  const recipes = [...titles].map(([id, title]) => ({ id, title })).sort((a, b) => a.title.localeCompare(b.title));
  return items.some((item) => item.recipe_id === undefined) ? [...recipes, { id: noRecipe, title: "Other" }] : recipes;
}

/** Without a choice, everything is shown. */
export function neededFor(items: Item[], chosen: number[]): Item[] {
  return chosen.length === 0 ? items : items.filter((item) => chosen.includes(item.recipe_id ?? noRecipe));
}

/** Joins items for the same thing, and keeps the order of the list. */
export function join(items: Item[]): Need[] {
  const needs = new Map<string, Need>();
  for (const item of items) {
    const key = `${item.is_bought} ${item.product_id ?? item.name.trim().toLowerCase()}`;
    const detail = [item.quantity, item.recipe_title && `for ${item.recipe_title}`].filter(Boolean).join(" ");
    const need = needs.get(key);
    if (need) {
      need.ids.push(item.id);
      need.detail = [need.detail, detail].filter(Boolean).join(" · ");
    } else {
      needs.set(key, { key, name: item.name, detail, isBought: item.is_bought, ids: [item.id] });
    }
  }
  return [...needs.values()];
}
