import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { useServerNow } from "../../cooking/CookingContext";
import { elapsed, formatSeconds, type Session } from "../../cooking/timers";
import { color } from "../../theme";
import { Button } from "../../ui/controls";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { dayKey } from "../../ui/time";
import { showError } from "../../ui/toast";
import { setStock, stocks } from "../fridge/products";
import { type Meal, meals } from "../macros/AddFoodSheet";
import { totalKcal } from "./UsedCard";

interface FinishSheetProps {
  session: Session;
  estimate: number;
  onClose: () => void;
}

/** Ends the session, logs the meal for both people, and then asks what ran out. */
export function FinishSheet({ session, estimate, onClose }: FinishSheetProps) {
  const [finished, setFinished] = useState(false);
  return finished ? (
    <RanOut session={session} onClose={onClose} />
  ) : (
    <LogMeal session={session} estimate={estimate} onClose={onClose} onFinished={() => (session.used.length > 0 ? setFinished(true) : onClose())} />
  );
}

function mealNow(): Meal {
  const hour = new Date().getHours();
  if (hour < 11) return "breakfast";
  return hour < 16 ? "lunch" : "dinner";
}

function LogMeal({ session, estimate, onClose, onFinished }: FinishSheetProps & { onFinished: () => void }) {
  const { data: people } = useData("macros", () => unwrap(api.GET("/api/household")));
  const [meal, setMeal] = useState(mealNow);
  const [mine, setMine] = useState(50);
  const [busy, setBusy] = useState(false);
  const took = elapsed(session, useServerNow());
  const total = totalKcal(session);
  const [me, partner] = [people?.[0]?.display_name ?? "You", people?.[1]?.display_name ?? "Wife"];
  const share = (percent: number) => `${percent}% (${Math.round((total * percent) / 100)} kcal)`;

  const finish = (log: boolean) => () => {
    setBusy(true);
    const body = { outcome: "completed" as const, meal: log ? { date: dayKey(new Date()), meal, me_percent: mine } : undefined };
    change("cooking", api.POST("/api/cooking/finish", { body }))
      .then(onFinished)
      .catch((error: unknown) => {
        showError(error);
        setBusy(false);
      });
  };
  return (
    <Sheet title={`Finish ${session.recipe_title}`} onClose={onClose}>
      <Text style={styles.text}>{`Took ${formatSeconds(took)}${estimate > 0 ? `, estimated ${formatSeconds(estimate)}` : ""}`}</Text>
      {total > 0 ? (
        <>
          <Text style={styles.text}>{`The dish has ${Math.round(total)} kcal. Who ate how much?`}</Text>
          {/* Web only: a native build needs a slider component here. */}
          <input
            type="range"
            aria-label={`Share of ${me} in percent`}
            min={0}
            max={100}
            step={5}
            value={mine}
            onChange={(event) => setMine(Number(event.target.value))}
            style={{ width: "100%", height: 44, margin: 0, accentColor: color.accent }}
          />
          <View style={styles.row}>
            <Text style={styles.mine}>{`${me} ${share(mine)}`}</Text>
            <Text style={styles.text}>{`${partner} ${share(100 - mine)}`}</Text>
          </View>
          <Pills label="Meal" options={meals} value={meal} onChange={setMeal} />
        </>
      ) : (
        <Text style={styles.text}>To log this meal, first add the products you used.</Text>
      )}
      <View style={styles.actions}>
        <Button label="Only finish" name="Finish without logging" disabled={busy} onPress={finish(false)} />
        {total > 0 && <Button label="Finish & log meal" kind="primary" disabled={busy} onPress={finish(true)} />}
      </View>
    </Sheet>
  );
}

function RanOut({ session, onClose }: { session: Session; onClose: () => void }) {
  const { data: products } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const used = products?.filter((product) => session.used.some(({ product_id }) => product_id === product.id));
  return (
    <Sheet title="Is anything low or out?" onClose={onClose}>
      {used?.map((product) => (
        <View key={product.id} style={styles.row}>
          <Text style={[styles.text, styles.name]}>{product.name}</Text>
          <Pills label={`Stock of ${product.name}`} options={stocks} value={product.stock_status} onChange={(value) => setStock(product, value)} />
        </View>
      ))}
      <View style={styles.actions}>
        <Button label="Done" kind="primary" onPress={onClose} />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  text: { color: color.text, fontSize: 16 },
  mine: { color: color.accent, fontSize: 16, fontWeight: "600" },
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 10 },
  name: { flex: 1, minWidth: 120 },
  actions: { flexDirection: "row", justifyContent: "flex-end", gap: 10 },
});
