import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { open } from "../../shell/tabs";
import { color } from "../../theme";
import { Chooser } from "../../ui/Chooser";
import { Button, Field } from "../../ui/controls";
import { Estimated } from "../../ui/Estimated";
import { readAmount } from "../../ui/numbers";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import { per100 } from "../fridge/products";
import { changeDiary } from "./diary";
import { lackOf } from "./receipt";
import { fiberOf } from "./stats";

type Entry = Schemas["MacroEntry"];
type Part = Schemas["DishPart"];

const shown = (grams: number) => String(Math.round(grams * 10) / 10);

/** "50 of 100 g", or what nobody knows about it. */
function describe({ missing, amount, grams, in_dish }: Part): string {
  if (missing) return `${amount ?? `${shown(in_dish)} g`} · ${lackOf(missing, amount)}`;
  return grams === 0 ? "left out" : `${shown(grams)} of ${shown(in_dish)} g`;
}

/** Nobody can say how much one person ate of it before somebody has said what it was. */
const vague = ({ missing }: Part) => missing === "weight" || missing === "product";

/** What was in a dish, below its line in the diary. */
export function DishParts({ entry, eater, onEdit }: { entry: Entry; eater: string; onEdit: () => void }) {
  const [correcting, setCorrecting] = useState<Part>();
  const { recipe_id, parts = [] } = entry;
  const { amount, note } = fiberOf(entry) ?? { amount: "unknown", note: "" };
  return (
    <View role="group" aria-label={`Parts of ${entry.name}`} style={styles.parts}>
      {parts.map((part) => (
        <Pressable key={part.id} role="button" aria-label={`Correct ${part.name}`} onPress={() => setCorrecting(part)} style={styles.part}>
          <Text style={[styles.name, part.grams === 0 && !part.missing && styles.left]}>{part.name}</Text>
          {part.is_estimated && <Estimated name={part.name} />}
          <Text style={[styles.detail, part.missing && styles.missing]}>{describe(part)}</Text>
          <Text style={styles.kcal}>{part.missing ? "?" : Math.round(part.kcal)}</Text>
        </Pressable>
      ))}
      <View style={styles.actions}>
        {recipe_id !== undefined && <Button label="Open recipe" icon="cook" onPress={() => open("cook", recipe_id)} />}
        <Button label={`Portion ${shown(entry.percent ?? 0)}%`} name={`Edit ${entry.name}`} icon="edit" onPress={onEdit} />
        <Text style={styles.detail}>{`Fiber ${amount}${note && ` · ${note}`}`}</Text>
      </View>
      {correcting && !vague(correcting) && <PartSheet entry={entry} part={correcting} eater={eater} onClose={() => setCorrecting(undefined)} />}
      {correcting && vague(correcting) && <WeighSheet entry={entry} part={correcting} onClose={() => setCorrecting(undefined)} />}
    </View>
  );
}

/** Nobody knows how much of a part is in the dish, so somebody has to say its grams, and which product it is unless that is known. */
function WeighSheet({ entry, part, onClose }: { entry: Entry; part: Part; onClose: () => void }) {
  const [grams, setGrams] = useState(part.in_dish > 0 ? shown(part.in_dish) : "");
  const [product, setProduct] = useState<number>();
  const [busy, run] = useBusy();
  const save = (text: string) =>
    run(async () => {
      const parts = [{ id: part.id, product_id: product, grams: readAmount(text, "Grams") ?? 0 }];
      await changeDiary(api.PATCH("/api/macros/dishes/{id}", { params: { path: { id: entry.dish_id ?? 0 } }, body: { parts } }));
      onClose();
    });
  return (
    <Sheet title={part.name} onClose={onClose}>
      <Text style={styles.heading}>{part.in_dish > 0 ? "In the whole dish" : `How many grams are ${part.amount ?? "all of it"}?`}</Text>
      <View style={styles.row}>
        <Field aria-label="Grams in the dish" placeholder="In the whole dish" inputMode="decimal" value={grams} onChangeText={setGrams} autoFocus />
        <Text style={styles.detail}>g</Text>
        <Button label="Save" name="Save what was in the dish" kind="primary" disabled={busy || grams.trim() === ""} onPress={() => save(grams)} />
        <Button label="It was not in there" disabled={busy} onPress={() => save("0")} />
      </View>
      {part.missing === "product" ? (
        <WhichProduct selected={product} onSelect={setProduct} />
      ) : (
        <Text style={styles.detail}>When you enter the weight of one piece in the fridge, the app knows it the next time, and today.</Text>
      )}
    </Sheet>
  );
}

function WhichProduct({ selected, onSelect }: { selected?: number; onSelect: (id: number) => void }) {
  const { data } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  return (
    <>
      <Text style={styles.heading}>Which product was it?</Text>
      <Text style={styles.detail}>Without one, nobody knows its calories.</Text>
      <Chooser
        label="Search the fridge"
        empty="Nothing is in the fridge yet"
        options={data?.map((option) => ({ id: option.id, name: option.name, detail: per100(option) }))}
        selected={selected}
        onSelect={onSelect}
      />
    </>
  );
}

/** One part was different, either for one person or in the whole dish. */
function PartSheet({ entry, part, eater, onClose }: { entry: Entry; part: Part; eater: string; onClose: () => void }) {
  const [eaten, setEaten] = useState(shown(part.grams));
  const [inDish, setInDish] = useState(shown(part.in_dish));
  const [busy, run] = useBusy();
  const saveEaten = (text: string) =>
    run(async () => {
      const grams = readAmount(text, "Grams") ?? 0;
      await changeDiary(api.PATCH("/api/macros/diary/{id}", { params: { path: { id: entry.id } }, body: { parts: [{ id: part.id, grams }] } }));
      onClose();
    });
  const saveDish = (text: string) =>
    run(async () => {
      const parts = [{ id: part.id, grams: readAmount(text, "Grams") ?? 0 }];
      await changeDiary(api.PATCH("/api/macros/dishes/{id}", { params: { path: { id: entry.dish_id ?? 0 } }, body: { parts } }));
      onClose();
    });
  return (
    <Sheet title={part.name} onClose={onClose}>
      {part.missing && (
        <View style={styles.row}>
          <Text style={[styles.detail, styles.missing, styles.name]}>Nobody has entered its nutrition. Do that in the fridge, and the dish of today follows.</Text>
          <Button label="Open the fridge" onPress={() => open("fridge")} />
        </View>
      )}
      <Text style={styles.heading}>{`${eater} ate`}</Text>
      <View style={styles.row}>
        <Field aria-label="Grams eaten" inputMode="decimal" value={eaten} onChangeText={setEaten} />
        <Text style={styles.detail}>g</Text>
        <Button label="Save" name="Save what was eaten" kind="primary" disabled={busy} onPress={() => saveEaten(eaten)} />
        <Button label="None of it" disabled={busy} onPress={() => saveEaten("0")} />
      </View>
      <Text style={styles.heading}>In the whole dish</Text>
      <View style={styles.row}>
        <Field aria-label="Grams in the dish" inputMode="decimal" value={inDish} onChangeText={setInDish} />
        <Text style={styles.detail}>g</Text>
        <Button label="Save" name="Save what was in the dish" kind="primary" disabled={busy} onPress={() => saveDish(inDish)} />
        <Button label="It was not in there" disabled={busy} onPress={() => saveDish("0")} />
      </View>
      <Text style={styles.detail}>This changes it for everybody who ate from the dish, and in the fridge. The recipe stays as it is.</Text>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  parts: { marginLeft: 12, paddingLeft: 12, borderLeftWidth: 2, borderColor: color.border },
  part: { flexDirection: "row", alignItems: "center", gap: 10, minHeight: 44 },
  name: { flex: 1, minWidth: 0, color: color.text, fontSize: 15 },
  left: { color: color.muted, textDecorationLine: "line-through" },
  detail: { color: color.muted, fontSize: 13 },
  missing: { color: color.accent },
  kcal: { minWidth: 36, textAlign: "right", color: color.text, fontSize: 14, fontVariant: ["tabular-nums"] },
  actions: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8, paddingVertical: 6 },
  heading: { color: color.text, fontSize: 16, fontWeight: "700" },
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8 },
});
