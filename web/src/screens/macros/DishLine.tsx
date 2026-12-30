import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas } from "../../api/client";
import { open } from "../../shell/tabs";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { readAmount } from "../../ui/numbers";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import { fiberOf } from "./stats";

type Entry = Schemas["MacroEntry"];
type Part = Schemas["DishPart"];

const shown = (grams: number) => String(Math.round(grams * 10) / 10);

/** What was in a dish, below its line in the diary. */
export function DishParts({ entry, eater, onEdit }: { entry: Entry; eater: string; onEdit: () => void }) {
  const [correcting, setCorrecting] = useState<Part>();
  const { recipe_id, parts = [] } = entry;
  const { amount, note } = fiberOf(entry) ?? { amount: "unknown", note: "" };
  return (
    <View role="group" aria-label={`Parts of ${entry.name}`} style={styles.parts}>
      {parts.map((part) => (
        <Pressable key={part.id} role="button" aria-label={`Correct ${part.name}`} onPress={() => setCorrecting(part)} style={styles.part}>
          <Text style={[styles.name, part.grams === 0 && styles.left]}>{part.name}</Text>
          <Text style={styles.detail}>{part.grams === 0 ? "left out" : `${shown(part.grams)} of ${shown(part.in_dish)} g`}</Text>
          <Text style={styles.kcal}>{Math.round(part.kcal)}</Text>
        </Pressable>
      ))}
      <View style={styles.actions}>
        {recipe_id !== undefined && <Button label="Open recipe" icon="cook" onPress={() => open("cook", recipe_id)} />}
        <Button label={`Portion ${shown(entry.percent ?? 0)}%`} name={`Edit ${entry.name}`} icon="edit" onPress={onEdit} />
        <Text style={styles.detail}>{`Fiber ${amount}${note && ` · ${note}`}`}</Text>
      </View>
      {correcting && <PartSheet entry={entry} part={correcting} eater={eater} onClose={() => setCorrecting(undefined)} />}
    </View>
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
      await change("macros", api.PATCH("/api/macros/diary/{id}", { params: { path: { id: entry.id } }, body: { parts: [{ id: part.id, grams }] } }));
      onClose();
    });
  const saveDish = (text: string) =>
    run(async () => {
      const parts = [{ id: part.id, grams: readAmount(text, "Grams") ?? 0 }];
      await change("macros fridge", api.PATCH("/api/macros/dishes/{id}", { params: { path: { id: entry.dish_id ?? 0 } }, body: { parts } }));
      onClose();
    });
  return (
    <Sheet title={part.name} onClose={onClose}>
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
  kcal: { minWidth: 36, textAlign: "right", color: color.text, fontSize: 14, fontVariant: ["tabular-nums"] },
  actions: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8, paddingVertical: 6 },
  heading: { color: color.text, fontSize: 16, fontWeight: "700" },
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8 },
});
