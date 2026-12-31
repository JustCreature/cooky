import { createPortal } from "react-dom";
import { StyleSheet, View, type ViewProps } from "react-native";

/** Something that floats above everything, also above dialogs: those are in the body as well, and cover whatever is inside the app. */
export function OnTop({ style, ...props }: ViewProps) {
  return createPortal(<View {...props} style={[styles.layer, style]} />, document.body);
}

const styles = StyleSheet.create({
  layer: {
    position: "absolute", // and not "fixed", for the same reason as in Overlay
    zIndex: 10_000, // dialogs of react-native-web have 9999
  },
});
