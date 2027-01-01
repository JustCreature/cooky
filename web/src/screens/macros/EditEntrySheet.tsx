import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { describeOrigin } from "../../ui/origin";
import { readAmount } from "../../ui/numbers";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import { AmountField, useAmount } from "../fridge/AmountField";
import type { Product } from "../fridge/products";
import { gramsOf, type Measure, measuresOf, weighedIn } from "../fridge/quantity";
import { ByHand, meals } from "./AddFoodSheet";
import { changeDiary } from "./diary";
import { addDays, formatDate, type Profile } from "./stats";

/** Reads how much of a product was eaten, such as "2 pcs (120 g)". By now, the product may not know this unit any more. */
function measured({ amount = "", eaten_grams = 0 }: Schemas["MacroEntry"], product: Product): { text: string; unit: Measure } {
  const [, text, name] = /^([\d.]+) (\p{L}+)/u.exec(amount) ?? [];
  const unit = measuresOf(product).find((known) => known === name);
  return text && unit ? { text, unit } : { text: String(Math.round(eaten_grams * 10) / 10), unit: weighedIn(product.default_unit) };
}

/** Corrects what the diary says about one food. */
export function EditEntrySheet({ entry, people, onClose }: { entry: Schemas["MacroEntry"]; people: Profile[]; onClose: () => void }) {
  const [meal, setMeal] = useState(entry.meal);
  const [person, setPerson] = useState(entry.person);
  const [date, setDate] = useState(entry.date);
  const [portion, setPortion] = useState(entry.amount ?? "");
  const { data: products } = useData("fridge", () => (entry.product_id ? unwrap(api.GET("/api/fridge/products")) : Promise.resolve([])));
  const { eaten_grams: before = 0 } = entry;
  const product = before > 0 ? products?.find(({ id }) => id === entry.product_id) : undefined;
  const start = product && measured(entry, product);
  const amount = useAmount(product, start);
  const grams = (product && amount.value && gramsOf(product, amount.value, amount.unit)) || before;
  const times = before > 0 ? grams / before : 1;
  const { kcal, carbs, fat, protein, fiber } = entry;
  const now = { ...entry, kcal: kcal * times, carbs: carbs * times, fat: fat * times, protein: protein * times, fiber: fiber * times };
  const [percent, setPercent] = useState(String(Math.round((entry.percent ?? 0) * 10) / 10));
  const chosen = meal !== entry.meal || person !== entry.person || date !== entry.date || (start !== undefined && amount.unit !== start.unit);
  const [busy, run] = useBusy();
  const save = async (body: Schemas["EntryChange"]) => {
    await changeDiary(api.PATCH("/api/macros/diary/{id}", { params: { path: { id: entry.id } }, body: { meal, person, date, ...body } }));
    onClose();
  };
  const savePortion = () =>
    run(async () => {
      const portion = readAmount(percent, "Portion");
      if (!portion || portion > 100) throw new Error("The portion is between 1 and 100 percent");
      await save({ percent: portion });
    });
  return (
    <Sheet title="Edit food" unsaved={chosen} onClose={onClose}>
      <Pills label="Meal" options={meals} value={meal} onChange={setMeal} />
      <View style={styles.row}>
        <Pills label="Who ate it" options={people.map((one) => ({ value: one.person, label: one.display_name }))} value={person} onChange={setPerson} />
        <View style={styles.day}>
          <Button label="‹" name="Day before" onPress={() => setDate(addDays(date, -1))} />
          <Text aria-label="Day" style={styles.date}>{formatDate(date, { weekday: "short", month: "short", day: "numeric" })}</Text>
          <Button label="›" name="Day after" onPress={() => setDate(addDays(date, 1))} />
        </View>
      </View>
      {entry.dish_id !== undefined ? (
        <View style={styles.day}>
          <Field aria-label="Percent of the dish" inputMode="decimal" value={percent} onChangeText={setPercent} />
          <Text style={styles.text}>% of the dish</Text>
          <Button label="Save" name="Save food" kind="primary" disabled={busy} onPress={savePortion} />
        </View>
      ) : (
        <>
          <Text style={styles.text}>{`What was eaten, not per 100 g · ${describeOrigin(entry)}`}</Text>
          {product ? (
            <AmountField product={{ ...product, kcal_100g: (kcal / before) * 100 }} amount={amount} />
          ) : (
            <Field aria-label="Portion" placeholder="Portion, for example 250 g" value={portion} onChangeText={setPortion} />
          )}
          <ByHand
            label="Save"
            entry={now}
            onSave={(food) =>
              run(async () => {
                const { name, macros } = food();
                const known = !entry.fiber_unknown_kcal; // otherwise the field was empty, and a 0 in it is news
                const typed = (["kcal", "carbs", "fat", "protein", "fiber"] as const).some(
                  (key) => macros[key] !== undefined && (macros[key] !== Math.round(now[key] * 10) / 10 || (key === "fiber" && !known)),
                );
                if (product && !readAmount(amount.text, "Amount")) throw new Error("How much was it?");
                const other = amount.text !== start?.text || amount.unit !== start.unit;
                const eaten = product ? (other ? { quantity: amount.value, unit: amount.unit } : {}) : { amount: portion };
                await save({ name, ...eaten, macros: typed ? macros : undefined }); // the form shows rounded numbers
              })
            }
          />
        </>
      )}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 10 },
  day: { flexDirection: "row", alignItems: "center", gap: 8 },
  date: { minWidth: 92, textAlign: "center", color: color.text, fontSize: 15 },
  text: { color: color.muted, fontSize: 14 },
});
