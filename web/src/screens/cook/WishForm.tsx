import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change } from "../../api/client";
import { open } from "../../shell/tabs";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { showError } from "../../ui/toast";

/** Turns a wish such as "ramen with tofu" into a recipe. */
export function WishForm() {
  const [wish, setWish] = useState("");
  const [busy, setBusy] = useState(false);
  const create = async () => {
    if (busy || wish.trim().length < 2) return;
    setBusy(true);
    try {
      const recipe = await change("recipes", api.POST("/api/recipes/generate", { body: { wish } }));
      open("cook", recipe.id);
    } catch (error) {
      showError(error);
      setBusy(false);
    }
  };
  const submit = () => void create();
  return (
    <View style={styles.form}>
      <View style={styles.row}>
        <Field
          aria-label="What do you want to cook?"
          placeholder="What do you want to cook?"
          value={wish}
          onChangeText={setWish}
          onSubmitEditing={submit}
          editable={!busy}
        />
        <Button label="Create recipe" icon="sparkles" kind="primary" disabled={busy || wish.trim().length < 2} onPress={submit} />
      </View>
      {busy && (
        <Text role="status" aria-label="Recipe progress" style={styles.hint}>
          Gemini is writing the recipe. This can take a minute; it will appear in the list even if you leave.
        </Text>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  form: { gap: 8 },
  row: { flexDirection: "row", gap: 8 },
  hint: { color: color.muted, fontSize: 15 },
});
