import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change } from "../../api/client";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { parseAmount } from "../../ui/numbers";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { showError } from "../../ui/toast";
import { categories, type Draft, type Product, stocks } from "./products";

const units = [
  { value: "g", label: "Grams" },
  { value: "ml", label: "Millilitres" },
  { value: "pcs", label: "Pieces" },
] as const;

const nutrition = [
  { key: "kcal_100g", label: "Kcal" },
  { key: "protein_100g", label: "Protein" },
  { key: "fat_100g", label: "Fat" },
  { key: "carbs_100g", label: "Carbs" },
] as const;
type Nutrient = (typeof nutrition)[number]["key"];

const empty: Draft = {
  name: "",
  category: "pantry",
  stock_status: "have",
  default_unit: "g",
  kcal_100g: 0,
  protein_100g: 0,
  fat_100g: 0,
  carbs_100g: 0,
};

export function ProductForm({ product, onClose }: { product?: Product; onClose: () => void }) {
  const [draft, setDraft] = useState<Draft>(() => {
    if (!product) return empty;
    const { id: _id, source: _source, updated_at: _updated, ...rest } = product;
    return rest;
  });
  const [numbers, setNumbers] = useState(() => ({
    kcal_100g: show(draft.kcal_100g),
    protein_100g: show(draft.protein_100g),
    fat_100g: show(draft.fat_100g),
    carbs_100g: show(draft.carbs_100g),
    grams_per_piece: show(draft.grams_per_piece),
  }));
  const set = (part: Partial<Draft>) => setDraft((previous) => ({ ...previous, ...part }));

  const save = async () => {
    const amount = (key: Nutrient) => parseAmount(numbers[key]) ?? 0;
    const body: Draft = {
      ...draft,
      barcode: draft.barcode || undefined,
      kcal_100g: amount("kcal_100g"),
      protein_100g: amount("protein_100g"),
      fat_100g: amount("fat_100g"),
      carbs_100g: amount("carbs_100g"),
      grams_per_piece: draft.default_unit === "pcs" ? parseAmount(numbers.grams_per_piece) : undefined,
    };
    await (product
      ? change("fridge", api.PUT("/api/fridge/products/{id}", { params: { path: { id: product.id } }, body }))
      : change("fridge", api.POST("/api/fridge/products", { body })));
    onClose();
  };
  const remove = async () => {
    if (!product || !window.confirm(`Delete ${product.name}?`)) return;
    await change("fridge", api.DELETE("/api/fridge/products/{id}", { params: { path: { id: product.id } } }));
    onClose();
  };

  return (
    <Sheet title={product ? "Edit product" : "New product"} onClose={onClose}>
      <Field aria-label="Product name" placeholder="Name" value={draft.name} onChangeText={(name) => set({ name })} autoFocus={!product} />
      <Pills label="Category" options={categories} value={draft.category} onChange={(category) => set({ category })} />
      <View style={styles.row}>
        <Pills label="Stock" options={stocks} value={draft.stock_status} onChange={(stock_status) => set({ stock_status })} />
        <Pills label="Unit" options={units} value={draft.default_unit} onChange={(default_unit) => set({ default_unit })} />
      </View>
      {draft.default_unit === "pcs" && (
        <Number label="Grams per piece" value={numbers.grams_per_piece} onChange={(grams_per_piece) => setNumbers({ ...numbers, grams_per_piece })} />
      )}
      <Text style={styles.label}>Nutrition per 100 {draft.default_unit === "ml" ? "ml" : "g"}</Text>
      <View style={styles.row}>
        {nutrition.map(({ key, label }) => (
          <Number key={key} label={label} value={numbers[key]} onChange={(value) => setNumbers({ ...numbers, [key]: value })} />
        ))}
      </View>
      <Field
        aria-label="Barcode"
        placeholder="Barcode (optional)"
        inputMode="numeric"
        value={draft.barcode ?? ""}
        onChangeText={(barcode) => set({ barcode: barcode.replace(/\D/g, "") })}
      />
      <View style={styles.actions}>
        {product && (
          <Button
            label="Delete"
            name="Delete product"
            kind="danger"
            onPress={() => {
              remove().catch(showError);
            }}
          />
        )}
        <Button
          label="Save"
          name="Save product"
          kind="primary"
          disabled={draft.name.trim() === ""}
          onPress={() => {
            save().catch(showError);
          }}
        />
      </View>
    </Sheet>
  );
}

const show = (value?: number) => (value ? String(value) : "");

function Number({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  return (
    <View style={styles.number}>
      <Text style={styles.label}>{label}</Text>
      <Field aria-label={label} placeholder="0" inputMode="decimal" value={value} onChangeText={onChange} />
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", gap: 12 },
  number: { flex: 1, minWidth: 90, gap: 4 },
  label: { color: color.muted, fontSize: 14 },
  actions: { flexDirection: "row", justifyContent: "flex-end", gap: 10 },
});
