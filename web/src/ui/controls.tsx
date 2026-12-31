import type { ReactNode, Ref } from "react";
import { Pressable, StyleSheet, Text, TextInput, type TextInputProps, View, type ViewInstance, type ViewStyle } from "react-native";

import { color, radius } from "../theme";
import { Icon, type IconName } from "./Icon";

export function Card({ style, children }: { style?: ViewStyle; children: ReactNode }) {
  return <View style={[styles.card, style]}>{children}</View>;
}

export function CardHeader({ icon, title, children }: { icon: IconName; title: string; children?: ReactNode }) {
  return (
    <View style={styles.header}>
      <Icon name={icon} color={color.accent} />
      <Text role="heading" style={styles.heading}>{title}</Text>
      {children}
    </View>
  );
}

interface ButtonProps {
  label: string;
  onPress: () => void;
  icon?: IconName;
  kind?: "primary" | "plain" | "danger";
  /** Read by screen readers instead of the label. */
  name?: string;
  disabled?: boolean;
  /** Something is switched on behind it. */
  active?: boolean;
  /** Lower, for a dialog that has to fit on the screen. */
  small?: boolean;
  /** Only for a button that opens something below it. */
  expanded?: boolean;
  ref?: Ref<ViewInstance>;
}

export function Button({ label, onPress, icon, kind = "plain", name, disabled = false, active = false, small = false, expanded, ref }: ButtonProps) {
  const tint = kind === "primary" ? color.onAccent : kind === "danger" ? color.red : active ? color.accent : color.text;
  return (
    <Pressable
      ref={ref}
      role="button"
      aria-label={name ?? label}
      aria-expanded={expanded}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [
        styles.button,
        kind === "primary" && styles.primary,
        active && styles.active,
        small && styles.low,
        (disabled || pressed) && styles.dimmed,
      ]}
    >
      {icon && <Icon name={icon} color={tint} size={18} />}
      {label !== "" && <Text style={[styles.buttonText, { color: tint }]}>{label}</Text>}
    </Pressable>
  );
}

export function Field(props: TextInputProps & { "aria-label": string }) {
  return <TextInput placeholderTextColor={color.muted} {...props} style={[styles.field, props.style]} />;
}

/** A field for a number, with its name above it. */
interface NumberFieldProps {
  label: string;
  value: string;
  /** What an empty field means. */
  placeholder?: string;
  /** Somebody should fill it in, for this reason. */
  missing?: string;
  /** Read by screen readers instead of a short label. */
  name?: string;
  /** Stands behind the number. */
  unit?: string;
  /** Lower and narrower, so that five of them fit into one line. */
  small?: boolean;
  onChange: (value: string) => void;
  onBlur?: () => void;
}

export function NumberField({ label, value, placeholder = "0", missing, name = label, unit, small = false, onChange, onBlur }: NumberFieldProps) {
  const marked = missing !== undefined && value.trim() === "";
  return (
    <View style={[styles.number, small && styles.narrow]}>
      <Text numberOfLines={small ? 1 : undefined} style={[styles.numberLabel, small && styles.smallLabel]}>{label}</Text>
      <View>
        <Field
          aria-label={name}
          placeholder={placeholder}
          inputMode="decimal"
          selectTextOnFocus // otherwise a "2" next to a "1" makes 21
          value={value}
          onChangeText={onChange}
          onBlur={onBlur}
          style={[small && styles.smallField, unit !== undefined && styles.beforeUnit, marked && styles.missing]}
        />
        {unit !== undefined && <Text aria-hidden style={styles.unit}>{unit}</Text>}
      </View>
      {marked && <Text style={styles.why}>{missing}</Text>}
    </View>
  );
}

export function Note({ children }: { children: ReactNode }) {
  return <Text style={styles.note}>{children}</Text>;
}

const styles = StyleSheet.create({
  number: { flex: 1, minWidth: 90, gap: 4 },
  numberLabel: { color: color.muted, fontSize: 14 },
  narrow: { minWidth: 0, gap: 3 },
  smallLabel: { fontSize: 13 },
  smallField: { minHeight: 40, paddingHorizontal: 9 },
  beforeUnit: { paddingRight: 30 },
  unit: { position: "absolute", right: 9, top: 0, bottom: 0, lineHeight: 40, color: color.muted, fontSize: 14, pointerEvents: "none" },
  missing: { borderColor: color.accent },
  why: { color: color.accent, fontSize: 14 },
  card: {
    padding: 16,
    gap: 8,
    backgroundColor: color.card,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.card,
  },
  header: { flexDirection: "row", alignItems: "center", gap: 10, minHeight: 44 },
  heading: { flex: 1, color: color.text, fontSize: 18, fontWeight: "700" },
  button: {
    minHeight: 44,
    minWidth: 44,
    paddingHorizontal: 14,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: 8,
    backgroundColor: color.control,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.control,
  },
  primary: { backgroundColor: color.accent, borderColor: color.accent },
  active: { backgroundColor: color.accentSoft, borderColor: color.accent },
  low: { minHeight: 38, paddingHorizontal: 12 },
  dimmed: { opacity: 0.5 },
  buttonText: { fontSize: 15, fontWeight: "600" },
  field: {
    flex: 1,
    minWidth: 0,
    minHeight: 44,
    paddingHorizontal: 12,
    color: color.text,
    fontSize: 16, // iPad Safari zooms into smaller inputs
    backgroundColor: "#11100f",
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.control,
  },
  note: { color: color.muted, fontSize: 15, paddingVertical: 8 },
});
