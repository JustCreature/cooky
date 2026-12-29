import { Image, Pressable, StyleSheet, Text, View } from "react-native";

import { open } from "../../shell/tabs";
import { color, radius } from "../../theme";
import { Card, CardHeader } from "../../ui/controls";
import { Scroller, usePanes } from "../../ui/Scroller";
import { pictureUrl } from "../fridge/products";
import type { Drop } from "./MediaScreen";

export function DropList({ drops, current }: { drops: Drop[]; current: number }) {
  const panes = usePanes();
  return (
    <Card style={panes ? styles.pane : undefined}>
      <CardHeader icon="send" title="Drops">
        <Text style={styles.detail}>{drops.length}</Text>
      </CardHeader>
      <Scroller style={styles.list}>
        {drops.map((drop) => (
          <Pressable
            key={drop.id}
            role="link"
            aria-label={drop.title}
            onPress={() => open("media", drop.id)}
            style={[styles.drop, drop.id === current && styles.current]}
          >
            <View style={styles.picture}>
              {drop.thumbnail && <Image source={{ uri: pictureUrl(drop.thumbnail) }} style={StyleSheet.absoluteFill} />}
            </View>
            <View style={styles.fill}>
              <Text numberOfLines={2} style={styles.title}>{drop.title}</Text>
              <Text style={styles.detail}>
                {drop.download === "queued" ? "Downloading…" : drop.download === "failed" ? "Download failed" : drop.recipe === "queued" ? "Writing the recipe…" : `Sent by ${drop.sender}`}
              </Text>
            </View>
          </Pressable>
        ))}
      </Scroller>
    </Card>
  );
}

const styles = StyleSheet.create({
  pane: { flex: 1, paddingTop: 6 },
  list: { gap: 8 },
  drop: { flexDirection: "row", alignItems: "center", gap: 10, padding: 8, borderWidth: 1, borderColor: color.border, borderRadius: radius.control },
  current: { borderColor: color.accent, backgroundColor: color.accentSoft },
  picture: { width: 84, height: 56, overflow: "hidden", backgroundColor: color.control, borderRadius: 8 },
  fill: { flex: 1, minWidth: 0, gap: 2 },
  title: { color: color.text, fontSize: 15, fontWeight: "600" },
  detail: { color: color.muted, fontSize: 13 },
});
