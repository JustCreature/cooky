import { expect, test } from "vitest";

import { type Item, join, neededFor, recipesOf } from "./shopping";

const item = (id: number, name: string, more: Partial<Item> = {}): Item => ({ id, name, store_category: "other", is_bought: false, ...more });
const ramen = { recipe_id: 7, recipe_title: "Ramen" };
const pasta = { recipe_id: 3, recipe_title: "Carbonara" };
const list = [
  item(1, "Eggs", { ...ramen, quantity: "2 pcs" }),
  item(2, "Noodles", { ...ramen, product_id: 5 }),
  item(3, "eggs ", { ...pasta, quantity: "3 pcs" }),
  item(4, "Foil"),
  item(5, "Eggs", { is_bought: true }),
  item(6, "Soba", { ...pasta, product_id: 5 }),
];

test("joins what is the same thing to buy", () => {
  expect(join(list).map(({ name, detail, ids }) => `${name}: ${detail} [${ids.join()}]`)).toEqual([
    "Eggs: 2 pcs for Ramen · 3 pcs for Carbonara [1,3]",
    "Noodles: for Ramen · for Carbonara [2,6]",
    "Foil:  [4]",
    "Eggs:  [5]", // already bought
  ]);
});

test("joins a name without a product with the product of the same name", () => {
  const ids = (...items: Item[]) => join(items).map((need) => need.ids.join());
  const [typed, linked, other] = [item(1, "eggs"), item(2, "Eggs", { ...ramen, product_id: 5 }), item(3, "Bio-Eier", { ...pasta, product_id: 5 })];
  expect(ids(typed, linked, other)).toEqual(["1,2,3"]);
  expect(ids(linked, other, typed)).toEqual(["2,3,1"]);
  expect(ids(linked, item(4, "Eggs", { product_id: 6 }))).toEqual(["2", "4"]); // two products can have the same name
  expect(ids(linked, item(4, "Eggs", { is_bought: true }))).toEqual(["2", "4"]);
});

test("offers the recipes that need something", () => {
  expect(recipesOf(list).map(({ title }) => title)).toEqual(["Carbonara", "Ramen", "Other"]);
  expect(recipesOf([item(1, "Foil")])).toEqual([]); // nothing to choose from
});

test("shows only what the chosen recipes need", () => {
  const ids = (chosen: number[]) => neededFor(list, chosen).map(({ id }) => id);
  expect(ids([])).toEqual([1, 2, 3, 4, 5, 6]);
  expect(ids([7])).toEqual([1, 2]);
  expect(ids([7, 3])).toEqual([1, 2, 3, 6]);
  expect(ids([0])).toEqual([4, 5]);
});
