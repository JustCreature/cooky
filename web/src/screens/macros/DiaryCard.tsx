import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, type Schemas } from "../../api/client";
import { color } from "../../theme";
import { Button, Card, Note } from "../../ui/controls";
import { describeOrigin } from "../../ui/origin";
import { showError } from "../../ui/toast";
import { type Meal, meals } from "./AddFoodSheet";
import { changeDiary } from "./diary";
import { DishParts } from "./DishLine";
import { EditEntrySheet } from "./EditEntrySheet";
import { atLeast } from "./receipt";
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

/** A tap on a dish shows what was in it; a tap on anything else corrects it. */
function Line({ entry, everyone, who }: { entry: Entry; everyone: Profile[]; who?: string }) {
  const [editing, setEditing] = useState(false);
  const [unfolded, setUnfolded] = useState(false);
  const dish = entry.dish_id !== undefined;
  const eater = everyone.find(({ person }) => person === entry.person)?.display_name ?? "";
  const grams = (value: number) => Math.round(value);
  const incomplete = atLeast(entry);
  const line = (
    <View style={styles.row}>
      <Pressable
        role="button"
        aria-label={dish ? `Parts of ${entry.name}` : `Edit ${entry.name}`}
        aria-expanded={dish ? unfolded : undefined}
        onPress={() => (dish ? setUnfolded(!unfolded) : setEditing(true))}
        style={styles.fill}
      >
        <Text style={styles.food}>
          {entry.name}
          {dish && <Text style={styles.arrow}>{unfolded ? "  ▲" : "  ▼"}</Text>}
        </Text>
        <Text style={styles.detail}>
          {[who, entry.amount, `C ${grams(entry.carbs)} F ${grams(entry.fat)} P ${grams(entry.protein)}`].filter(Boolean).join(" · ")}
        </Text>
        {incomplete && <Text style={styles.incomplete}>{incomplete}</Text>}
        <Text style={styles.detail}>{describeOrigin(entry)}</Text>
      </Pressable>
      <Text style={styles.kcal}>{Math.round(entry.kcal)}</Text>
      <Button
        label="✕"
        name={`Remove ${entry.name}`}
        onPress={() => {
          changeDiary(api.DELETE("/api/macros/diary/{id}", { params: { path: { id: entry.id } } })).catch(showError);
        }}
      />
      {editing && <EditEntrySheet entry={entry} people={everyone} onClose={() => setEditing(false)} />}
    </View>
  );
  if (!unfolded || !dish) return line;
  return (
    <>
      {line}
      <DishParts entry={entry} eater={eater} onEdit={() => setEditing(true)} />
    </>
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
  incomplete: { color: color.accent, fontSize: 13 },
  arrow: { color: color.accent, fontSize: 12 },
  kcal: { color: color.text, fontSize: 16, fontWeight: "600", fontVariant: ["tabular-nums"] },
});
