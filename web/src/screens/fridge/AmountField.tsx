import { type ReactNode, useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { color } from "../../theme";
import { Field } from "../../ui/controls";
import { parseAmount } from "../../ui/numbers";
import { Pills } from "../../ui/Pills";
import type { Product } from "./products";
import { meaningOf, type Measure, measuresOf } from "./quantity";

const labels: Record<Measure, string> = { g: "g", ml: "ml", pcs: "Pieces", pack: "Packages" };

/** An amount of a product that somebody types, in a unit that the product knows. It begins with what there was before, and again for another product. */
export function useAmount(product: Product | undefined, before?: { text: string; unit: Measure }) {
  const [typed, setText] = useState<string>();
  const [chosen, setUnit] = useState<Measure>();
  const [id, setId] = useState(product?.id);
  if (id !== product?.id) {
    setId(product?.id);
    setText(undefined);
    setUnit(undefined);
  }
  const units = product ? measuresOf(product) : [];
  const text = typed ?? before?.text ?? "";
  const unit = units.find((known) => known === (chosen ?? before?.unit)) ?? product?.default_unit ?? "g";
  return { text, setText, unit, setUnit, units, value: parseAmount(text) };
}

interface AmountFieldProps {
  product: Product;
  amount: ReturnType<typeof useAmount>;
  autoFocus?: boolean;
  onSubmit?: () => void;
  /** The button that saves it. */
  children?: ReactNode;
}

/** Asks how much of a product it is, and says what that means before anybody saves it. */
export function AmountField({ product, amount, autoFocus, onSubmit, children }: AmountFieldProps) {
  const { text, setText, unit, setUnit, units, value } = amount;
  return (
    <>
      <View style={styles.row}>
        <Field
          aria-label="Amount"
          placeholder={`Amount in ${unit === "pack" ? "packages" : unit}`}
          inputMode="decimal"
          value={text}
          onChangeText={setText}
          onSubmitEditing={onSubmit}
          autoFocus={autoFocus}
          style={styles.field}
        />
        {units.length > 1 && <Pills label="Unit" options={units.map((option) => ({ value: option, label: labels[option] }))} value={unit} onChange={setUnit} />}
        {children}
      </View>
      {value !== undefined && value > 0 && <Text style={styles.meaning}>{meaningOf(product, value, unit)}</Text>}
    </>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 10 },
  field: { minWidth: 120 },
  meaning: { color: color.accent, fontSize: 15 },
});
