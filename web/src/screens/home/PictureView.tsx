import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { open } from "../../shell/tabs";
import { color, compactWidth } from "../../theme";
import { Icon, type IconName } from "../../ui/Icon";
import { clockTime, dayKey, longDate, useMinute } from "../../ui/time";
import { useBusy } from "../../ui/useBusy";
import { css } from "../../ui/web";
import { useWeather } from "./useWeather";

/** The picture of the day with only the time, the weather and the memory. A tap brings the app back. */
export function PictureView({ onLeave }: { onLeave: () => void }) {
  const now = useMinute();
  const day = dayKey(now);
  const weather = useWeather(now);
  const { data: home } = useData("home", () => unwrap(api.GET("/api/home")), day);
  const { data: today } = useData("memories", () => unwrap(api.GET("/api/memories/today")), day);
  const [busy, run] = useBusy();
  const next = () => run(() => change("background", api.POST("/api/home/background/next")));
  const goHome = () => {
    onLeave();
    open("home");
  };
  return (
    <View role="region" aria-label="Picture of the day" style={[StyleSheet.absoluteFill, appear]}>
      <Pressable role="button" aria-label="Back to the app" onPress={onLeave} style={StyleSheet.absoluteFill} />
      <View style={styles.top}>
        <Text role="timer" style={styles.clock}>{clockTime(now)}</Text>
        <Text style={styles.line}>{longDate(now)}</Text>
        {weather && <Text aria-label="Weather" style={styles.line}>{`${Math.round(weather.temperature_c)}°C ${weather.condition}`}</Text>}
      </View>
      <View style={styles.bottom}>
        {today?.memory && <Text aria-label="Memory of the Day" numberOfLines={5} style={styles.memory}>{today.memory.story}</Text>}
        <Pressable role="button" aria-label="Next picture" disabled={busy} onPress={next} style={[styles.chip, busy && styles.busy]}>
          <Icon name="picture" color={color.text} />
          <Text style={styles.count}>{busy ? "Loading…" : "Next picture"}</Text>
        </Pressable>
      </View>
      {home && <Shortcut icon="calendar" count={home.events.length} name="events today" style={styles.events} onPress={goHome} />}
      {home && (
        <Shortcut
          icon="check"
          count={home.tasks.filter((task) => !task.is_completed).length}
          name="open tasks"
          style={styles.tasks}
          onPress={goHome}
        />
      )}
    </View>
  );
}

interface ShortcutProps {
  icon: IconName;
  count: number;
  name: string;
  style: { top: number } | { bottom: number };
  onPress: () => void;
}

function Shortcut({ icon, count, name, style, onPress }: ShortcutProps) {
  return (
    <Pressable role="button" aria-label={`${count} ${name}`} onPress={onPress} style={[styles.chip, styles.shortcut, style]}>
      <Icon name={icon} color={color.text} />
      {count > 0 && <Text style={styles.count}>{count}</Text>}
    </Pressable>
  );
}

const appear = css({ animationKeyframes: { from: { opacity: 0 }, to: { opacity: 1 } }, animationDuration: "600ms" });
const shadow = { textShadow: "0 1px 10px rgba(0, 0, 0, 0.8)" };

const styles = StyleSheet.create({
  top: { position: "absolute", top: 4, left: 8, pointerEvents: "none" },
  clock: { color: color.text, fontSize: 56, lineHeight: 62, fontWeight: "700", fontVariant: ["tabular-nums"], ...shadow },
  line: { color: color.text, fontSize: 18, lineHeight: 26, fontWeight: "600", ...shadow },
  bottom: { position: "absolute", left: 0, bottom: 0, width: "60%", maxWidth: compactWidth, alignItems: "flex-start", gap: 10, pointerEvents: "box-none" },
  memory: {
    paddingLeft: 8,
    color: color.text,
    fontSize: 17,
    lineHeight: 25,
    pointerEvents: "none",
    ...shadow,
  },
  shortcut: { position: "absolute", right: 0 },
  busy: { opacity: 0.6 },
  chip: {
    minWidth: 52,
    minHeight: 52,
    paddingHorizontal: 14,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: 8,
    backgroundColor: "rgba(28, 25, 23, 0.6)",
    borderRadius: 14,
  },
  events: { top: 0 },
  tasks: { bottom: 0 },
  count: { color: color.text, fontSize: 17, fontWeight: "700" },
});
