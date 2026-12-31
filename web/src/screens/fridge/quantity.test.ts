import { expect, test } from "vitest";

import { changeUnit, equalTo, formatQuantity, readQuantity } from "./quantity";

test("shows quantities in the unit that people use", () => {
  expect(formatQuantity(1500, "g")).toBe("1.5 kg");
  expect(formatQuantity(1000, "ml")).toBe("1 l");
  expect(formatQuantity(999.5, "g")).toBe("999.5 g");
  expect(formatQuantity(1200, "pcs")).toBe("1200 pcs");
});

test("reads what people type", () => {
  const read = (text: string, unit: "g" | "ml" | "pcs") => readQuantity(text, unit, "At home");
  expect(read("1,5 kg", "g")).toBe(1500);
  expect(read("500", "g")).toBe(500);
  expect(read("0", "g")).toBe(0);
  expect(read("33 cl", "ml")).toBe(330);
  expect(read("6 Stück", "pcs")).toBe(6);
  expect(read(" ", "g")).toBeUndefined();
  for (const [text, unit] of [["1 l", "g"], ["some", "g"], ["500 g", "pcs"], ["-1", "g"], ["1 2", "g"], ["1.000,5", "g"]] as const) {
    expect(() => read(text, unit), text).toThrow(`At home: “${text}” does not fit`);
  }
});

test("keeps the quantity when the unit changes, if that makes sense", () => {
  expect(changeUnit("1.5 kg", "g", "ml")).toBe("1500");
  expect(changeUnit("4", "pcs", "g", 62.5)).toBe("250");
  expect(changeUnit("250", "g", "pcs", 62.5)).toBe("4");
  expect(changeUnit("500 g", "g", "pcs")).toBe("");
  expect(changeUnit("nonsense", "g", "ml")).toBe("");
  expect(changeUnit("6", "pcs", "pcs")).toBe("6");
});

test("says what an amount is in everything else that is known", () => {
  const buns = { default_unit: "g", package_quantity: 250, grams_per_piece: 62.5 } as const;
  expect(equalTo(buns, 375, "g")).toBe("= 6 pcs · 1.5 packages");
  expect(equalTo(buns, 250, "pack")).toBe("= 250 g · 4 pcs");
  expect(equalTo({ default_unit: "pcs", package_quantity: 10, grams_per_piece: 60 }, 10, "pcs")).toBe("= 600 g · 1 package");
  expect(equalTo({ default_unit: "pcs", package_quantity: 10 }, 20, "pack")).toBe("= 20 pcs"); // nobody knows what one weighs
  expect(equalTo({ default_unit: "ml", package_quantity: 1000 }, 1500, "ml")).toBe("= 1.5 packages");
  expect(equalTo({ default_unit: "g" }, 500, "g")).toBeUndefined();
  expect(equalTo(buns, 0, "g")).toBeUndefined();
});
