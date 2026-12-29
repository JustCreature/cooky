import { StyleSheet, Text } from "react-native";

import { useServerNow } from "../../cooking/CookingContext";
import { formatSeconds } from "../../cooking/timers";
import { color } from "../../theme";

/** How long people have been cooking, from the time of the server. It renders every second, and nothing around it does. */
export function Elapsed({ seconds, paused = false }: { seconds: (now: number) => number; paused?: boolean }) {
  return <Text style={[styles.time, paused && styles.paused]}>{formatSeconds(seconds(useServerNow()))}</Text>;
}

const styles = StyleSheet.create({
  time: { paddingHorizontal: 4, color: color.accent, fontSize: 21, fontWeight: "700", fontVariant: ["tabular-nums"] },
  paused: { color: color.muted },
});
