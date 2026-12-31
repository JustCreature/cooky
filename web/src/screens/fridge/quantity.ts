import type { Schemas } from "../../api/client";
import { parseAmount } from "../../ui/numbers";
import type { Draft, Product } from "./products";

export type Unit = Draft["default_unit"];
/** What people measure a product in: its unit, and pieces or packages when it is known how much these are. */
export type Measure = Unit | "pack";
export type Sizes = Pick<Draft, "default_unit" | "grams_per_piece" | "package_quantity">;

const factors: Record<Unit, Record<string, number>> = {
  g: { "": 1, g: 1, kg: 1000 },
  ml: { "": 1, ml: 1, cl: 10, l: 1000 },
  pcs: { "": 1, pcs: 1, pc: 1, "stück": 1 },
};
const examples: Record<Unit, string> = { g: "500 g or 1.5 kg", ml: "750 ml or 1.5 l", pcs: "6" };

export const exampleOf = (unit: Unit) => `for example ${examples[unit]}`;

/** 1500 g are "1.5 kg". The same rule as FormatAmount on the server. */
export function formatQuantity(quantity: number, unit: Unit): string {
  const large = unit === "g" ? "kg" : unit === "ml" ? "l" : undefined;
  const [value, name] = large && quantity >= 1000 ? [quantity / 1000, large] : [quantity, unit];
  return `${round(value)} ${name}`;
}

const round = (value: number) => Math.round(value * 100) / 100;

/** The same without the unit, for a field that has it next to it. */
export const plainQuantity = (quantity: number) => String(round(quantity));

/** Reads what somebody typed, in the unit of the product. An empty field is undefined; nonsense throws a message for showError. */
export function readQuantity(text: string, unit: Unit, label: string): number | undefined {
  if (text.trim() === "") return undefined;
  const [, number = "", name = ""] = /^([\d.,]+)\s*(\p{L}*)\.?$/u.exec(text.trim()) ?? [];
  const value = parseAmount(number);
  const factor = factors[unit][name.toLowerCase()];
  if (value === undefined || factor === undefined) throw new Error(`${label}: “${text.trim()}” does not fit, enter ${exampleOf(unit)}`);
  return Math.round(value * factor * 100) / 100;
}

/** Keeps a typed quantity when the unit changes. Without the weight of a piece, pieces cannot be converted, so that the field becomes empty. */
export function changeUnit(text: string, from: Unit, to: Unit, gramsPerPiece?: number): string {
  if (from === to) return text;
  try {
    const value = readQuantity(text, from, "");
    if (value === undefined) return "";
    if (from !== "pcs" && to !== "pcs") return plainQuantity(value);
    if (!gramsPerPiece) return "";
    return plainQuantity(from === "pcs" ? value * gramsPerPiece : value / gramsPerPiece);
  } catch {
    return "";
  }
}

/** The unit for a weight. Labels of liquids are per 100 ml, so that millilitres count as grams. */
export const weighedIn = (unit: Unit) => (unit === "ml" ? "ml" : "g");

/** Undefined when nobody knows what a piece weighs or what a package holds. The same rule as ProductDraft.Grams on the server. */
export function gramsOf(product: Sizes, amount: number, unit: Schemas["Ingredient"]["unit"]): number | undefined {
  const { default_unit, grams_per_piece, package_quantity } = product;
  switch (unit) {
    case "pcs":
      return grams_per_piece && amount * grams_per_piece;
    case "pack":
      return package_quantity && gramsOf(product, amount * package_quantity, default_unit);
    case "tbsp":
      return amount * 15;
    case "tsp":
      return amount * 5;
    default:
      return amount;
  }
}

/** The units that a product knows, its own first. */
export function measuresOf(product: Sizes): Measure[] {
  const all: Measure[] = [product.default_unit, weighedIn(product.default_unit), "pcs", "pack"];
  return all.filter((unit, at) => all.indexOf(unit) === at && gramsOf(product, 1, unit) !== undefined);
}

/** What an amount means, such as "= 200 g, 406 kcal". The calories are missing when nobody knows them. */
export function meaningOf(product: Sizes & Pick<Product, "kcal_100g" | "source">, amount: number, unit: Schemas["Ingredient"]["unit"]): string | undefined {
  const grams = gramsOf(product, amount, unit);
  if (grams === undefined) return undefined;
  const weight = unit === "g" || unit === "ml" ? [] : [formatQuantity(grams, weighedIn(product.default_unit))];
  const energy = product.source === "shopping" ? [] : [`${Math.round((grams * product.kcal_100g) / 100)} kcal`];
  return weight.length + energy.length > 0 ? `= ${[...weight, ...energy].join(", ")}` : undefined;
}

/** "1 package" or "1.5 packages". */
export const packagesText = (quantity: number, size: number) => {
  const packages = round(quantity / size);
  return `${packages} ${packages === 1 ? "package" : "packages"}`;
};

/** What a quantity, in the unit of the product, is in everything else that is known, such as "= 6 pcs · 1.5 packages". */
export function equalTo({ default_unit, grams_per_piece, package_quantity }: Sizes, quantity: number, shown: Measure): string | undefined {
  const counted = default_unit === "pcs";
  const grams = counted ? grams_per_piece && quantity * grams_per_piece : quantity;
  const pieces = counted ? quantity : grams_per_piece && quantity / grams_per_piece;
  const all: [Measure, string | false | undefined | 0][] = [
    [weighedIn(default_unit), grams && formatQuantity(grams, weighedIn(default_unit))],
    ["pcs", pieces && formatQuantity(pieces, "pcs")],
    ["pack", package_quantity && quantity && packagesText(quantity, package_quantity)],
  ];
  const others = all.flatMap(([measure, text]) => (measure !== shown && text ? [text] : []));
  return others.length > 0 ? `= ${others.join(" · ")}` : undefined;
}
