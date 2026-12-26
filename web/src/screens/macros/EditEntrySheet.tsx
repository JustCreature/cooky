import { useState } from "react";
import { StyleSheet, Text } from "react-native";

import { api, change, type Schemas } from "../../api/client";
import { color } from "../../theme";
import { describeOrigin } from "../../ui/origin";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { useBusy } from "../../ui/useBusy";
import { ByHand, meals } from "./AddFoodSheet";

/** Corrects what the diary says about one food. */
export function EditEntrySheet({ entry, onClose }: { entry: Schemas["MacroEntry"]; onClose: () => void }) {
  const [meal, setMeal] = useState(entry.meal);
  const [, run] = useBusy();
  return (
    <Sheet title="Edit food" onClose={onClose}>
      <Pills label="Meal" options={meals} value={meal} onChange={setMeal} />
      <Text style={styles.text}>{["What was eaten, not per 100 g", entry.amount, describeOrigin(entry)].filter(Boolean).join(" · ")}</Text>
      <ByHand
        label="Save"
        entry={entry}
        onSave={(food) =>
          run(async () => {
            const { name, macros } = food();
            const typed = (["kcal", "carbs", "fat", "protein"] as const).some((key) => macros[key] !== Math.round(entry[key] * 10) / 10);
            const body = { meal, name, macros: typed ? macros : undefined }; // the form shows rounded numbers
            await change("macros", api.PATCH("/api/macros/diary/{id}", { params: { path: { id: entry.id } }, body }));
            onClose();
          })
        }
      />
    </Sheet>
  );
}

const styles = StyleSheet.create({ text: { color: color.muted, fontSize: 14 } });
