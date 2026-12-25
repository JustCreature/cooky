import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color, radius } from "../../theme";
import { Button, Field, Note } from "../../ui/controls";
import { parseAmount, readAmount } from "../../ui/numbers";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import { lacksNutrition } from "../fridge/products";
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

const maxResults = 8;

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
      await change("macros", api.POST("/api/macros/diary", { body: { unit: "g", ...food(), date, meal, person } }));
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
      {source === "manual" && <ByHand onAdd={add} />}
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
        options={products?.map(({ id, name, kcal_100g }) => ({ id, name, detail: `${Math.round(kcal_100g)} kcal / 100` }))}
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
        options={data?.map(({ id, title, status, has_nutrition }) => ({
          id,
          name: title,
          detail: !has_nutrition ? "No nutrition in the fridge yet" : status === "cooked" ? "Cooked" : "Planned",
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
] as const;

function ByHand({ onAdd }: { onAdd: OnAdd }) {
  const [name, setName] = useState("");
  const [numbers, setNumbers] = useState({ kcal: "", carbs: "", fat: "", protein: "" });
  const read = () => ({
    kcal: readAmount(numbers.kcal, "Kcal") ?? 0,
    carbs: readAmount(numbers.carbs, "Carbs") ?? 0,
    fat: readAmount(numbers.fat, "Fat") ?? 0,
    protein: readAmount(numbers.protein, "Protein") ?? 0,
  });
  return (
    <>
      <Field aria-label="Food name" placeholder="What was it?" value={name} onChangeText={setName} />
      <View style={styles.row}>
        {byHand.map(({ key, label }) => (
          <Field
            key={key}
            aria-label={label}
            placeholder={label}
            inputMode="decimal"
            value={numbers[key]}
            onChangeText={(value) => setNumbers({ ...numbers, [key]: value })}
          />
        ))}
      </View>
      <View style={styles.end}>
        <Button
          label="Add"
          name="Save food"
          kind="primary"
          disabled={name.trim() === "" || numbers.kcal.trim() === ""}
          onPress={() => onAdd(() => ({ name, macros: read() }))}
        />
      </View>
    </>
  );
}

interface ChooserProps {
  label: string;
  empty: string;
  options?: { id: number; name: string; detail: string; disabled?: boolean }[];
  selected?: number;
  onSelect: (id: number) => void;
}

function Chooser({ label, empty, options, selected, onSelect }: ChooserProps) {
  const [search, setSearch] = useState("");
  const found = options?.filter(({ name }) => name.toLowerCase().includes(search.trim().toLowerCase()));
  return (
    <>
      <Field aria-label={label} placeholder={label} value={search} onChangeText={setSearch} />
      {found?.length === 0 && <Note>{search ? "Nothing found" : empty}</Note>}
      <View role="radiogroup" aria-label="Results" style={styles.list}>
        {found?.slice(0, maxResults).map(({ id, name, detail, disabled = false }) => (
          <Pressable
            key={id}
            role="radio"
            aria-label={name}
            aria-checked={id === selected}
            disabled={disabled}
            onPress={() => onSelect(id)}
            style={[styles.option, id === selected && styles.selected, disabled && styles.disabled]}
          >
            <Text style={styles.name}>{name}</Text>
            <Text style={styles.detail}>{detail}</Text>
          </Pressable>
        ))}
      </View>
      {found && found.length > maxResults && <Text style={styles.detail}>{`${found.length - maxResults} more, type to find them`}</Text>}
    </>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 10 },
  end: { alignItems: "flex-end" },
  list: { gap: 6 },
  option: {
    minHeight: 44,
    paddingHorizontal: 12,
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
    backgroundColor: color.control,
    borderWidth: 1,
    borderColor: "transparent",
    borderRadius: radius.control,
  },
  selected: { borderColor: color.accent, backgroundColor: color.accentSoft },
  disabled: { opacity: 0.5 },
  name: { flex: 1, color: color.text, fontSize: 16 },
  detail: { color: color.muted, fontSize: 13 },
});
