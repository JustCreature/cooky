import { Pressable, StyleSheet, Text, View } from "react-native";

import { color } from "../theme";

interface PillsProps<T extends string> {
  label: string;
  /** A tint is a colour like #22c55e. */
  options: readonly { value: T; label: string; tint?: string }[];
  value: T | undefined;
  onChange: (value: T) => void;
}

/** A row of choices of which one is selected. */
export function Pills<T extends string>({ label, options, value, onChange }: PillsProps<T>) {
  return (
    <View role="radiogroup" aria-label={label} style={styles.row}>
      {options.map((option) => {
        const selected = option.value === value;
        const tint = option.tint ?? color.accent;
        return (
          <Pressable
            key={option.value}
            role="radio"
            aria-label={option.label}
            aria-checked={selected}
            onPress={() => onChange(option.value)}
            // 29 is an opacity of 16 %, like color.accentSoft.
            style={[styles.pill, selected && { borderColor: tint, backgroundColor: `${tint}29` }]}
          >
            <Text style={[styles.text, selected && { color: tint }]}>{option.label}</Text>
          </Pressable>
        );
      })}
    </View>
  );
}

/** Options whose label is the value itself. */
export const plain = <T extends string>(values: readonly T[]) => values.map((value) => ({ value, label: value }));

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  pill: {
    minHeight: 40,
    paddingHorizontal: 12,
    justifyContent: "center",
    backgroundColor: color.control,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: 999,
  },
  text: { color: color.muted, fontSize: 14, fontWeight: "600" },
});
