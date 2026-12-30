import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Card, CardHeader, Field, NumberField } from "../../ui/controls";
import { Scroller } from "../../ui/Scroller";
import { parseAmount } from "../../ui/numbers";
import { useBusy } from "../../ui/useBusy";
import type { Product } from "../fridge/products";
import { meaningOf } from "../fridge/quantity";
import { changesOf, formOf, type IngredientLine, nextUnit, productOf, type RecipeForm, type StepLine } from "./edit";

/** Changes a recipe by hand, also while it is being cooked. */
export function RecipeEditor({ recipe, onClose }: { recipe: Schemas["Recipe"]; onClose: () => void }) {
  const [before] = useState(() => formOf(recipe)); // as it was when somebody began to type
  const [form, setForm] = useState(before);
  const { data: products } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const [busy, run] = useBusy();
  const set = (some: Partial<RecipeForm>) => setForm({ ...form, ...some });
  const newKey = 1 + Math.max(-1, ...form.ingredients.map(({ key }) => key), ...form.steps.map(({ key }) => key));
  const save = async () => {
    const body = changesOf(before, form);
    if (body) await change("recipes fridge cooking", api.PATCH("/api/recipes/{id}", { params: { path: { id: recipe.id } }, body }));
    onClose();
  };
  const buttons = (
    <View style={styles.actions}>
      <Button label="Cancel" onPress={onClose} />
      <Button label="Save" name="Save recipe" kind="primary" disabled={busy} onPress={() => run(save)} />
    </View>
  );
  return (
    <>
      <Card>
        <View style={styles.row}>
          <Field aria-label="Title" value={form.title} onChangeText={(title) => set({ title })} style={styles.title} />
          {buttons}
        </View>
        <View style={styles.row}>
          <NumberField label="Servings" value={form.servings} onChange={(servings) => set({ servings })} />
          <NumberField label="Minutes in total" value={form.minutes} onChange={(minutes) => set({ minutes })} />
        </View>
      </Card>
      <Scroller style={styles.parts}>
        <Card>
          <CardHeader icon="list" title="Ingredients">
            <Button label="+ Add" name="Add an ingredient" onPress={() => set({ ingredients: [...form.ingredients, { key: newKey, name: "", amount: "", unit: "g" }] })} />
          </CardHeader>
          {form.ingredients.map((line, at) => (
            <IngredientRow
              key={line.key}
              line={line}
              name={line.name || `Ingredient ${at + 1}`}
              product={productOf(line, products)}
              onChange={(some) => set({ ingredients: form.ingredients.map((one) => (one === line ? { ...line, ...some } : one)) })}
              onRemove={() => set({ ingredients: form.ingredients.filter((one) => one !== line) })}
            />
          ))}
        </Card>
        <Card>
          <CardHeader icon="cook" title="Steps">
            <Button label="+ Add" name="Add a step" onPress={() => set({ steps: [...form.steps, { key: newKey, title: "", text: "", minutes: "" }] })} />
          </CardHeader>
          {form.steps.map((line, at) => (
            <StepRow
              key={line.key}
              line={line}
              number={at + 1}
              onChange={(some) => set({ steps: form.steps.map((one) => (one === line ? { ...line, ...some } : one)) })}
              onRemove={() => set({ steps: form.steps.filter((one) => one !== line) })}
              onUp={at === 0 ? undefined : () => set({ steps: [...form.steps.slice(0, at - 1), line, ...form.steps.slice(at - 1).filter((one) => one !== line)] })}
            />
          ))}
          {buttons}
        </Card>
      </Scroller>
    </>
  );
}

interface IngredientRowProps {
  line: IngredientLine;
  name: string;
  /** What it is in the fridge. */
  product?: Product;
  onChange: (some: Partial<IngredientLine>) => void;
  onRemove: () => void;
}

function IngredientRow({ line, name, product, onChange, onRemove }: IngredientRowProps) {
  return (
    <View style={styles.row}>
      <Field
        aria-label={`Name of ${name}`}
        placeholder="Ingredient"
        value={line.name}
        onChangeText={(text) => onChange({ name: text, product_id: undefined })}
        autoFocus={line.id === undefined}
        style={styles.name}
      />
      <Field aria-label={`Amount of ${name}`} placeholder="to taste" inputMode="decimal" value={line.amount} onChangeText={(amount) => onChange({ amount })} style={styles.amount} />
      <Button label={line.unit} name={`Unit of ${name}: ${line.unit}`} onPress={() => onChange({ unit: nextUnit(line.unit, product) })} />
      <Button label="✕" name={`Remove ${name}`} onPress={onRemove} />
      {product && <Text style={styles.meaning}>{explain(product, line)}</Text>}
    </View>
  );
}

/** What an ingredient adds to the dish, or what the fridge has to know first. */
function explain(product: Product, { amount, unit }: IngredientLine): string | undefined {
  const value = parseAmount(amount);
  if (!value) return undefined;
  const missing = unit === "pcs" ? "what one weighs" : unit === "pack" ? "what a package holds" : undefined;
  return meaningOf(product, value, unit) ?? (missing && `The fridge does not know ${missing}`);
}

interface StepRowProps {
  line: StepLine;
  number: number;
  onChange: (some: Partial<StepLine>) => void;
  onRemove: () => void;
  onUp?: () => void;
}

function StepRow({ line, number, onChange, onRemove, onUp }: StepRowProps) {
  return (
    <View role="group" aria-label={`Edit step ${number}`} style={styles.step}>
      <View style={styles.row}>
        <Field aria-label="Step title" placeholder="What to do" value={line.title} onChangeText={(title) => onChange({ title })} autoFocus={line.id === undefined} />
        <Field aria-label="Timer in minutes" placeholder="0" inputMode="decimal" value={line.minutes} onChangeText={(minutes) => onChange({ minutes })} style={styles.amount} />
        <Text style={styles.unit}>min</Text>
        <Button label="↑" name="Move up" disabled={!onUp} onPress={() => onUp?.()} />
        <Button label="✕" name="Remove step" onPress={onRemove} />
      </View>
      <Field aria-label="Instructions" placeholder="Instructions" multiline numberOfLines={3} value={line.text} onChangeText={(text) => onChange({ text })} style={styles.text} />
    </View>
  );
}

const styles = StyleSheet.create({
  parts: { gap: 12 },
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8 },
  actions: { flexDirection: "row", justifyContent: "flex-end", gap: 8 },
  title: { minWidth: 200, fontSize: 20, fontWeight: "700" },
  name: { minWidth: 140 },
  meaning: { width: "100%", color: color.muted, fontSize: 13 },
  amount: { flexGrow: 0, flexShrink: 0, flexBasis: 84, textAlign: "right" },
  unit: { color: color.muted, fontSize: 14 },
  step: { gap: 8, paddingBottom: 12 },
  text: { flexBasis: "auto", minHeight: 76, paddingVertical: 10, lineHeight: 22 },
});
