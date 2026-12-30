import { expect, test } from "vitest";

import type { Schemas } from "../../api/client";
import { atLeast, lackOf, returned } from "./receipt";

const part = (missing?: "weight") => ({ missing }) as Schemas["DishPart"];

test("says why nobody knows the calories", () => {
  expect(lackOf("weight", "1 pcs")).toBe("weight of a piece unknown");
  expect(lackOf("weight", "2 pack")).toBe("weight of a package unknown");
  expect(lackOf("product", "1 pcs")).toBe("not in the fridge");
});

test("counts what is unknown in a dish", () => {
  expect(atLeast({ kcal: 79.6, parts: [part("weight"), part(), part("weight")] })).toBe("at least 80 kcal, 2 of 3 ingredients unknown");
  expect(atLeast({ kcal: 80, parts: [part()] })).toBeUndefined();
  expect(atLeast({ kcal: 80 })).toBeUndefined();
});

test("names only what came back into the fridge", () => {
  const move = { product_id: 1, left: "have" };
  expect(returned({ fridge: [{ ...move, name: "Mayo", returned: "20 g" }, { ...move, name: "Buns", taken: "1 pcs" }, { ...move, name: "Eggs", returned: "2 pcs" }] })).toBe(
    "Back in the fridge: 20 g Mayo, 2 pcs Eggs",
  );
  expect(returned({ fridge: [] })).toBeUndefined();
});
