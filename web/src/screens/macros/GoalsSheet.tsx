import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change } from "../../api/client";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { parseWhole } from "../../ui/numbers";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import { saveName } from "./NamesCard";
import type { Profile } from "./stats";

const kinds = [
  { value: "calories", label: "Calories" },
  { value: "macros", label: "Carbs, fat and protein" },
] as const;

const grams = [
  { key: "carbs", label: "Carbs g", kcal: 4 },
  { key: "fat", label: "Fat g", kcal: 9 },
  { key: "protein", label: "Protein g", kcal: 4 },
] as const;

export function GoalsSheet({ people, onClose }: { people: Profile[]; onClose: () => void }) {
  return (
    <Sheet title="Names and daily goals" onClose={onClose}>
      {people.map((person) => (
        <Goals key={person.person} profile={person} />
      ))}
    </Sheet>
  );
}

function Goals({ profile }: { profile: Profile }) {
  const { person, goals } = profile;
  const known = profile.has_name ? profile.display_name : "";
  const [name, setName] = useState(known);
  const [by, setBy] = useState(goals.by);
  const [kcal, setKcal] = useState(String(goals.kcal));
  const [amounts, setAmounts] = useState(() => ({ carbs: text(goals, "carbs"), fat: text(goals, "fat"), protein: text(goals, "protein") }));
  const [busy, run] = useBusy();
  const total = grams.reduce((sum, { key, kcal }) => sum + kcal * (parseWhole(amounts[key]) ?? 0), 0);

  const sameName = name.trim() === known;
  const sameGoals = by === goals.by && (by === "calories" ? parseWhole(kcal) === goals.kcal : grams.every(({ key }) => parseWhole(amounts[key]) === (goals[key] ?? 0)));
  const save = () =>
    run(async () => {
      const read = (value: string, label: string) => {
        const amount = parseWhole(value);
        if (amount === undefined) throw new Error(`${label}: enter a whole number`);
        return amount;
      };
      const body = { by, kcal: 0, carbs: 0, fat: 0, protein: 0 };
      if (!sameGoals) {
        if (by === "calories") body.kcal = read(kcal, "Kcal");
        else for (const { key, label } of grams) body[key] = read(amounts[key], label);
      }
      if (!sameName) await saveName(person, name);
      if (!sameGoals) await change("macros", api.PUT("/api/household/{person}/goals", { params: { path: { person } }, body }));
    });
  const saved = sameName && sameGoals;
  return (
    <View role="group" aria-label={`Goals of ${profile.display_name}`} style={styles.person}>
      <View style={styles.row}>
        <Field aria-label="Name" placeholder={profile.display_name} maxLength={40} value={name} onChangeText={setName} />
        <Button label={saved ? "Saved" : "Save"} name="Save goals" kind={saved ? "plain" : "primary"} disabled={saved || busy} onPress={save} />
      </View>
      <Pills label="Goal" options={kinds} value={by} onChange={setBy} />
      <View style={styles.row}>
        {by === "calories" ? (
          <Amount label="Kcal" value={kcal} onChange={setKcal} />
        ) : (
          grams.map(({ key, label }) => (
            <Amount key={key} label={label} value={amounts[key]} onChange={(value) => setAmounts({ ...amounts, [key]: value })} />
          ))
        )}
      </View>
      <Text style={styles.label}>{by === "calories" ? "Carbs, fat and protein are only counted." : `That is ${total} kcal a day.`}</Text>
    </View>
  );
}

/** The API leaves out 0 g. With a goal in calories, nobody has entered grams yet. */
const text = (goals: Profile["goals"], key: (typeof grams)[number]["key"]) => (goals.by === "macros" ? String(goals[key] ?? 0) : "");

function Amount({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  return (
    <View style={styles.goal}>
      <Text style={styles.label}>{label}</Text>
      <Field aria-label={label} placeholder="0" inputMode="numeric" value={value} onChangeText={onChange} />
    </View>
  );
}

const styles = StyleSheet.create({
  person: { gap: 10, paddingBottom: 12 },
  row: { flexDirection: "row", gap: 10 },
  goal: { flex: 1, minWidth: 0, gap: 4 },
  label: { color: color.muted, fontSize: 14 },
});
