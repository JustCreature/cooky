import type { ReactNode } from "react";
import { useSyncExternalStore } from "react";
import { ScrollView, StyleSheet, View, type ViewStyle } from "react-native";

import { useBubbleSpace } from "../timers/TimersContext";

// Not from useWindowDimensions: its height shrinks when the keyboard of an iPad opens, and another layout would take the field away that has it.
const large = window.matchMedia("(min-width: 720px) and (min-height: 560px)");

function subscribe(listener: () => void) {
  large.addEventListener("change", listener);
  return () => large.removeEventListener("change", listener);
}

/** Whether there is room for areas next to each other that scroll on their own. On a phone, the whole page scrolls instead. */
export const usePanes = () => useSyncExternalStore(subscribe, () => large.matches);

/** The part of a page or a card that scrolls. What is above it stays where it is. */
export function Scroller({ style, children }: { style?: ViewStyle; children: ReactNode }) {
  if (!usePanes()) return <View style={style}>{children}</View>;
  return (
    <ScrollView style={styles.scroller} contentContainerStyle={style}>
      {children}
      <RoomForBubble />
    </ScrollView>
  );
}

/** Lets people scroll a bit further than the end, so that no timer covers it. It takes no room itself. */
export function RoomForBubble() {
  const height = useBubbleSpace();
  return height > 0 && <View style={[styles.room, { height }]} />;
}

const styles = StyleSheet.create({
  scroller: { flexShrink: 1, flexGrow: 0 },
  room: { position: "absolute", top: "100%", width: 1 },
});
