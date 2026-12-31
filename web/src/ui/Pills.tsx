import { Pressable, StyleSheet, Text, View } from "react-native";

import { color } from "../theme";
import { Icon } from "./Icon";

interface PillsProps<T extends string> {
  label: string;
  /** A tint is a colour like #22c55e. */
  options: readonly { value: T; label: string; tint?: string }[];
  value: T | undefined;
  onChange: (value: T) => void;
  /** Smaller, and in one line. */
  small?: boolean;
}

/** A row of choices of which one is selected. */
export function Pills<T extends string>({ label, options, value, onChange, small }: PillsProps<T>) {
  return (
    <View role="radiogroup" aria-label={label} style={[styles.row, small && styles.line]}>
      {options.map((option) => (
        <Pill key={option.value} role="radio" {...option} small={small} selected={option.value === value} onPress={() => onChange(option.value)} />
      ))}
    </View>
  );
}

interface TogglesProps<T extends string | number> {
  label: string;
  options: readonly { id: T; title: string; tint?: string }[];
  chosen: T[];
  onChange: (chosen: T[]) => void;
  /** Smaller, and in one line. */
  small?: boolean;
}

/** Forgets the choices of a row, so that everything is shown. It is always there, so that nothing moves when somebody chooses something. */
export function ClearToggles({ name, disabled, onPress }: { name: string; disabled: boolean; onPress: () => void }) {
  return (
    <Pressable role="button" aria-label={name} disabled={disabled} onPress={onPress} style={[styles.clear, disabled && styles.faint]}>
      <Icon name="close" color={color.muted} size={16} />
    </Pressable>
  );
}

/** A row of choices of which any number can be selected. */
export function Toggles<T extends string | number>({ label, options, chosen, onChange, small }: TogglesProps<T>) {
  return (
    <View role="group" aria-label={label} style={[styles.row, small && styles.line]}>
      {options.map(({ id, title, tint }) => {
        const selected = chosen.includes(id);
        const toggle = () => onChange(selected ? chosen.filter((other) => other !== id) : [...chosen, id]);
        return <Pill key={id} role="checkbox" label={title} tint={tint} selected={selected} small={small} onPress={toggle} />;
      })}
    </View>
  );
}

interface PillProps {
  role: "radio" | "checkbox";
  label: string;
  tint?: string;
  selected: boolean;
  small?: boolean;
  onPress: () => void;
}

function Pill({ role, label, tint = color.accent, selected, small, onPress }: PillProps) {
  return (
    <Pressable
      role={role}
      aria-label={label}
      aria-checked={selected}
      onPress={onPress}
      // 29 is an opacity of 16 %, like color.accentSoft.
      style={[styles.pill, small && styles.small, selected && { borderColor: tint, backgroundColor: `${tint}29` }]}
    >
      <Text numberOfLines={1} style={[styles.text, small && styles.smallText, selected && { color: tint }]}>{label}</Text>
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
  line: { flexWrap: "nowrap", gap: 4 },
  small: { minWidth: 40, minHeight: 36, alignItems: "center", paddingHorizontal: 9 },
  smallText: { fontSize: 13 },
  clear: { width: 28, height: 36, alignItems: "center", justifyContent: "center" },
  faint: { opacity: 0.35 },
});
