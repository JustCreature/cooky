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
      {options.map((option) => (
        <Pill key={option.value} role="radio" {...option} selected={option.value === value} onPress={() => onChange(option.value)} />
      ))}
    </View>
  );
}

interface TogglesProps {
  label: string;
  options: readonly { id: number; title: string }[];
  chosen: number[];
  onChange: (chosen: number[]) => void;
}

/** A row of choices of which any number can be selected. */
export function Toggles({ label, options, chosen, onChange }: TogglesProps) {
  return (
    <View role="group" aria-label={label} style={styles.row}>
      {options.map(({ id, title }) => {
        const selected = chosen.includes(id);
        const toggle = () => onChange(selected ? chosen.filter((other) => other !== id) : [...chosen, id]);
        return <Pill key={id} role="checkbox" label={title} selected={selected} onPress={toggle} />;
      })}
    </View>
  );
}

interface PillProps {
  role: "radio" | "checkbox";
  label: string;
  tint?: string;
  selected: boolean;
  onPress: () => void;
}

function Pill({ role, label, tint = color.accent, selected, onPress }: PillProps) {
  return (
    <Pressable
      role={role}
      aria-label={label}
      aria-checked={selected}
      onPress={onPress}
      // 29 is an opacity of 16 %, like color.accentSoft.
      style={[styles.pill, selected && { borderColor: tint, backgroundColor: `${tint}29` }]}
    >
      <Text numberOfLines={1} style={[styles.text, selected && { color: tint }]}>{label}</Text>
    </Pressable>
  );
}

/** Options whose label is the value itself. */
export const plain = <T extends string>(values: readonly T[]) => values.map((value) => ({ value, label: value }));

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  pill: {
    maxWidth: "100%",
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
