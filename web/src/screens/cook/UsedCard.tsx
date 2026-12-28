import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import type { Session } from "../../cooking/timers";
import { color } from "../../theme";
import { Chooser } from "../../ui/Chooser";
import { Button, Card, CardHeader, Field, Note } from "../../ui/controls";
import { parseAmount, readAmount } from "../../ui/numbers";
import { blend, describeOrigin } from "../../ui/origin";
import { Sheet } from "../../ui/Sheet";
import { showError } from "../../ui/toast";
import { per100 } from "../fridge/products";

type Used = Session["used"][number];

export const totalKcal = (session: Session) => session.used.reduce((sum, { kcal }) => sum + kcal, 0);

/** What really went into the dish. It starts with the amounts of the recipe. */
export function UsedCard({ session }: { session: Session }) {
  const [adding, setAdding] = useState(false);
  const origin = blend(session.used);
  return (
    <Card>
      <CardHeader icon="scale" title="Used products">
        <Button label="+" name="Add used product" onPress={() => setAdding(true)} />
      </CardHeader>
      {session.used.length === 0 && <Note>Add products from the fridge to log this meal</Note>}
      {session.used.map((used) => (
        <Line key={used.id} used={used} />
      ))}
      {session.used.length > 0 && <Text style={styles.detail}>{`Total ${Math.round(totalKcal(session))} kcal`}</Text>}
      {origin && totalKcal(session) > 0 && <Text style={styles.detail}>{describeOrigin(origin)}</Text>}
      {adding && <AddUsed onClose={() => setAdding(false)} />}
    </Card>
  );
}

function Line({ used }: { used: Used }) {
  const [text, setText] = useState<string>(); // undefined while nobody is typing
  const params = { path: { id: used.id } };
  const save = async () => {
    setText(undefined); // also after a mistake: the amount that still counts comes back
    const grams = readAmount(text ?? "", used.name);
    if (grams === 0) throw new Error(`Tap ✕ if ${used.name} was not used`);
    if (grams === undefined || grams === used.grams) return;
    await change("cooking", api.PATCH("/api/cooking/used/{id}", { params, body: { grams, only_this_time: true } }));
  };
  const onSave = () => {
    save().catch(showError);
  };
  return (
    <View style={styles.row}>
      <View style={styles.fill}>
        <Text style={styles.name}>{used.name}</Text>
        {used.source !== "shopping" && <Text style={styles.detail}>{`${Math.round(used.kcal)} kcal`}</Text>}
        <Text style={styles.detail}>{describeOrigin(used)}</Text>
      </View>
      <Field
        aria-label={`Grams of ${used.name}`}
        inputMode="decimal"
        value={text ?? String(Math.round(used.grams * 10) / 10)}
        onChangeText={setText}
        onBlur={onSave}
        onSubmitEditing={onSave}
        style={styles.grams}
      />
      <Text style={styles.detail}>g</Text>
      <Button
        label="✕"
        name={`Remove ${used.name}`}
        onPress={() => {
          change("cooking", api.DELETE("/api/cooking/used/{id}", { params: { ...params, query: { only_this_time: true } } })).catch(showError);
        }}
      />
    </View>
  );
}

function AddUsed({ onClose }: { onClose: () => void }) {
  const { data: products } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const [id, setId] = useState<number>();
  const [amount, setAmount] = useState("");
  const product = products?.find((candidate) => candidate.id === id);
  const value = parseAmount(amount);
  const add = () => {
    if (!product || !value) return;
    change("cooking", api.POST("/api/cooking/used", { body: { product_id: product.id, amount: value, unit: product.default_unit, only_this_time: true } }))
      .then(onClose)
      .catch(showError);
  };
  return (
    <Sheet title="Add a used product" onClose={onClose}>
      <Chooser
        label="Search the fridge"
        empty="The fridge is empty"
        options={products?.map((option) => ({ id: option.id, name: option.name, detail: per100(option) }))}
        selected={id}
        onSelect={setId}
      />
      {product && (
        <View style={styles.row}>
          <Field
            key={product.id}
            aria-label="Amount"
            placeholder={`Amount in ${product.default_unit}`}
            inputMode="decimal"
            value={amount}
            onChangeText={setAmount}
            onSubmitEditing={add}
            autoFocus
          />
          <Button label="Add" name="Save used product" kind="primary" disabled={!value} onPress={add} />
        </View>
      )}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", alignItems: "center", gap: 6 },
  fill: { flex: 1, minWidth: 0 },
  name: { color: color.text, fontSize: 15 },
  detail: { color: color.muted, fontSize: 13 },
  grams: { flexGrow: 0, flexShrink: 0, flexBasis: 62, paddingHorizontal: 8, textAlign: "right" },
});
