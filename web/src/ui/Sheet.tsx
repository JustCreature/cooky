import { type ReactNode, useRef } from "react";
import { Pressable, ScrollView, StyleSheet, Text, View } from "react-native";

import { color, radius } from "../theme";
import { useCovered } from "../timers/TimersContext";
import { Button } from "./controls";
import { showToast } from "./toast";
import { Overlay } from "./Overlay";

interface SheetProps {
  title: string;
  /** Something in it would be lost that is not in a field: a choice, a picture, or what came from a scan. What people type, the sheet notices itself. */
  unsaved?: boolean;
  onClose: () => void;
  children: ReactNode;
}

/**
 * A dialog in the middle of the screen. It scrolls when the keyboard leaves little room, and ends above the timers, which are on top of it.
 * A tap next to it closes it, unless something would be lost: people also tap there to put the keyboard away.
 */
export function Sheet({ title, unsaved = false, onClose, children }: SheetProps) {
  const covered = useCovered();
  const typed = useRef(new Map<HTMLInputElement, string>()); // the fields that somebody was in, with what they said before
  const remember = ({ target }: { target: unknown }) => {
    const field = target as HTMLInputElement;
    if (field.matches("input, textarea") && !typed.current.has(field)) typed.current.set(field, field.value);
  };
  const leave = () => {
    const changed = [...typed.current].some(([field, before]) => field.isConnected && field.value !== before);
    if (unsaved || changed) showToast("This is not saved yet. Save it, or close it with ✕");
    else onClose();
  };
  return (
    <Overlay visible onRequestClose={onClose}>
      <View style={[styles.overlay, covered > 0 && { paddingBottom: covered }]}>
        <Pressable aria-label="Close dialog" onPress={leave} style={StyleSheet.absoluteFill} />
        <View role="dialog" aria-label={title} onFocus={remember} style={styles.sheet}>
          <View style={styles.header}>
            <Text role="heading" style={styles.title}>{title}</Text>
            <Button label="✕" name="Close" onPress={onClose} />
          </View>
          <ScrollView style={styles.scroller} contentContainerStyle={styles.content}>{children}</ScrollView>
        </View>
      </View>
    </Overlay>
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
