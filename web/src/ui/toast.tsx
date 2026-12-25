import { useSyncExternalStore } from "react";
import { StyleSheet, Text, View } from "react-native";

import { color } from "../theme";

let message = "";
let timer: ReturnType<typeof setTimeout> | undefined;
const listeners = new Set<() => void>();

function set(next: string) {
  message = next;
  for (const listener of listeners) listener();
}

/** Shows a short message at the top of the screen. */
export function showToast(text: string) {
  clearTimeout(timer);
  set(text);
  timer = setTimeout(() => set(""), 4000);
}

/** Use as `.catch(showError)` on user actions. */
export function showError(error: unknown) {
  showToast(error instanceof Error ? error.message : String(error));
}

export function Toast() {
  const text = useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    () => message,
  );
  if (!text) return null;
  return (
    <View role="alert" style={styles.toast}>
      <Text style={styles.text}>{text}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  toast: {
    position: "absolute",
    top: 84,
    alignSelf: "center",
    maxWidth: "90%",
    paddingVertical: 10,
    paddingHorizontal: 18,
    backgroundColor: "#27221d",
    borderWidth: 1,
    borderColor: color.accent,
    borderRadius: 999,
  },
  text: { color: color.text, fontSize: 15, fontWeight: "600" },
});
