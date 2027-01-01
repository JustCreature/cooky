import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change } from "../../api/client";
import { useCooking } from "../../cooking/CookingContext";
import { open } from "../../shell/tabs";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { Toggles } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { showToast } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";
import { everywhere, type Improvised } from "./improvised";

/** Makes two dishes of an improvisation, or one of two. */
export function SplitSheet({ dish, onClose }: { dish: Improvised; onClose: () => void }) {
  const { id, title } = dish;
  const others = useCooking().improvisations.filter((other) => other.id !== id);
  const [name, setName] = useState("");
  const [rest, setRest] = useState(title);
  const [ingredients, setIngredients] = useState<number[]>([]);
  const [notes, setNotes] = useState<number[]>([]);
  const [busy, run] = useBusy();
  const params = { path: { id } };
  const split = async () => {
    if (name.trim() === "") throw new Error("Give the new dish a name");
    const made = await change(everywhere, api.POST("/api/improvisations/{id}/split", { params, body: { title: name, rest_title: rest.trim() || undefined, ingredient_ids: ingredients, note_ids: notes } }));
    showToast(`${made.title} is a dish of its own now.`);
    onClose();
    open("cook", made.id);
  };
  const merge = async (other: { id: number; title: string }) => {
    if (!window.confirm(`Put all of ${other.title} into ${title}?`)) return;
    await change(everywhere, api.POST("/api/improvisations/{id}/merge", { params, body: { other_id: other.id } }));
    showToast(`${other.title} is a part of ${title} now.`);
    onClose();
  };
  return (
    <Sheet title="Split or merge" unsaved={ingredients.length + notes.length > 0} onClose={onClose}>
      <Text style={styles.text}>What is a dish of its own?</Text>
      <Toggles label="Ingredients of the new dish" options={dish.ingredients.map((item) => ({ id: item.id ?? 0, title: item.name }))} chosen={ingredients} onChange={setIngredients} />
      <Toggles label="Notes of the new dish" options={dish.notes.map(({ id, text }) => ({ id, title: text }))} chosen={notes} onChange={setNotes} />
      <Field aria-label="Name of the new dish" placeholder="Name of the new dish, such as Greek salad" value={name} onChangeText={setName} style={styles.name} />
      <Text style={styles.text}>And what stays is called</Text>
      <View style={styles.row}>
        <Field aria-label="Name of what stays" value={rest} onChangeText={setRest} />
        <Button label="Split" name="Split it off" kind="primary" disabled={busy || ingredients.length + notes.length === 0} onPress={() => run(split)} />
      </View>
      {others.length > 0 && (
        <>
          <Text style={styles.text}>{`Or does another dish belong to ${title}?`}</Text>
          <View style={styles.row}>
            {others.map((other) => (
              <Button key={other.id} label={other.title} name={`Merge with ${other.title}`} disabled={busy} onPress={() => run(() => merge(other))} />
            ))}
          </View>
        </>
      )}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  text: { color: color.text, fontSize: 16 },
  name: { flexBasis: "auto" },
  row: { flexDirection: "row", flexWrap: "wrap", gap: 8 },
});
