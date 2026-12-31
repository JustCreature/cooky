import type { ReactNode } from "react";
import { Modal, Pressable, ScrollView, StyleSheet, Text, View } from "react-native";

import { color, radius } from "../theme";
import { useCovered } from "../timers/TimersContext";
import { Button } from "./controls";

/** A dialog in the middle of the screen. It scrolls when the keyboard leaves little room, and ends above the timers, which are on top of it. */
export function Sheet({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const covered = useCovered();
  return (
    <Modal visible transparent onRequestClose={onClose}>
      <View style={[styles.overlay, covered > 0 && { paddingBottom: covered }]}>
        <Pressable aria-label="Close dialog" onPress={onClose} style={StyleSheet.absoluteFill} />
        <View role="dialog" aria-label={title} style={styles.sheet}>
          <View style={styles.header}>
            <Text role="heading" style={styles.title}>{title}</Text>
            <Button label="✕" name="Close" onPress={onClose} />
          </View>
          <ScrollView style={styles.scroller} contentContainerStyle={styles.content}>{children}</ScrollView>
        </View>
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  overlay: { flex: 1, alignItems: "center", justifyContent: "center", padding: 16, backgroundColor: "rgba(0, 0, 0, 0.6)" },
  sheet: {
    width: 560,
    maxWidth: "100%",
    maxHeight: "100%",
    padding: 18,
    gap: 12,
    backgroundColor: "#1b1815",
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.card,
  },
  header: { flexDirection: "row", alignItems: "center", gap: 10 },
  title: { flex: 1, color: color.text, fontSize: 20, fontWeight: "700" },
  scroller: { margin: -4 },
  content: { gap: 12, padding: 4 }, // room for the frame of a field that has the focus
});
