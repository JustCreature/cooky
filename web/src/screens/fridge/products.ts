import { api, change, type Schemas } from "../../api/client";
import { color } from "../../theme";
import { describeOrigin } from "../../ui/origin";
import { showError, showToast } from "../../ui/toast";
import { formatQuantity, packagesText } from "./quantity";

export type Product = Schemas["Product"];
export type Draft = Schemas["ProductDraft"];
export type Stock = Draft["stock_status"];
export type Category = Draft["category"];

export const stocks = [
  { value: "have", label: "Have", tint: color.green },
  { value: "low", label: "Low", tint: color.accent },
  { value: "out", label: "Out", tint: color.red },
] as const;

export const categories: readonly { value: Category; label: string; emoji: string }[] = [
  { value: "produce", label: "Produce", emoji: "🥬" },
  { value: "pantry", label: "Pantry", emoji: "🥫" },
  { value: "dairy", label: "Dairy", emoji: "🧀" },
  { value: "protein", label: "Protein", emoji: "🍳" },
  { value: "bakery", label: "Bakery", emoji: "🍞" },
  { value: "frozen", label: "Frozen", emoji: "🧊" },
  { value: "other", label: "Other", emoji: "🧺" },
];

export const emojiOf = (category: Category) => categories.find(({ value }) => value === category)?.emoji ?? "🧺";

export const pictureUrl = (name: string) => `/api/uploads/${name}`;
/** The copy on which people can read a label. */
export const largeUrl = (name: string) => `${pictureUrl(name)}?large=true`;

/** Bought from the shopping list, and nobody has entered its nutrition yet. */
export const lacksNutrition = (p: Product) => p.source === "shopping";

/** How much there is, such as "1.5 kg", "200 g · 2 pcs" or, when people count it that way, "3 packages · 3 l". Undefined when nobody knows, or when there is nothing. */
export function quantityOf(p: Product): string | undefined {
  if (!p.quantity) return undefined;
  const pieces = p.default_unit !== "pcs" && p.grams_per_piece ? ` · ${formatQuantity(p.quantity / p.grams_per_piece, "pcs")}` : "";
  const packages = p.in_packages && p.package_quantity ? `${packagesText(p.quantity, p.package_quantity)} · ` : "";
  return packages + formatQuantity(p.quantity, p.default_unit) + pieces;
}

/** The energy of a product for lists to choose from. */
export const per100 = (p: Product) =>
  lacksNutrition(p) ? describeOrigin(p) : `${Math.round(p.kcal_100g)} kcal / 100 · ${describeOrigin(p)}`;

export function setStock(product: Product, stock_status: Stock) {
  const params = { path: { id: product.id } };
  change("fridge", api.PATCH("/api/fridge/products/{id}/stock", { params, body: { stock_status } })).catch(showError);
}

export function putOnList(product: Product) {
  change("fridge", api.POST("/api/shopping", { body: { name: product.name, store_category: product.category } }))
    .then(() => showToast(`${product.name} is on the shopping list`))
    .catch(showError);
}
