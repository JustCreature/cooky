import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Field, Note } from "../../ui/controls";
import { Sheet } from "../../ui/Sheet";
import { showError } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";

export const formatDay = (day: string) =>
  new Date(`${day}T12:00:00`).toLocaleDateString("en-US", { year: "numeric", month: "long", day: "numeric" });

export function MemoriesSheet({ onClose }: { onClose: () => void }) {
  const { data } = useData("memories", () => unwrap(api.GET("/api/memories")));
  const [text, setText] = useState("");
  const [date, setDate] = useState("");
  const [busy, run] = useBusy();
  const add = () =>
    run(async () => {
      await change("memories", api.POST("/api/memories", { body: { text, event_date: date || undefined } }));
      setText("");
      setDate("");
    });
  return (
    <Sheet title="Memories" onClose={onClose}>
      <View style={styles.row}>
        <Field aria-label="New memory" placeholder="What happened?" multiline value={text} onChangeText={setText} style={styles.text} />
      </View>
      <View style={styles.row}>
        <Field aria-label="Date" placeholder="Date, like 2024-07-31 (optional)" inputMode="numeric" value={date} onChangeText={setDate} />
        <Button label="Add" name="Save memory" kind="primary" disabled={busy || text.trim() === ""} onPress={add} />
      </View>
      {data?.length === 0 && <Note>No memories yet</Note>}
      {data?.map((memory) => (
        <View key={memory.id} style={styles.row}>
          <View style={styles.fill}>
            <Text numberOfLines={3} style={styles.memory}>{memory.text}</Text>
            {memory.event_date && <Text style={styles.date}>{formatDay(memory.event_date)}</Text>}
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
  fill: { flex: 1, minWidth: 0 },
  memory: { color: color.text, fontSize: 16 },
  date: { color: color.muted, fontSize: 13 },
});
