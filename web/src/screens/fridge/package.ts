import { parseAmount } from "../../ui/numbers";
import type { Draft } from "./products";
import { changeUnit, plainQuantity, readQuantity, type Sizes, type Unit, weighedIn } from "./quantity";

/** What the form says about a package, as text: what it weighs, how many pieces are in it, and what one of them weighs. */
export interface PackageForm {
  size: string;
  pieces: string;
  weight: string;
}
export type PackageField = keyof PackageForm;

const show = (value?: number) => (value ? plainQuantity(value) : "");

export function packageOf({ default_unit, package_quantity, pieces_per_package, grams_per_piece }: Draft): PackageForm {
  const counted = default_unit === "pcs";
  const pieces = pieces_per_package ?? (counted ? package_quantity : undefined);
  const size = counted ? pieces && grams_per_piece && pieces * grams_per_piece : package_quantity;
  return { size: show(size || undefined), pieces: show(pieces), weight: show(grams_per_piece) };
}

/** What people know best about a package. Of food that is counted, that is not what all of it weighs. */
const best = (unit: Unit): PackageField[] => (unit === "pcs" ? ["pieces", "weight", "size"] : ["size", "pieces", "weight"]);

/**
 * Two of the three give the third. The field that somebody types stays, and of the others the one that they have typed most recently, or that people
 * know best. A mistake or an empty field changes nothing.
 */
export function fillIn(form: PackageForm, typed: PackageField[], unit: Unit): PackageForm {
  const numbers = {
    size: quietly(() => readQuantity(form.size, weighedIn(unit), "")),
    pieces: parseAmount(form.pieces),
    weight: parseAmount(form.weight),
  };
  const order = [...new Set([...typed.toReversed(), ...best(unit)])];
  const [first, second] = order.filter((field) => numbers[field]);
  const last = order.find((field) => field !== first && field !== second);
  if (!first || !second || !last || (typed.length > 0 && first !== typed.at(-1))) return form;
  const { size = 0, pieces = 0, weight = 0 } = numbers;
  if (last === "size") return { ...form, size: show(pieces * weight) };
  return { ...form, [last]: show(last === "pieces" ? size / weight : size / pieces) };
}

/** What the form says now about the sizes of a product. */
export function sizesOf(form: PackageForm, default_unit: Unit): Sizes {
  const size = default_unit === "pcs" ? parseAmount(form.pieces) : quietly(() => readQuantity(form.size, weighedIn(default_unit), ""));
  return { default_unit, package_quantity: size || undefined, grams_per_piece: parseAmount(form.weight) || undefined };
}

/** A number of packages as text, and the quantity that it stands for: 550 g are 0.73 packages of 750 g, but these are not 547.5 g. */
export interface Packages {
  text: string;
  quantity: number;
  size: number;
}

export const asPackages = (quantity: number, size: number): Packages => ({ text: plainQuantity(quantity / size), quantity, size });

/**
 * What the form says about the packages at home after their size or the unit has changed. What somebody has typed stays the same number of packages,
 * and what was there before stays the same quantity. Without a size, nobody can count packages any more. Then it is the quantity alone, or undefined
 * when that is not known either.
 */
export function recount(text: string, before: Sizes, after: Sizes, exactly?: Packages): { text: string; packages?: Packages; inPackages: boolean } | undefined {
  const untouched = text === exactly?.text;
  const { package_quantity: size } = after;
  if (size && !untouched) return { text, inPackages: true };
  const quantity = untouched ? exactly.quantity : before.package_quantity && (parseAmount(text) ?? 0) * before.package_quantity;
  const converted = quantity ? changeUnit(String(quantity), before.default_unit, after.default_unit, after.grams_per_piece) : "";
  if (converted === "") return undefined;
  if (!size) return { text: converted, inPackages: false };
  const packages = asPackages(Number(converted), size);
  return { text: packages.text, packages, inPackages: true };
}

/** "1 kg" becomes 1000 when somebody leaves the field, because its unit is next to it. */
export function tidy(text: string, unit: Unit): string {
  const value = quietly(() => readQuantity(text, unit, ""));
  return value === undefined ? text : plainQuantity(value);
}

/** Undefined while somebody is still typing something that makes no sense yet. */
export function quietly<T>(read: () => T): T | undefined {
  try {
    return read();
  } catch {
    return undefined;
  }
}
