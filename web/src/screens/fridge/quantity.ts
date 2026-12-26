import { parseAmount } from "../../ui/numbers";
import type { Draft } from "./products";

export type Unit = Draft["default_unit"];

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
  return `${Math.round(value * 100) / 100} ${name}`;
}

/** Reads what somebody typed, in the unit of the product. An empty field is undefined; nonsense throws a message for showError. */
export function readQuantity(text: string, unit: Unit, label: string): number | undefined {
  if (text.trim() === "") return undefined;
  const [, number = "", name = ""] = /^([\d.,]+)\s*(\p{L}*)\.?$/u.exec(text.trim()) ?? [];
  const value = parseAmount(number);
  const factor = factors[unit][name.toLowerCase()];
  if (value === undefined || factor === undefined) throw new Error(`${label}: “${text.trim()}” does not fit, enter ${exampleOf(unit)}`);
  return Math.round(value * factor * 100) / 100;
}

/** Keeps a typed quantity when the unit changes. Pieces cannot be converted without their weight, so that field becomes empty. */
export function changeUnit(text: string, from: Unit, to: Unit): string {
  if (from === to) return text;
  if (from === "pcs" || to === "pcs") return "";
  try {
    const value = readQuantity(text, from, "");
    return value === undefined ? "" : formatQuantity(value, to);
  } catch {
    return "";
  }
}
