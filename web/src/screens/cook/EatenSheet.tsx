import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { useServerNow } from "../../cooking/CookingContext";
import { color } from "../../theme";
import { Button } from "../../ui/controls";
import { describeOrigin } from "../../ui/origin";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { showToast } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";
import { useChanged } from "../../ui/useChanged";
import { type Meal, meals } from "../macros/AddFoodSheet";
import { nobodyKnows, RanOut, Shares } from "./FinishSheet";
import { everywhere, type Improvised, kcalOf, shareOf } from "./improvised";
import { mealOf } from "./meal";

/** Pauses an improvisation, asks who has eaten how much of it, and then what ran out. */
export function EatenSheet({ dish, onClose }: { dish: Improvised; onClose: () => void }) {
  const { id, title, cooking_since, eaten, nutrition, unknown, ingredients } = dish;
  const { data: products } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const now = new Date(useServerNow());
  const usual = mealOf(cooking_since === undefined ? now : new Date(cooking_since), now);
  const [chosen, setChosen] = useState<Meal>();
  const [percent, setPercent] = useState(() => (eaten.length === 0 ? 50 : shareOf("person1", eaten)));
  const unsaved = useChanged({ chosen, percent });
  const [finished, setFinished] = useState(false);
  const [busy, run] = useBusy();
  const cooking = cooking_since !== undefined;
  const logged = eaten.length > 0;
  const eatable = ingredients.some(({ amount }) => amount > 0);
  const { date, meal } = eaten[0] ?? usual;
  const used = products?.filter((product) => ingredients.some(({ product_id }) => product_id === product.id)) ?? [];

  const finish = (log: boolean) => async () => {
    const body = { meal: log ? { date, meal: chosen ?? meal, person1_percent: percent } : undefined };
    await change(everywhere, api.POST("/api/improvisations/{id}/finish", { params: { path: { id } }, body }));
    if (cooking) showToast("Paused. You can go on with it at any time.");
    if (cooking && used.length > 0) setFinished(true);
    else onClose();
  };
  if (finished) return <RanOut products={used} onClose={onClose} />;
  return (
    <Sheet title={cooking ? `Finish ${title}` : `Who ate ${title}?`} unsaved={unsaved} onClose={onClose}>
      {eatable ? (
        <>
          <Text style={styles.text}>{nutrition.kcal > 0 ? `The dish has ${kcalOf(nutrition.kcal, unknown)}. Who ate how much?` : nobodyKnows}</Text>
          {nutrition.kcal > 0 && <Text style={styles.muted}>{describeOrigin(nutrition)}</Text>}
          <Shares total={nutrition.kcal} percent={percent} onChange={setPercent} />
          <Pills label="Meal" options={meals} value={chosen ?? meal} onChange={setChosen} />
          {logged && <Text style={styles.muted}>It is in the diary already, which follows when you change the dish.</Text>}
        </>
      ) : (
        <Text style={styles.text}>{`Nobody knows the calories yet${unknown.length > 0 ? `. How much is in it of ${unknown.join(", ")}?` : "."}`}</Text>
      )}
      <Text style={styles.muted}>Nothing gets lost: you can go on with this dish, correct it, and write its recipe at any time.</Text>
      <View style={styles.actions}>
        {cooking && <Button label={logged ? "Only finish" : "Nothing eaten yet"} name="Finish without logging" disabled={busy} onPress={() => run(finish(false))} />}
        {eatable && <Button label={cooking ? "Finish & log meal" : "Log meal"} kind="primary" disabled={busy} onPress={() => run(finish(true))} />}
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  text: { color: color.text, fontSize: 16 },
  muted: { color: color.muted, fontSize: 14 },
  actions: { flexDirection: "row", flexWrap: "wrap", justifyContent: "flex-end", gap: 10 },
});
