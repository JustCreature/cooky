import { StyleSheet, Text, View } from "react-native";
import Svg, { Circle } from "react-native-svg";

import type { Schemas } from "../../api/client";
import { color } from "../../theme";
import { Card } from "../../ui/controls";
import { blend, describeOrigin } from "../../ui/origin";
import { fiberOf, type Profile, ratio, status, sum } from "./stats";

// Checked for colour blindness on the card background.
const nutrients = [
  { key: "carbs", label: "Carbs", tint: "#338ced" },
  { key: "fat", label: "Fat", tint: "#e76624" },
  { key: "protein", label: "Protein", tint: "#00a888" },
] as const;

export function SummaryCard({ person, entries }: { person: Profile; entries: Schemas["MacroEntry"][] }) {
  const eaten = sum(entries);
  const { goals } = person;
  const left = Math.round(goals.kcal - eaten.kcal);
  const share = ratio(eaten);
  const origin = blend(entries);
  const fiber = fiberOf(eaten);
  return (
    <Card style={styles.card}>
      <View role="group" aria-label={`Summary of ${person.display_name}`} style={styles.top}>
        <Ring part={eaten.kcal / goals.kcal} over={status(eaten.kcal, goals.kcal) === "over"} />
        <View style={styles.fill}>
          <Text style={styles.name}>{person.display_name}</Text>
          <Text style={styles.big}>{`${Math.abs(left)} kcal ${left < 0 ? "over" : "left"}`}</Text>
          <Text style={styles.muted}>{`${Math.round(eaten.kcal)} of ${goals.kcal} kcal`}</Text>
          {origin && <Text style={styles.muted}>{describeOrigin(origin)}</Text>}
        </View>
      </View>
      <View aria-hidden style={styles.bar}>
        {nutrients.map(({ key, tint }) => share[key] > 0 && <View key={key} style={{ flex: share[key], backgroundColor: tint }} />)}
      </View>
      {nutrients.map(({ key, label, tint }) => (
        <View key={key} style={styles.nutrient}>
          <View style={[styles.swatch, { backgroundColor: tint }]} />
          <Text style={styles.label}>{label}</Text>
          <Text style={styles.muted}>{share[key]}%</Text>
          <Text style={styles.grams}>{goals.by === "macros" ? `${Math.round(eaten[key])} / ${goals[key] ?? 0} g` : `${Math.round(eaten[key])} g`}</Text>
        </View>
      ))}
      {entries.length > 0 && (
        <View role="group" aria-label={`Fiber of ${person.display_name}`} style={styles.nutrient}>
          <View style={styles.swatch} />
          <Text style={styles.label}>Fiber</Text>
          <Text style={[styles.muted, styles.fill]}>{fiber?.note ?? ""}</Text>
          <Text style={styles.last}>{fiber?.amount ?? "unknown"}</Text>
        </View>
      )}
    </Card>
  );
}

const size = 76;
const width = 9;
const around = Math.PI * (size - width);

function Ring({ part, over }: { part: number; over: boolean }) {
  const ring = { cx: size / 2, cy: size / 2, r: (size - width) / 2, strokeWidth: width, fill: "none" };
  return (
    <View>
      <Svg width={size} height={size} aria-hidden>
        <Circle {...ring} stroke={color.control} />
        {part > 0 && (
          <Circle
            {...ring}
            stroke={over ? color.red : color.accent}
            strokeLinecap="round"
            strokeDasharray={`${around * Math.min(part, 1)} ${around}`}
            transform={`rotate(-90 ${size / 2} ${size / 2})`}
          />
        )}
      </Svg>
      <Text style={styles.percent}>{Math.round(part * 100)}%</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  card: { flexGrow: 1, flexBasis: 250 },
  top: { flexDirection: "row", alignItems: "center", gap: 14 },
  fill: { flex: 1, minWidth: 0 },
  name: { color: color.muted, fontSize: 14, fontWeight: "600" },
  big: { color: color.text, fontSize: 22, fontWeight: "700" },
  muted: { color: color.muted, fontSize: 14 },
  percent: {
    position: "absolute",
    top: 0,
    left: 0,
    width: size,
    lineHeight: size,
    color: color.text,
    fontSize: 15,
    fontWeight: "700",
    textAlign: "center",
  },
  bar: { height: 12, flexDirection: "row", gap: 2, overflow: "hidden", backgroundColor: color.control, borderRadius: 4 },
  nutrient: { flexDirection: "row", alignItems: "center", gap: 8 },
  swatch: { width: 10, height: 10, borderRadius: 3 },
  label: { color: color.text, fontSize: 15 },
  last: { color: color.text, fontSize: 15, fontVariant: ["tabular-nums"] },
  grams: { flex: 1, color: color.text, fontSize: 15, textAlign: "right", fontVariant: ["tabular-nums"] },
});
