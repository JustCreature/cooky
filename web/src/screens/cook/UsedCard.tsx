import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import type { Session } from "../../cooking/timers";
import { color } from "../../theme";
import { Chooser } from "../../ui/Chooser";
import { Button, Card, CardHeader, Field, Note } from "../../ui/controls";
import { Estimated } from "../../ui/Estimated";
import { readAmount } from "../../ui/numbers";
import { blend, describeOrigin } from "../../ui/origin";
import { Sheet } from "../../ui/Sheet";
import { showError } from "../../ui/toast";
import { AmountField, useAmount } from "../fridge/AmountField";
import { per100, type Product } from "../fridge/products";
import { gramsOf, type Measure, measuresOf } from "../fridge/quantity";

type Used = Session["used"][number];

export const totalKcal = (session: Session) => session.used.reduce((sum, { kcal }) => sum + kcal, 0);

/** What really went into the dish. It starts with the amounts of the recipe. */
export function UsedCard({ session }: { session: Session }) {
  const { data: products } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const [adding, setAdding] = useState(false);
  const origin = blend(session.used);
  return (
    <Card>
      <CardHeader icon="scale" title="Used products">
        <Button label="+" name="Add used product" onPress={() => setAdding(true)} />
      </CardHeader>
      {session.used.length === 0 && <Note>Add products from the fridge to log this meal</Note>}
      {session.used.map((used) => (
        <Line key={used.id} used={used} product={products?.find(({ id }) => id === used.product_id)} />
      ))}
      {session.used.length > 0 && <Text style={styles.detail}>{`Total ${Math.round(totalKcal(session))} kcal`}</Text>}
      {origin && totalKcal(session) > 0 && <Text style={styles.detail}>{describeOrigin(origin)}</Text>}
      {adding && <AddUsed products={products} onClose={() => setAdding(false)} />}
    </Card>
  );
}

/** A tap on the unit shows the same amount in pieces or packages, when the product knows them. */
function Line({ used, product }: { used: Used; product?: Product }) {
  const [text, setText] = useState<string>(); // undefined while nobody is typing
  const [chosen, setUnit] = useState<Measure>("g");
  const units = product ? measuresOf(product) : [];
  const unit = units.includes(chosen) ? chosen : units.find((known) => known === "ml") ?? "g";
  const one = (product && gramsOf(product, 1, unit)) ?? 1;
  const params = { path: { id: used.id } };
  const save = async () => {
    setText(undefined); // also after a mistake: the amount that still counts comes back
    const amount = readAmount(text ?? "", used.name);
    if (amount === 0) throw new Error(`Tap ✕ if ${used.name} was not used`);
    if (amount === undefined || amount * one === used.grams) return;
    const grams = amount * one;
    await change("cooking", api.PATCH("/api/cooking/used/{id}", { params, body: { grams, only_this_time: true } }));
  };
  const onSave = () => {
    save().catch(showError);
  };
  return (
    <>
      <View style={styles.row}>
        <Text style={styles.name}>{used.name}</Text>
        {used.is_estimated && <Estimated name={used.name} />}
      </View>
      <View style={styles.row}>
        <View style={styles.fill}>
          {used.source !== "shopping" && <Text style={styles.detail}>{`${Math.round(used.kcal)} kcal`}</Text>}
          <Text style={styles.detail}>{describeOrigin(used)}</Text>
        </View>
        <Field
          aria-label={`${unit === "g" ? "Grams" : "Amount"} of ${used.name}`}
          inputMode="decimal"
          value={text ?? String(Math.round((used.grams / one) * 10) / 10)}
          onChangeText={setText}
          onBlur={onSave}
          onSubmitEditing={onSave}
          style={styles.grams}
        />
        {units.length > 1 ? (
          <Button label={unit} name={`Unit of ${used.name}: ${unit}`} onPress={() => setUnit(units[(units.indexOf(unit) + 1) % units.length] ?? "g")} />
        ) : (
          <Text style={styles.detail}>{unit}</Text>
        )}
        <Button
          label="✕"
          name={`Remove ${used.name}`}
          onPress={() => {
            change("cooking", api.DELETE("/api/cooking/used/{id}", { params: { ...params, query: { only_this_time: true } } })).catch(showError);
          }}
        />
      </View>
    </>
  );
}

function AddUsed({ products, onClose }: { products?: Product[]; onClose: () => void }) {
  const [id, setId] = useState<number>();
  const product = products?.find((candidate) => candidate.id === id);
  const amount = useAmount(product);
  const { value, unit } = amount;
  const add = () => {
    if (!product || !value) return;
    change("cooking", api.POST("/api/cooking/used", { body: { product_id: product.id, amount: value, unit, only_this_time: true } }))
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
        <AmountField key={product.id} product={product} amount={amount} onSubmit={add} autoFocus>
          <Button label="Add" name="Save used product" kind="primary" disabled={!value} onPress={add} />
        </AmountField>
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
