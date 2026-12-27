import { Image, StyleSheet, View } from "react-native";

import { dayKey, useMinute } from "../ui/time";
import { css, fading } from "../ui/web";

/** Photo of the day behind the whole app. Without a photo the plain background shows. A dark layer keeps the app readable. */
export function Background({ dark }: { dark: number }) {
  const day = dayKey(useMinute());
  return (
    <View aria-hidden style={StyleSheet.absoluteFill}>
      <Image source={{ uri: `/api/home/background?day=${day}` }} resizeMode="cover" style={StyleSheet.absoluteFill} />
      <View style={[StyleSheet.absoluteFill, styles.layer, fading, { opacity: dark }]} />
      <View style={[StyleSheet.absoluteFill, corners, fading, { opacity: dark === 0 ? 1 : 0 }]} />
    </View>
  );
}

const styles = StyleSheet.create({ layer: { backgroundColor: "rgb(12, 10, 9)" } });

// Only what is behind the text of the picture view.
const corners = css({
  backgroundImage: ["top", "bottom"].map((edge) => `radial-gradient(ellipse 65% 50% at ${edge} left, rgba(12, 10, 9, 0.6), transparent)`).join(", "),
});
