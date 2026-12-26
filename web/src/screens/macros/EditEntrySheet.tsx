import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas } from "../../api/client";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { describeOrigin } from "../../ui/origin";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import { ByHand, meals } from "./AddFoodSheet";
import { addDays, formatDate, type Profile } from "./stats";

/** Corrects what the diary says about one food. */
export function EditEntrySheet({ entry, people, onClose }: { entry: Schemas["MacroEntry"]; people: Profile[]; onClose: () => void }) {
  const [meal, setMeal] = useState(entry.meal);
  const [person, setPerson] = useState(entry.person);
  const [date, setDate] = useState(entry.date);
  const [amount, setAmount] = useState(entry.amount ?? "");
  const [, run] = useBusy();
  return (
    <Sheet title="Edit food" onClose={onClose}>
      <Pills label="Meal" options={meals} value={meal} onChange={setMeal} />
      <View style={styles.row}>
        <Pills label="Who ate it" options={people.map((one) => ({ value: one.person, label: one.display_name }))} value={person} onChange={setPerson} />
        <View style={styles.day}>
          <Button label="‹" name="Day before" onPress={() => setDate(addDays(date, -1))} />
          <Text aria-label="Day" style={styles.date}>{formatDate(date, { weekday: "short", month: "short", day: "numeric" })}</Text>
          <Button label="›" name="Day after" onPress={() => setDate(addDays(date, 1))} />
        </View>
      </View>
      <Text style={styles.text}>{`What was eaten, not per 100 g · ${describeOrigin(entry)}`}</Text>
      <Field aria-label="Portion" placeholder="Portion, for example 250 g" value={amount} onChangeText={setAmount} />
      <ByHand
        label="Save"
        entry={entry}
        onSave={(food) =>
          run(async () => {
            const { name, macros } = food();
            const typed = (["kcal", "carbs", "fat", "protein"] as const).some((key) => macros[key] !== Math.round(entry[key] * 10) / 10);
            const body = { meal, person, date, name, amount, macros: typed ? macros : undefined }; // the form shows rounded numbers
            await change("macros", api.PATCH("/api/macros/diary/{id}", { params: { path: { id: entry.id } }, body }));
            onClose();
          })
        }
      />
    </Sheet>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 10 },
  day: { flexDirection: "row", alignItems: "center", gap: 8 },
  date: { minWidth: 92, textAlign: "center", color: color.text, fontSize: 15 },
  text: { color: color.muted, fontSize: 14 },
});
