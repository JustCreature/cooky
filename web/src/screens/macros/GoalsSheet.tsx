import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change } from "../../api/client";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { parseWhole } from "../../ui/numbers";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import type { Profile } from "./stats";

const goals = [
  { key: "kcal", label: "Kcal" },
  { key: "carbs", label: "Carbs g" },
  { key: "fat", label: "Fat g" },
  { key: "protein", label: "Protein g" },
] as const;

export function GoalsSheet({ people, onClose }: { people: Profile[]; onClose: () => void }) {
  return (
    <Sheet title="Daily goals" onClose={onClose}>
      {people.map((person) => (
        <Goals key={person.person} profile={person} />
      ))}
    </Sheet>
  );
}

function Goals({ profile }: { profile: Profile }) {
  const [name, setName] = useState(profile.display_name);
  const [numbers, setNumbers] = useState(() => ({
    kcal: String(profile.goals.kcal),
    carbs: String(profile.goals.carbs),
    fat: String(profile.goals.fat),
    protein: String(profile.goals.protein),
  }));
  const [busy, run] = useBusy();
  const save = () =>
    run(async () => {
      const read = { kcal: 0, carbs: 0, fat: 0, protein: 0 };
      for (const { key, label } of goals) {
        const value = parseWhole(numbers[key]);
        if (value === undefined) throw new Error(`${label}: enter a whole number`);
        read[key] = value;
      }
      const body = { display_name: name, goals: read };
      await change("macros", api.PUT("/api/household/{person}", { params: { path: { person: profile.person } }, body }));
    });
  const saved = name === profile.display_name && goals.every(({ key }) => parseWhole(numbers[key]) === profile.goals[key]);
  return (
    <View role="group" aria-label={`Goals of ${profile.display_name}`} style={styles.person}>
      <View style={styles.row}>
        <Field aria-label="Name" value={name} onChangeText={setName} />
        <Button label={saved ? "Saved" : "Save"} name="Save goals" kind={saved ? "plain" : "primary"} disabled={saved || busy} onPress={save} />
      </View>
      <View style={styles.row}>
        {goals.map(({ key, label }) => (
          <View key={key} style={styles.goal}>
            <Text style={styles.label}>{label}</Text>
            <Field aria-label={label} inputMode="numeric" value={numbers[key]} onChangeText={(value) => setNumbers({ ...numbers, [key]: value })} />
          </View>
        ))}
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  person: { gap: 10, paddingBottom: 12 },
  row: { flexDirection: "row", gap: 10 },
  goal: { flex: 1, minWidth: 0, gap: 4 },
  label: { color: color.muted, fontSize: 14 },
});
