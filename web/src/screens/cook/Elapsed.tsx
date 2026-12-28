import { StyleSheet, Text, View } from "react-native";

import { useServerNow } from "../../cooking/CookingContext";
import { formatSeconds } from "../../cooking/timers";
import { color } from "../../theme";

/** How long people have been cooking, from the time of the server. It renders every second, and nothing around it does. */
export function Elapsed({ seconds }: { seconds: (now: number) => number }) {
  return (
    <View>
      <Text style={styles.label}>Elapsed</Text>
      <Text style={styles.time}>{formatSeconds(seconds(useServerNow()))}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  label: { color: color.muted, fontSize: 13 },
  time: { color: color.accent, fontSize: 24, fontWeight: "700", fontVariant: ["tabular-nums"] },
});
