import { Pressable, StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color, compactWidth } from "../../theme";
import { Note } from "../../ui/controls";
import { clockTime, dayKey, longDate, useMinute } from "../../ui/time";
import { CalendarCard } from "./CalendarCard";
import { MemoryCard } from "./MemoryCard";
import { TasksCard } from "./TasksCard";
import { useWeather } from "./useWeather";

export function HomeScreen({ onPicture }: { onPicture: () => void }) {
  const compact = useWindowDimensions().width < compactWidth;
  const now = useMinute();
  const { data, error } = useData("home", () => unwrap(api.GET("/api/home")), dayKey(now));
  return (
    <View style={[styles.screen, compact && styles.stacked]}>
      <Pressable role="button" aria-label="Show the picture" onPress={onPicture} style={StyleSheet.absoluteFill} />
      <View style={[styles.through, !compact && styles.column]}>
        <Text role="timer" style={[styles.clock, compact && styles.smallClock]}>{clockTime(now)}</Text>
        <View style={styles.meta}>
          <Text style={styles.date}>{longDate(now)}</Text>
          <WeatherChip now={now} />
        </View>
        {!compact && <View style={styles.memory}><MemoryCard day={dayKey(now)} /></View>}
      </View>
      <View style={[styles.through, styles.cards, !compact && styles.column]}>
        {data && <CalendarCard events={data.events} />}
        {data && <TasksCard tasks={data.tasks} />}
        {compact && <MemoryCard day={dayKey(now)} />}
        {!data && error && <Note>Could not load the calendar and tasks: {error}</Note>}
      </View>
    </View>
  );
}

function WeatherChip({ now }: { now: Date }) {
  const data = useWeather(now);
  if (!data) return null;
  return (
    <View aria-label="Weather" style={styles.weather}>
      <Text style={styles.temperature}>{Math.round(data.temperature_c)}°C</Text>
      <Text style={styles.condition}>{data.condition}</Text>
    </View>
  );
}

const shadow = { textShadow: "0 2px 12px rgba(0, 0, 0, 0.6)" };

const styles = StyleSheet.create({
  screen: { flexGrow: 1, flexDirection: "row", alignItems: "center", gap: 24, padding: 12 },
  stacked: { flexDirection: "column", alignItems: "stretch" },
  through: { pointerEvents: "box-none" }, // the picture shows between the cards, and can be tapped there
  column: { flex: 1, minWidth: 0 },
  cards: { gap: 14 },
  clock: { color: color.text, fontSize: 132, lineHeight: 140, fontWeight: "700", fontVariant: ["tabular-nums"], ...shadow },
  smallClock: { fontSize: 84, lineHeight: 92 },
  memory: { marginTop: 24 },
  meta: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 14 },
  date: { color: color.text, fontSize: 24, fontWeight: "600", ...shadow },
  weather: {
    flexDirection: "row",
    gap: 8,
    paddingVertical: 8,
    paddingHorizontal: 14,
    backgroundColor: color.card,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: 12,
  },
  temperature: { color: color.text, fontSize: 17, fontWeight: "700" },
  condition: { color: color.muted, fontSize: 17 },
});
