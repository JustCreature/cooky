import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas } from "../../api/client";
import { color } from "../../theme";
import { Button, Card, Note } from "../../ui/controls";
import { describeOrigin } from "../../ui/origin";
import { showError } from "../../ui/toast";
import { type Meal, meals } from "./AddFoodSheet";
import { EditEntrySheet } from "./EditEntrySheet";
import { formatDate, type Profile, sum } from "./stats";

type Entry = Schemas["MacroEntry"];

interface DiaryCardProps {
  date: string;
  /** Whose food is shown. */
  people: Profile[];
  everyone: Profile[];
  entries: Entry[];
  onAdd: (meal: Meal) => void;
}

export function DiaryCard({ date, people, everyone, entries, onAdd }: DiaryCardProps) {
  const names = new Map(people.map(({ person, display_name }) => [person, display_name]));
  return (
    <Card>
      <Text role="heading" style={styles.title}>{`Diary · ${formatDate(date, { weekday: "long", month: "short", day: "numeric" })}`}</Text>
      {meals.map(({ value, label }) => {
        const eaten = entries.filter((entry) => entry.meal === value && names.has(entry.person));
        return (
          <View key={value} role="group" aria-label={label} style={styles.meal}>
            <View style={styles.row}>
              <Text style={styles.name}>{label}</Text>
              {eaten.length > 0 && <Text style={styles.detail}>{Math.round(sum(eaten).kcal)} kcal</Text>}
              <Button label="+ Add" name={`Add food to ${label}`} onPress={() => onAdd(value)} />
            </View>
            {eaten.map((entry) => (
              <Line key={entry.id} entry={entry} everyone={everyone} who={people.length > 1 ? names.get(entry.person) : undefined} />
            ))}
          </View>
        );
      })}
      {entries.length === 0 && <Note>Nothing logged on this day</Note>}
    </Card>
  );
}

function Line({ entry, everyone, who }: { entry: Entry; everyone: Profile[]; who?: string }) {
  const [editing, setEditing] = useState(false);
  const grams = (value: number) => Math.round(value);
  return (
    <View style={styles.row}>
      <Pressable role="button" aria-label={`Edit ${entry.name}`} onPress={() => setEditing(true)} style={styles.fill}>
        <Text style={styles.food}>{entry.name}</Text>
        <Text style={styles.detail}>
          {[who, entry.amount, `C ${grams(entry.carbs)} F ${grams(entry.fat)} P ${grams(entry.protein)}`].filter(Boolean).join(" · ")}
        </Text>
        <Text style={styles.detail}>{describeOrigin(entry)}</Text>
      </Pressable>
      <Text style={styles.kcal}>{Math.round(entry.kcal)}</Text>
      <Button
        label="✕"
        name={`Remove ${entry.name}`}
        onPress={() => {
          change("macros", api.DELETE("/api/macros/diary/{id}", { params: { path: { id: entry.id } } })).catch(showError);
        }}
      />
      {editing && <EditEntrySheet entry={entry} people={everyone} onClose={() => setEditing(false)} />}
    </View>
  );
}

const styles = StyleSheet.create({
  title: { color: color.text, fontSize: 18, fontWeight: "700" },
  meal: { gap: 4, paddingVertical: 8, borderTopWidth: 1, borderColor: color.border },
  row: { flexDirection: "row", alignItems: "center", gap: 10, minHeight: 44 },
  name: { flex: 1, color: color.accent, fontSize: 16, fontWeight: "700" },
  fill: { flex: 1, minWidth: 0 },
  food: { color: color.text, fontSize: 16 },
  detail: { color: color.muted, fontSize: 13 },
  kcal: { color: color.text, fontSize: 16, fontWeight: "600", fontVariant: ["tabular-nums"] },
});
