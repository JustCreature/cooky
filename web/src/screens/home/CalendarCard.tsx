import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas } from "../../api/client";
import { color } from "../../theme";
import { Button, Card, CardHeader, Field, Note } from "../../ui/controls";
import { clockTime, dayKey, longDate } from "../../ui/time";
import { showError, showToast } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";

export function CalendarCard({ events }: { events: Schemas["HomeItem"][] }) {
  const [adding, setAdding] = useState(false);
  return (
    <Card>
      <CardHeader icon="calendar" title="Today">
        <Button label={adding ? "Close" : "Add"} name={adding ? "Close event form" : "Add event"} onPress={() => setAdding(!adding)} />
      </CardHeader>
      {adding && <EventForm onSaved={() => setAdding(false)} />}
      {events.length === 0 && <Note>Nothing planned today</Note>}
      {events.map((event) => (
        <View key={`${event.id} ${event.due_at} ${event.title}`} style={styles.row}>
          <Text style={styles.time}>{timeText(event)}</Text>
          <Text style={styles.title}>{event.title}</Text>
          {!event.read_only && (
            <Button
              label="✕"
              name={`Delete ${event.title}`}
              onPress={() => {
                change("home", api.DELETE("/api/home/items/{id}", { params: { path: { id: event.id } } })).catch(showError);
              }}
            />
          )}
        </View>
      ))}
    </Card>
  );
}

function timeText({ all_day, due_at, ends_at }: Schemas["HomeItem"]): string {
  if (all_day) return "All day";
  if (ends_at) return `until ${clockTime(new Date(ends_at))}`; // began before today
  return due_at ? clockTime(new Date(due_at)) : "";
}

function EventForm({ onSaved }: { onSaved: () => void }) {
  const [title, setTitle] = useState("");
  const [when, setWhen] = useState(() => {
    const now = new Date();
    return `${dayKey(now)}T${clockTime(now)}`;
  });
  const [busy, run] = useBusy();
  const save = async () => {
    const due = new Date(when);
    await change("home", api.POST("/api/home/items", { body: { type: "calendar", title, due_at: due.toISOString() } }));
    if (dayKey(due) !== dayKey(new Date())) showToast(`Saved for ${longDate(due)}`);
    onSaved();
  };
  return (
    <View style={styles.form}>
      <Field aria-label="Event title" placeholder="Dinner with friends" value={title} onChangeText={setTitle} autoFocus />
      <View style={styles.row}>
        {/* Web only: a native build needs a date picker component here. */}
        <input
          aria-label="Event time"
          type="datetime-local"
          value={when}
          onChange={(event) => setWhen(event.target.value)}
          style={{
            flex: 1,
            minWidth: 0,
            height: 44,
            boxSizing: "border-box",
            padding: "0 12px",
            color: color.text,
            background: color.bg,
            border: `1px solid ${color.border}`,
            borderRadius: 10,
            font: "16px system-ui",
            colorScheme: "dark",
          }}
        />
        <Button
          label="Save"
          name="Save event"
          kind="primary"
          disabled={busy || title.trim() === "" || when === ""}
          onPress={() => run(save)}
        />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  form: { gap: 8 },
  row: { flexDirection: "row", alignItems: "center", gap: 12, minHeight: 44 },
  time: { color: color.accent, fontSize: 17, fontWeight: "700", fontVariant: ["tabular-nums"] },
  title: { flex: 1, color: color.text, fontSize: 17 },
});
