import { useState } from "react";
import { Image, StyleSheet, Text } from "react-native";

import { api, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Card, CardHeader, Note } from "../../ui/controls";
import { pictureUrl } from "../fridge/products";
import { MemoriesSheet, originOf } from "./MemoriesSheet";

export function MemoryCard({ day }: { day: string }) {
  const [open, setOpen] = useState(false);
  const { data } = useData("memories", () => unwrap(api.GET("/api/memories/today")), day);
  if (!data) return null; // a slow Gemini must not hold up the screen
  const { memory } = data;
  return (
    <Card>
      <CardHeader icon="sparkles" title="Memory of the Day">
        <Button label="All" name="All memories" onPress={() => setOpen(true)} />
      </CardHeader>
      {memory ? (
        <>
          {memory.photo && <Image source={{ uri: pictureUrl(memory.photo) }} resizeMode="cover" style={styles.photo} />}
          <Text style={styles.story} numberOfLines={8}>{memory.story}</Text>
          {originOf(memory) !== "" && <Text numberOfLines={2} style={styles.date}>{originOf(memory)}</Text>}
        </>
      ) : (
        <Note>Write down a few memories, and one of them comes back every day.</Note>
      )}
      {open && <MemoriesSheet onClose={() => setOpen(false)} />}
    </Card>
  );
}

const styles = StyleSheet.create({
  photo: { width: "100%", height: 120, borderRadius: 10 },
  story: { color: color.text, fontSize: 17, lineHeight: 25 },
  date: { color: color.muted, fontSize: 14 },
});
