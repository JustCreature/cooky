import { describe, expect, it } from "vitest";

import type { Schemas } from "../../api/client";
import { changesOf, formOf } from "./edit";

const recipe = {
  title: "Ramen",
  servings: 2,
  est_total_sec: 1500,
  ingredients: [
    { id: 7, name: "Noodles", amount: 200, unit: "g", store_category: "pantry" },
    { id: 8, name: "Salt", amount: 0, unit: "g", store_category: "pantry" },
  ],
  steps: [
    { id: 1, step_num: 1, title: "Chop", text: "Garlic.", est_timer_sec: 0 },
    { id: 2, step_num: 2, title: "Simmer", text: "", est_timer_sec: 80 },
    { id: 5, step_num: 3, title: "Serve", text: "", est_timer_sec: 0 },
  ],
} as unknown as Schemas["Recipe"];
const before = formOf(recipe);
const [noodles, salt] = before.ingredients;
const [chop, simmer, serve] = before.steps;
if (!noodles || !salt || !chop || !simmer || !serve) throw new Error("the recipe is incomplete");
const step = { title: "Rest", text: "", minutes: "" };

describe("changesOf", () => {
  it("is nothing when all is as it was, also a time that is no round number of minutes", () => {
    expect(changesOf(before, formOf(recipe))).toBeUndefined();
    expect(simmer.minutes).toBe("1.33");
  });

  it("has only what is different", () => {
    const after = {
      ...before,
      title: "Our ramen",
      servings: "4",
      minutes: "30",
      ingredients: [{ ...noodles, amount: "0,5", unit: "pcs" as const }, { key: 9, name: " Tofu ", amount: "", unit: "g" as const }, { key: 10, name: "", amount: "", unit: "g" as const }],
      steps: [chop, { ...simmer, minutes: "2" }, serve],
    };
    expect(changesOf(before, after)).toEqual({
      title: "Our ramen",
      servings: 4,
      est_total_sec: 1800,
      ingredients: [{ id: 8, remove: true }, { id: 7, amount: 0.5, unit: "pcs" }, { name: "Tofu", amount: 0, unit: "g" }],
      steps: [{ id: 2, est_timer_sec: 120 }],
    });
  });

  it("gives places only when the order changes", () => {
    const added = { key: 9, ...step };
    expect(changesOf(before, { ...before, steps: [chop, simmer, serve, added] })?.steps).toEqual([{ title: "Rest", text: "", est_timer_sec: 0 }]);
    expect(changesOf(before, { ...before, steps: [chop, serve] })?.steps).toEqual([{ id: 2, remove: true }]);
    expect(changesOf(before, { ...before, steps: [simmer, chop, added, serve] })?.steps).toEqual([
      { id: 2, place: 1 },
      { id: 1, place: 2 },
      { place: 3, title: "Rest", text: "", est_timer_sec: 0 },
      { id: 5, place: 4 },
    ]);
  });

  it.each([
    ["The recipe needs a title", { title: " " }],
    ["For how many people is it?", { servings: "0" }],
    ["Noodles: “a lot” is not a number", { ingredients: [{ ...noodles, amount: "a lot" }, salt] }],
    ["An ingredient has no name. Remove it with ✕, or say what it is", { ingredients: [{ ...noodles, name: "" }, salt] }],
    ["Step 2 has no title", { steps: [chop, { ...simmer, title: "" }] }],
    ["A recipe needs at least one step", { steps: [] }],
  ])("says: %s", (message, change) => {
    expect(() => changesOf(before, { ...before, ...change })).toThrow(message);
  });
});
