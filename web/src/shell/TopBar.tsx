import { Pressable, StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { useConnected } from "../api/useLive";
import { color, narrowWidth, radius } from "../theme";
import { Icon, type IconName } from "../ui/Icon";

/** Music strip. The controls stay disabled until Spotify is connected in Stage 3. */
export function TopBar() {
  const narrow = useWindowDimensions().width < narrowWidth;
  const connected = useConnected();
  return (
    <View role="banner" style={styles.bar}>
      <View style={styles.art}>
        <Icon name="media" color={color.muted} />
      </View>
      <View style={styles.track}>
        <Text numberOfLines={1} style={styles.title}>Nothing playing</Text>
        <Text numberOfLines={1} style={styles.subtitle}>Spotify is not connected</Text>
      </View>
      <Control icon="previous" label="Previous track" />
      <Control icon="play" label="Play" />
      <Control icon="next" label="Next track" />
      {!narrow && (
        <View style={styles.volume}>
          <Icon name="volume" color={color.muted} size={18} />
          <View style={styles.slider} />
        </View>
      )}
      <Control icon="cast" label="Choose speaker" />
      <View role="status" style={styles.status}>
        <View style={[styles.dot, { backgroundColor: connected ? color.green : color.red }]} />
        <Text style={styles.subtitle}>{connected ? "Live" : "Offline"}</Text>
      </View>
    </View>
  );
}

function Control({ icon, label }: { icon: IconName; label: string }) {
  return (
    <Pressable role="button" aria-label={label} disabled style={styles.control}>
      <Icon name={icon} color={color.text} size={20} />
    </Pressable>
  );
}

const styles = StyleSheet.create({
  bar: {
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
    paddingVertical: 8,
    paddingHorizontal: 12,
    backgroundColor: color.bar,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: 16,
  },
  art: {
    width: 40,
    height: 40,
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: color.control,
    borderRadius: radius.control,
  },
  track: { flex: 1, minWidth: 0 },
  title: { color: color.text, fontSize: 15, fontWeight: "600" },
  subtitle: { color: color.muted, fontSize: 12 },
  control: {
    width: 44,
    height: 44,
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: color.control,
    borderRadius: radius.control,
    opacity: 0.45,
  },
  volume: { flexDirection: "row", alignItems: "center", gap: 8, width: 130, opacity: 0.45 },
  slider: { flex: 1, height: 4, borderRadius: 2, backgroundColor: color.muted },
  status: { flexDirection: "row", alignItems: "center", gap: 6, minWidth: 62 },
  dot: { width: 8, height: 8, borderRadius: 4 },
});
