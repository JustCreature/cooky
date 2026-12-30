import type { Schemas } from "../../api/client";
import { readAmount } from "../../ui/numbers";
import type { Product } from "../fridge/products";
import { measuresOf } from "../fridge/quantity";

type Recipe = Schemas["Recipe"];
type Ingredient = Schemas["Ingredient"];
export type Unit = Ingredient["unit"];
export type RecipeChange = Pick<Schemas["UpdateRecipeInputBody"], "title" | "servings" | "est_total_sec" | "ingredients" | "steps">;

/** What people type. A new line has no id. The key stays the same while lines move. */
export interface IngredientLine {
  key: number;
  id?: number;
  /** Until somebody types another name. */
  product_id?: number;
  name: string;
  amount: string;
  unit: Unit;
}
export interface StepLine {
  key: number;
  id?: number;
  title: string;
  text: string;
  minutes: string;
}
export interface RecipeForm {
  title: string;
  servings: string;
  minutes: string;
  ingredients: IngredientLine[];
  steps: StepLine[];
}

/** Only the units that the product knows. Without a product in the fridge, nobody knows what a package holds. */
export function nextUnit(unit: Unit, product?: Product): Unit {
  const units: Unit[] = [...(product ? measuresOf(product) : (["g", "ml", "pcs"] as const)), "tbsp", "tsp"];
  return units[(units.indexOf(unit) + 1) % units.length] ?? "g";
}

/** The product that an ingredient is. The server finds it in the same way when the recipe is saved. */
export const productOf = ({ product_id, name }: IngredientLine, products: Product[] = []) =>
  products.find(({ id }) => id === product_id) ?? products.find((product) => product.name.toLowerCase() === name.trim().toLowerCase());

const inMinutes = (seconds: number) => (seconds === 0 ? "" : String(Math.round(seconds / 0.6) / 100));
const inSeconds = (minutes: string, label: string) => Math.round((readAmount(minutes, label) ?? 0) * 60);

export function formOf(recipe: Recipe): RecipeForm {
  return {
    title: recipe.title,
    servings: String(recipe.servings),
    minutes: inMinutes(recipe.est_total_sec),
    ingredients: recipe.ingredients.map(({ id, product_id, name, amount, unit }, key) => ({ key, id, product_id, name, amount: amount === 0 ? "" : String(amount), unit })),
    steps: recipe.steps.map(({ id, title, text, est_timer_sec }, key) => ({ key, id, title, text, minutes: inMinutes(est_timer_sec) })),
  };
}

/**
 * Returns only what is different, because somebody else, or the assistant, can change the same recipe meanwhile.
 * Nothing when all is as it was; throws a message for showError when something cannot be saved.
 */
export function changesOf(before: RecipeForm, after: RecipeForm): RecipeChange | undefined {
  if (after.title.trim() === "") throw new Error("The recipe needs a title");
  const change: RecipeChange = {};
  if (after.title !== before.title) change.title = after.title.trim();
  if (after.servings !== before.servings) {
    const servings = readAmount(after.servings, "Servings");
    if (servings === undefined || servings < 1 || !Number.isInteger(servings)) throw new Error("For how many people is it?");
    change.servings = servings;
  }
  if (after.minutes !== before.minutes) change.est_total_sec = inSeconds(after.minutes, "Minutes in total");

  const ingredients = [...removed(before.ingredients, after.ingredients), ...after.ingredients.flatMap((line) => ingredientChange(before, line))];
  if (ingredients.length > 0) change.ingredients = ingredients;
  const steps = stepChanges(before.steps, after.steps);
  if (steps.length > 0) change.steps = steps;
  return Object.keys(change).length > 0 ? change : undefined;
}

const removed = (before: { id?: number }[], after: { id?: number }[]) =>
  before.filter(({ id }) => !after.some((line) => line.id === id)).map(({ id }) => ({ id, remove: true }));

function ingredientChange(before: RecipeForm, line: IngredientLine) {
  const was = before.ingredients.find(({ id }) => line.id !== undefined && id === line.id);
  if (line.name.trim() === "") {
    if (!was && line.amount.trim() === "") return []; // an empty new line
    throw new Error("An ingredient has no name. Remove it with ✕, or say what it is");
  }
  const amount = readAmount(line.amount, line.name) ?? 0;
  if (!was) return { name: line.name.trim(), amount, unit: line.unit };
  if (was.name === line.name && was.amount === line.amount && was.unit === line.unit) return [];
  return {
    id: line.id,
    name: was.name === line.name ? undefined : line.name.trim(),
    amount: was.amount === line.amount ? undefined : amount,
    unit: was.unit === line.unit ? undefined : line.unit,
  };
}

function stepChanges(before: StepLine[], after: StepLine[]) {
  const lines = after.filter(({ id, title, text }) => id !== undefined || title.trim() !== "" || text.trim() !== "");
  if (lines.length === 0) throw new Error("A recipe needs at least one step");
  const stay = before.filter(({ id }) => lines.some((line) => line.id === id));
  // Without a place, the server leaves a step where it is, and puts a new one at the end.
  const moved = lines.some(({ id }, at) => id !== stay[at]?.id);
  const changes = lines.flatMap((line, at) => {
    if (line.title.trim() === "") throw new Error(`Step ${at + 1} has no title`);
    const was = before.find(({ id }) => line.id !== undefined && id === line.id);
    const change = {
      id: line.id,
      place: moved ? at + 1 : undefined,
      title: was?.title === line.title ? undefined : line.title.trim(),
      text: was?.text === line.text ? undefined : line.text.trim(),
      est_timer_sec: was?.minutes === line.minutes ? undefined : inSeconds(line.minutes, `Minutes of ${line.title}`),
    };
    const same = was !== undefined && [change.place, change.title, change.text, change.est_timer_sec].every((value) => value === undefined);
    return same ? [] : change;
  });
  return [...removed(before, lines), ...changes];
}
