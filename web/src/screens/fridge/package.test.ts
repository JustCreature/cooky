import { expect, test } from "vitest";

import { asPackages, fillIn, type PackageField, type PackageForm, packageOf, recount, sizesOf, tidy } from "./package";
import type { Draft } from "./products";

const draft = (part: Partial<Draft>) => ({ name: "Patties", default_unit: "g", ...part }) as Draft;

test("shows what a package holds, also of food that is counted", () => {
  expect(packageOf(draft({ package_quantity: 1500, pieces_per_package: 12, grams_per_piece: 125 }))).toEqual({ size: "1500", pieces: "12", weight: "125" });
  expect(packageOf(draft({ default_unit: "pcs", package_quantity: 10, grams_per_piece: 60 }))).toEqual({ size: "600", pieces: "10", weight: "60" });
  expect(packageOf(draft({ default_unit: "ml", package_quantity: 750 }))).toEqual({ size: "750", pieces: "", weight: "" });
});

test("what is at home stays the same when the package or the unit changes", () => {
  const before = { default_unit: "g", package_quantity: 750, grams_per_piece: undefined } as const;
  const there = asPackages(550, 750);
  expect(there.text).toBe("0.73");
  // Nobody has touched the field, so 550 g stay 550 g.
  expect(recount("0.73", before, { ...before, package_quantity: 500 }, there)).toEqual({ text: "1.1", packages: { text: "1.1", quantity: 550, size: 500 }, inPackages: true });
  expect(recount("0.73", before, { default_unit: "pcs", package_quantity: 15, grams_per_piece: 50 }, there)).toEqual({ text: "0.73", packages: { text: "0.73", quantity: 11, size: 15 }, inPackages: true });
  // Somebody has typed two packages, and that is what they are.
  expect(recount("2", before, { default_unit: "pcs", package_quantity: 15, grams_per_piece: 50 }, there)).toEqual({ text: "2", inPackages: true });
  // Nobody knows any more how much is in one.
  expect(recount("2", before, { default_unit: "pcs", package_quantity: undefined, grams_per_piece: 50 })).toEqual({ text: "30", inPackages: false });
  expect(recount("2", before, { default_unit: "pcs", package_quantity: undefined, grams_per_piece: undefined })).toBeUndefined();
});

test("two of the three give the third", () => {
  const type = (unit: Draft["default_unit"], ...steps: [PackageField, string][]) => {
    const start: PackageForm = { size: "", pieces: "", weight: "" };
    const end = steps.reduce(({ form, typed }, [field, text]) => {
      const now = [...typed.filter((other) => other !== field), field];
      return { form: fillIn({ ...form, [field]: text }, now, unit), typed: now };
    }, { form: start, typed: [] as PackageField[] });
    return Object.values(end.form).join(" / ");
  };
  expect(type("g", ["size", "400 g"])).toBe("400 g /  / ");
  expect(type("g", ["size", "400 g"], ["pieces", "4"])).toBe("400 g / 4 / 100");
  expect(type("g", ["pieces", "8"], ["weight", "40"])).toBe("320 / 8 / 40");
  expect(type("g", ["size", "1 kg"], ["weight", "62,5"])).toBe("1 kg / 16 / 62,5");
  expect(type("pcs", ["pieces", "10"], ["size", "530"])).toBe("530 / 10 / 53");
  // What was typed last stays, and the oldest one follows.
  expect(type("g", ["size", "400 g"], ["pieces", "4"], ["weight", "90"])).toBe("360 / 4 / 90");
  expect(type("g", ["size", "400 g"], ["pieces", "4"], ["pieces", "5"])).toBe("400 g / 5 / 80");
  expect(type("g", ["size", "400 g"], ["pieces", "4"], ["pieces", ""])).toBe("400 g /  / 100");
  expect(type("g", ["size", "400 g"], ["pieces", "x"])).toBe("400 g / x / ");
});

test("without anything typed, what people know best stays", () => {
  expect(fillIn({ size: "400 g", pieces: "4", weight: "90" }, [], "g").weight).toBe("100");
  expect(fillIn({ size: "400 g", pieces: "4", weight: "90" }, ["weight"], "g").pieces).toBe("4.44");
  expect(fillIn({ size: "", pieces: "10", weight: "60" }, [], "pcs").size).toBe("600");
});

test("knows the sizes while somebody types them", () => {
  expect(sizesOf({ size: "0,5 kg", pieces: "4", weight: "125" }, "g")).toEqual({ default_unit: "g", package_quantity: 500, grams_per_piece: 125 });
  expect(sizesOf({ size: "500", pieces: "4", weight: "" }, "pcs")).toEqual({ default_unit: "pcs", package_quantity: 4, grams_per_piece: undefined });
  expect(sizesOf({ size: "50 x", pieces: "", weight: "0" }, "ml")).toEqual({ default_unit: "ml", package_quantity: undefined, grams_per_piece: undefined });
});

test("shows the plain number when the unit is next to it", () => {
  expect(tidy("1,5 kg", "g")).toBe("1500");
  expect(tidy("33 cl", "ml")).toBe("330");
  expect(tidy("", "g")).toBe("");
  expect(tidy("2 l", "g")).toBe("2 l"); // the mistake stays visible
});
