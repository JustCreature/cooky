import { StyleSheet, Text, View } from "react-native";

import { color, radius } from "../theme";

export function ComingSoon({ title, text }: { title: string; text: string }) {
  return (
    <View style={styles.card}>
      <Text role="heading" style={styles.title}>{title}</Text>
      <Text style={styles.text}>{text}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  card: {
    padding: 24,
    gap: 8,
    backgroundColor: color.card,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.card,
  },
  title: { color: color.text, fontSize: 24, fontWeight: "700" },
  text: { color: color.muted, fontSize: 16 },
});
