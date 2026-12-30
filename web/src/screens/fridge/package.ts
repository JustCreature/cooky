import { parseAmount } from "../../ui/numbers";
import type { Draft } from "./products";
import { formatQuantity, readQuantity, type Unit, weighedIn } from "./quantity";

/** What the form says about a package, as text: what it weighs, how many pieces are in it, and what one of them weighs. */
export interface PackageForm {
  size: string;
  pieces: string;
  weight: string;
}
export type PackageField = keyof PackageForm;

const round = (value: number) => Math.round(value * 100) / 100;
const show = (value?: number) => (value ? String(round(value)) : "");

export function packageOf({ default_unit, package_quantity, pieces_per_package, grams_per_piece }: Draft): PackageForm {
  const counted = default_unit === "pcs";
  const pieces = pieces_per_package ?? (counted ? package_quantity : undefined);
  const size = counted ? pieces && grams_per_piece && pieces * grams_per_piece : package_quantity;
  return { size: size ? formatQuantity(size, weighedIn(default_unit)) : "", pieces: show(pieces), weight: show(grams_per_piece) };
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
  if (last === "size") return { ...form, size: formatQuantity(pieces * weight, weighedIn(unit)) };
  return { ...form, [last]: show(last === "pieces" ? size / weight : size / pieces) };
}

function quietly<T>(read: () => T): T | undefined {
  try {
    return read();
  } catch {
    return undefined;
  }
}
