import { useState } from "react";
import { Image, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Field, Note } from "../../ui/controls";
import { Sheet } from "../../ui/Sheet";
import { showError } from "../../ui/toast";
import { emptied } from "../../ui/typed";
import { useBusy } from "../../ui/useBusy";
import { choosePhoto, originalBase64 } from "../fridge/photo";
import { pictureUrl } from "../fridge/products";

export const formatDay = (day: string) =>
  new Date(`${day}T12:00:00`).toLocaleDateString("en-US", { year: "numeric", month: "long", day: "numeric" });

/** Whose memory it is, when it happened, and which file it comes from. */
export const originOf = ({ from, event_date, description }: Schemas["Memory"]) =>
  [from, event_date && formatDay(event_date), description].filter(Boolean).join(" · ");

export function MemoriesSheet({ onClose }: { onClose: () => void }) {
  const { data } = useData("memories", () => unwrap(api.GET("/api/memories")));
  const [text, setText] = useState("");
  const [date, setDate] = useState("");
  const [busy, run] = useBusy();
  const save = (file?: File) =>
    run(async () => {
      const event_date = date || undefined;
      if (file) await change("memories", api.POST("/api/memories/photo", { body: { photo: await originalBase64(file), text, event_date } }));
      else await change("memories", api.POST("/api/memories", { body: { text, event_date } }));
      setText(emptied(text));
      setDate(emptied(date));
    });
  const addPhoto = async () => {
    const file = await choosePhoto();
    if (file) save(file);
  };
  return (
    <Sheet title="Memories" onClose={onClose}>
      <View style={styles.row}>
        <Field aria-label="New memory" placeholder="What happened?" multiline value={text} onChangeText={setText} style={styles.text} />
      </View>
      <View style={styles.row}>
        <Field aria-label="Date" placeholder="Date, like 2024-07-31 (optional)" inputMode="numeric" value={date} onChangeText={setDate} />
        <Button label="Add photo" disabled={busy} onPress={() => void addPhoto()} />
        <Button label="Add" name="Save memory" kind="primary" disabled={busy || text.trim() === ""} onPress={() => save()} />
      </View>
      {busy && <Note>Saving…</Note>}
      {data?.length === 0 && <Note>No memories yet</Note>}
      {data?.map((memory) => (
        <View key={memory.id} style={styles.row}>
          {memory.photo && <Image source={{ uri: pictureUrl(memory.photo) }} style={styles.photo} />}
          <View style={styles.fill}>
            <Text numberOfLines={3} style={styles.memory}>{memory.text}</Text>
            {originOf(memory) !== "" && <Text numberOfLines={1} style={styles.date}>{originOf(memory)}</Text>}
          </View>
          <Button
            label="✕"
            name={`Delete memory: ${memory.text.slice(0, 40)}`}
            onPress={() => {
              if (!window.confirm("Delete this memory?")) return;
              change("memories", api.DELETE("/api/memories/{id}", { params: { path: { id: memory.id } } })).catch(showError);
            }}
          />
        </View>
      ))}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", alignItems: "center", gap: 10 },
  text: { minHeight: 88, paddingVertical: 10 },
  photo: { width: 64, height: 64, borderRadius: 8 },
  fill: { flex: 1, minWidth: 0 },
  memory: { color: color.text, fontSize: 16 },
  date: { color: color.muted, fontSize: 13 },
});
