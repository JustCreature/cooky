import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Chooser } from "../../ui/Chooser";
import { Button, Field, Note, NumberField } from "../../ui/controls";
import { parseAmount, readAmount } from "../../ui/numbers";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import { lacksNutrition, per100 } from "../fridge/products";
import { formatQuantity } from "../fridge/quantity";
import type { Person, Profile } from "./stats";

type NewEntry = Schemas["NewEntry"];
export type Meal = NewEntry["meal"];

export const meals: readonly { value: Meal; label: string }[] = [
  { value: "breakfast", label: "Breakfast" },
  { value: "lunch", label: "Lunch" },
  { value: "dinner", label: "Dinner" },
  { value: "snack", label: "Snacks" },
];

const sources = [
  { value: "fridge", label: "Fridge" },
  { value: "recipe", label: "Recipe" },
  { value: "manual", label: "By hand" },
] as const;
type Source = (typeof sources)[number]["value"];

interface AddFoodSheetProps {
  date: string;
  meal: Meal;
  people: Profile[];
  person: Person;
  onClose: () => void;
}

export function AddFoodSheet({ date, meal: firstMeal, people, person: firstPerson, onClose }: AddFoodSheetProps) {
  const [meal, setMeal] = useState(firstMeal);
  const [person, setPerson] = useState(firstPerson);
  const [source, setSource] = useState<Source>("fridge");
  const [, run] = useBusy();
  const add: OnAdd = (food) =>
    run(async () => {
      await change("macros", api.POST("/api/macros/diary", { body: { unit: "g", source: "manual", ...food(), date, meal, person } }));
      onClose();
    });
  return (
    <Sheet title="Add food" onClose={onClose}>
      <View style={styles.row}>
        <Pills label="Meal" options={meals} value={meal} onChange={setMeal} />
        <Pills
          label="Who ate it"
          options={people.map((profile) => ({ value: profile.person, label: profile.display_name }))}
          value={person}
          onChange={setPerson}
        />
      </View>
      <Pills label="Kind of food" options={sources} value={source} onChange={setSource} />
      {source === "fridge" && <FromFridge onAdd={add} />}
      {source === "recipe" && <FromRecipe onAdd={add} />}
      {source === "manual" && <ByHand label="Add" onSave={add} />}
    </Sheet>
  );
}

/** Takes a function, because reading the form throws a message when a number is malformed. */
type OnAdd = (food: () => Partial<NewEntry>) => void;

function FromFridge({ onAdd }: { onAdd: OnAdd }) {
  const { data } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const [id, setId] = useState<number>();
  const [amount, setAmount] = useState("");
  const products = data?.filter((product) => !lacksNutrition(product));
  const product = products?.find((candidate) => candidate.id === id);
  const value = parseAmount(amount);
  return (
    <>
      <Chooser
        label="Search the fridge"
        empty="No product with nutrition values yet"
        options={products?.map((option) => ({ id: option.id, name: option.name, detail: per100(option) }))}
        selected={id}
        onSelect={setId}
      />
      {product && (
        <View style={styles.row}>
          <Field
            key={product.id}
            aria-label="Amount"
            placeholder={`Amount in ${product.default_unit}`}
            inputMode="decimal"
            value={amount}
            onChangeText={setAmount}
            autoFocus
          />
          <Button
            label="Add"
            name="Save food"
            kind="primary"
            disabled={!value}
            onPress={() => onAdd(() => ({ product_id: product.id, amount: value, unit: product.default_unit }))}
          />
        </View>
      )}
      {product?.quantity !== undefined && (
        <Note>{`${formatQuantity(product.quantity, product.default_unit)} at home. What you add here goes out of the fridge.`}</Note>
      )}
    </>
  );
}

function FromRecipe({ onAdd }: { onAdd: OnAdd }) {
  const { data } = useData("recipes fridge", () => unwrap(api.GET("/api/recipes")));
  const [id, setId] = useState<number>();
  const [percent, setPercent] = useState("50");
  const recipe = data?.find((candidate) => candidate.id === id && candidate.has_nutrition);
  const value = parseAmount(percent);
  return (
    <>
      <Chooser
        label="Search recipes"
        empty="No recipes yet"
        options={data?.map(({ id, title, is_cooked, has_nutrition }) => ({
          id,
          name: title,
          detail: !has_nutrition ? "No nutrition in the fridge yet" : is_cooked ? "Cooked" : "Not cooked yet",
          disabled: !has_nutrition,
        }))}
        selected={id}
        onSelect={setId}
      />
      {recipe && (
        <View style={styles.row}>
          <Field aria-label="Percent of the dish" placeholder="Percent of the dish" inputMode="decimal" value={percent} onChangeText={setPercent} />
          <Text style={styles.detail}>% of the dish</Text>
          <Button
            label="Add"
            name="Save food"
            kind="primary"
            disabled={!value || value > 100}
            onPress={() => onAdd(() => ({ recipe_id: recipe.id, percent: value }))}
          />
        </View>
      )}
    </>
  );
}

const byHand = [
  { key: "kcal", label: "Kcal" },
  { key: "carbs", label: "Carbs g" },
  { key: "fat", label: "Fat g" },
  { key: "protein", label: "Protein g" },
  { key: "fiber", label: "Fiber g" },
] as const;

interface ByHandProps {
  label: string;
  /** What to correct. */
  entry?: Schemas["MacroEntry"];
  onSave: (food: () => { name: string; macros: Schemas["GivenMacros"] }) => void;
}

/** Name and nutrition of what somebody ate, typed in. */
export function ByHand({ label, entry, onSave }: ByHandProps) {
  const [name, setName] = useState(entry?.name ?? "");
  const show = (value?: number) => (value === undefined ? "" : String(Math.round(value * 10) / 10));
  const [numbers, setNumbers] = useState({
    kcal: show(entry?.kcal), carbs: show(entry?.carbs), fat: show(entry?.fat), protein: show(entry?.protein),
    fiber: entry?.fiber_unknown_kcal ? "" : show(entry?.fiber), // empty means that nobody knows it
  });
  const read = () => ({
    kcal: readAmount(numbers.kcal, "Kcal") ?? 0,
    carbs: readAmount(numbers.carbs, "Carbs") ?? 0,
    fat: readAmount(numbers.fat, "Fat") ?? 0,
    protein: readAmount(numbers.protein, "Protein") ?? 0,
    fiber: readAmount(numbers.fiber, "Fiber"),
  });
  return (
    <>
      <Field aria-label="Food name" placeholder="What was it?" value={name} onChangeText={setName} />
      <View style={styles.row}>
        {byHand.map(({ key, label }) => (
          <NumberField key={key} label={label} placeholder={key === "fiber" ? "?" : undefined} value={numbers[key]} onChange={(value) => setNumbers({ ...numbers, [key]: value })} />
        ))}
      </View>
      <View style={styles.end}>
        <Button
          label={label}
          name="Save food"
          kind="primary"
          disabled={name.trim() === "" || numbers.kcal.trim() === ""}
          onPress={() => onSave(() => ({ name, macros: read() }))}
        />
      </View>
    </>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 10 },
  end: { alignItems: "flex-end" },
  detail: { color: color.muted, fontSize: 13 },
});
