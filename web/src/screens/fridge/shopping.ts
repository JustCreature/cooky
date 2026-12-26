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

/**
 * Joins items for the same thing, and keeps the order of the list. The same thing is the same product, or the same name
 * as long as one of them has no product yet: someone adds "Eggs" that a recipe already knows as "Bio-Eier (Alnatura)".
 */
export function join(items: Item[]): Need[] {
  const needs: (Need & { product?: number; names: Set<string> })[] = [];
  for (const item of items) {
    const name = item.name.trim().toLowerCase();
    const same = needs.find((need) =>
      need.isBought !== item.is_bought ? false
      : need.product !== undefined && item.product_id !== undefined ? need.product === item.product_id
      : need.names.has(name),
    );
    const detail = [item.quantity, item.recipe_title && `for ${item.recipe_title}`].filter(Boolean).join(" ");
    if (same) {
      same.ids.push(item.id);
      same.names.add(name);
      same.product ??= item.product_id;
      same.detail = [same.detail, detail].filter(Boolean).join(" · ");
    } else {
      needs.push({ key: `${item.is_bought} ${item.id}`, name: item.name, detail, isBought: item.is_bought, ids: [item.id], product: item.product_id, names: new Set([name]) });
    }
  }
  return needs;
}
