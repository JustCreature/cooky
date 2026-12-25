import { Image, StyleSheet, View } from "react-native";

import { dayKey, useMinute } from "../ui/time";

/** Photo of the day behind the whole app. Without a photo the plain background shows. */
export function Background({ dimmed }: { dimmed: boolean }) {
  const day = dayKey(useMinute());
  return (
    <View aria-hidden style={StyleSheet.absoluteFill}>
      <Image source={{ uri: `/api/home/background?day=${day}` }} resizeMode="cover" style={StyleSheet.absoluteFill} />
      <View style={[StyleSheet.absoluteFill, { backgroundColor: `rgba(12, 10, 9, ${dimmed ? 0.72 : 0.5})` }]} />
    </View>
  );
}
