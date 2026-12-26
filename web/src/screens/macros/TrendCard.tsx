import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { color } from "../../theme";
import { Card } from "../../ui/controls";
import { describeOrigin } from "../../ui/origin";
import { Pills } from "../../ui/Pills";
import { type DayTotal, formatDate, type Profile, trend } from "./stats";

const height = 96;
const periods = [
  { value: "7", label: "7 days" },
  { value: "30", label: "30 days" },
] as const;

interface TrendCardProps {
  person: Profile;
  totals: DayTotal[];
  date: string;
  onDate: (date: string) => void;
}

/** Calories per day against the goal line. Tapping a bar opens that day. */
export function TrendCard({ person, totals, date, onDate }: TrendCardProps) {
  const [period, setPeriod] = useState<"7" | "30">("7");
  const goal = person.goals.kcal;
  const { days, averageKcal, averageProtein, origin, streak } = trend(totals, person.person, goal, date, Number(period));
  const top = Math.max(goal * 1.2, ...days.map(({ kcal }) => kcal));
  return (
    <Card>
      <View style={styles.header}>
        <Text role="heading" style={styles.title}>{person.display_name}</Text>
        <Pills label={`Period for ${person.display_name}`} options={periods} value={period} onChange={setPeriod} />
      </View>
      <View style={[styles.chart, { gap: period === "7" ? 8 : 2 }]}>
        {days.map(({ date: day, kcal }) => (
          <Pressable
            key={day}
            role="button"
            aria-label={`${formatDate(day, { month: "short", day: "numeric" })}: ${Math.round(kcal)} kcal`}
            onPress={() => onDate(day)}
            style={styles.column}
          >
            <View style={[styles.bar, { height: (kcal / top) * height }, day === date && styles.current]} />
          </Pressable>
        ))}
        <View style={[styles.goal, { bottom: (goal / top) * height }]}>
          <Text style={styles.goalText}>{`Goal ${goal}`}</Text>
        </View>
      </View>
      <View style={[styles.axis, { gap: period === "7" ? 8 : 2 }]}>
        {period === "7" ? (
          days.map(({ date: day }) => (
            <Text key={day} style={styles.tick}>{formatDate(day, { weekday: "short" })}</Text>
          ))
        ) : (
          <>
            <Text style={styles.edge}>{formatDate(days[0]?.date ?? date, { month: "short", day: "numeric" })}</Text>
            <Text style={styles.edge}>{formatDate(date, { month: "short", day: "numeric" })}</Text>
          </>
        )}
      </View>
      <View style={styles.numbers}>
        <Stat value={`${Math.round(averageKcal)}`} label="avg kcal" />
        <Stat value={`${Math.round(averageProtein)} g`} label="avg protein" />
        <Stat value={`${streak}`} label={streak === 1 ? "day on target" : "days on target"} />
      </View>
      {origin && <Text style={styles.origin}>{describeOrigin(origin)}</Text>}
    </Card>
  );
}

function Stat({ value, label }: { value: string; label: string }) {
  return (
    <View style={styles.numberBox}>
      <Text style={styles.number}>{value}</Text>
      <Text style={styles.tick}>{label}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  header: { flexDirection: "row", alignItems: "center", gap: 8 },
  title: { flex: 1, color: color.text, fontSize: 17, fontWeight: "700" },
  chart: { height, flexDirection: "row", borderBottomWidth: 1, borderColor: color.border },
  column: { flex: 1, height, justifyContent: "flex-end", alignItems: "center" },
  bar: { width: "100%", maxWidth: 24, backgroundColor: "#8d8378", borderTopLeftRadius: 4, borderTopRightRadius: 4 },
  current: { backgroundColor: color.accent },
  goal: { position: "absolute", left: 0, right: 0, borderTopWidth: 1, borderColor: color.text, borderStyle: "dashed", pointerEvents: "none" },
  goalText: { position: "absolute", left: 0, bottom: 2, color: color.text, fontSize: 11 },
  axis: { flexDirection: "row", justifyContent: "space-between" },
  tick: { flex: 1, color: color.muted, fontSize: 12, textAlign: "center" },
  edge: { color: color.muted, fontSize: 12 },
  origin: { color: color.muted, fontSize: 12, textAlign: "center" },
  numbers: { flexDirection: "row", paddingTop: 6 },
  numberBox: { flex: 1, alignItems: "center" },
  number: { color: color.text, fontSize: 18, fontWeight: "700" },
});
