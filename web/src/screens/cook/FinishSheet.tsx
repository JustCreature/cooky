import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { useServerNow } from "../../cooking/CookingContext";
import { elapsed, formatSeconds, type Session } from "../../cooking/timers";
import { color } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { blend, describeOrigin } from "../../ui/origin";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { dayKey } from "../../ui/time";
import { showError } from "../../ui/toast";
import { useChanged } from "../../ui/useChanged";
import { type Product, quantityOf, setStock, stocks } from "../fridge/products";
import { type Meal, meals } from "../macros/AddFoodSheet";
import { formatDate } from "../macros/stats";
import { mealOf } from "./meal";
import { totalKcal } from "./UsedCard";

interface FinishSheetProps {
  session: Session;
  estimate: number;
  /** The recipe stays as it is, but people can keep what they cooked as another one. */
  locked: boolean;
  /** The recipe has something in it that nobody can weigh, or that is not in the fridge. */
  incomplete: boolean;
  onClose: () => void;
}

/** Ends the session, logs the meal for both people, and then asks what ran out. */
export function FinishSheet({ onClose, ...props }: FinishSheetProps) {
  const { session } = props;
  const { data: products } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const [usedIds, setUsedIds] = useState<number[]>(); // kept from the moment of finishing, because then the session is gone
  const onFinished = () => {
    const ids = session.used.flatMap(({ product_id }) => product_id ?? []);
    // Products that were deleted while cooking have no stock to ask for.
    if (products?.some(({ id }) => ids.includes(id))) setUsedIds(ids);
    else onClose();
  };
  if (!usedIds) return <LogMeal {...props} onClose={onClose} onFinished={onFinished} />;
  return <RanOut products={products?.filter(({ id }) => usedIds.includes(id)) ?? []} onClose={onClose} />;
}

function LogMeal({ session, estimate, locked, incomplete, onClose, onFinished }: FinishSheetProps & { onFinished: () => void }) {
  const [chosen, setChosen] = useState<Meal>();
  const [percent, setPercent] = useState(50); // of the first person
  const [saveAs, setSaveAs] = useState("");
  const unsaved = useChanged({ chosen, percent });
  const [busy, setBusy] = useState(false);
  const now = useServerNow();
  const took = elapsed(session, now);
  const today = dayKey(new Date(now));
  const { date, meal: usual } = mealOf(new Date(session.started_at), new Date(now));
  const meal = chosen ?? usual;
  const total = totalKcal(session);
  const origin = blend(session.used);
  const eatable = session.used.length > 0 || incomplete;

  const finish = (log: boolean) => () => {
    setBusy(true);
    const body = { outcome: "completed" as const, meal: log ? { date, meal, person1_percent: percent } : undefined, save_as: saveAs.trim() || undefined };
    change("cooking recipes", api.POST("/api/cooking/finish", { body }))
      .then(onFinished)
      .catch((error: unknown) => {
        showError(error);
        setBusy(false);
      });
  };
  return (
    <Sheet title={`Finish ${session.recipe_title}`} unsaved={unsaved} onClose={onClose}>
      <Text style={styles.text}>{`Took ${formatSeconds(took)}${estimate > 0 ? `, estimated ${formatSeconds(estimate)}` : ""}`}</Text>
      {eatable ? (
        <>
          <Text style={styles.text}>{total > 0 ? `The dish has ${Math.round(total)} kcal. Who ate how much?` : nobodyKnows}</Text>
          {origin && total > 0 && <Text style={styles.muted}>{describeOrigin(origin)}</Text>}
          <Shares total={total} percent={percent} onChange={setPercent} />
          <Pills label="Meal" options={meals} value={meal} onChange={setChosen} />
          {date !== today && <Text style={styles.text}>{`Goes into the diary of ${formatDate(date, { weekday: "long", month: "short", day: "numeric" })}`}</Text>}
        </>
      ) : (
        <Text style={styles.text}>To log this meal, first add the products you used.</Text>
      )}
      {locked && (
        <>
          <Text style={styles.muted}>The recipe is locked and stays as it is. Did you cook it in another way? With a name, that becomes a new recipe.</Text>
          <Field aria-label="Name of the new recipe" placeholder="Name of the new recipe" value={saveAs} onChangeText={setSaveAs} />
        </>
      )}
      <View style={styles.actions}>
        <Button label="Only finish" name="Finish without logging" disabled={busy} onPress={finish(false)} />
        {eatable && <Button label="Finish & log meal" kind="primary" disabled={busy} onPress={finish(true)} />}
      </View>
    </Sheet>
  );
}

export const nobodyKnows = "Nobody knows the calories yet. Log the meal anyway, and they come as soon as the fridge knows what is missing. Who ate how much?";

interface SharesProps {
  total: number;
  /** Of the first person. The rest goes to the other one. */
  percent: number;
  onChange: (percent: number) => void;
}

/** Divides a dish between both people. */
export function Shares({ total, percent, onChange }: SharesProps) {
  const { data: people } = useData("macros", () => unwrap(api.GET("/api/household")));
  const [first, second] = [people?.[0]?.display_name ?? "Person 1", people?.[1]?.display_name ?? "Person 2"];
  const share = (part: number) => `${part}%${total > 0 ? ` (${Math.round((total * part) / 100)} kcal)` : ""}`;
  return (
    <>
      {/* Web only: a native build needs a slider component here. */}
      <input
        type="range"
        aria-label={`Share of ${first} in percent`}
        min={0}
        max={100}
        step={5}
        value={percent}
        onChange={(event) => onChange(Number(event.target.value))}
        style={{ width: "100%", height: 44, margin: 0, accentColor: color.accent }}
      />
      <View style={styles.row}>
        <Text style={styles.first}>{`${first} ${share(percent)}`}</Text>
        <Text style={styles.text}>{`${second} ${share(100 - percent)}`}</Text>
      </View>
    </>
  );
}

export function RanOut({ products, onClose }: { products: Product[]; onClose: () => void }) {
  return (
    <Sheet title="Is anything low or out?" onClose={onClose}>
      {products.some(({ quantity }) => quantity !== undefined) && <Text style={styles.muted}>The quantities already show what is left.</Text>}
      {products.map((product) => (
        <View key={product.id} style={styles.row}>
          <Text style={[styles.text, styles.name]}>{[product.name, quantityOf(product)].filter(Boolean).join(" · ")}</Text>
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
  muted: { color: color.muted, fontSize: 14 },
  first: { color: color.accent, fontSize: 16, fontWeight: "600" },
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 10 },
  name: { flex: 1, minWidth: 120 },
  actions: { flexDirection: "row", justifyContent: "flex-end", gap: 10 },
});
