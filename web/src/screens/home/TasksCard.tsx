import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas } from "../../api/client";
import { color } from "../../theme";
import { Button, Card, CardHeader, Field, Note } from "../../ui/controls";
import { showError } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";

export function TasksCard({ tasks }: { tasks: Schemas["HomeItem"][] }) {
  const [title, setTitle] = useState("");
  const [busy, run] = useBusy();
  const add = async () => {
    if (title.trim() === "") return;
    await change("home", api.POST("/api/home/items", { body: { type: "task", title } }));
    setTitle((current) => (current === title ? "" : current)); // keep what was typed in the meantime
  };
  const submit = () => run(add);
  return (
    <Card>
      <CardHeader icon="check" title="Kitchen Tasks" />
      <View style={styles.row}>
        <Field
          aria-label="New task"
          placeholder="Add a task"
          value={title}
          onChangeText={setTitle}
          onSubmitEditing={submit}
          submitBehavior="submit"
        />
        <Button label="Add" name="Add task" disabled={busy} onPress={submit} />
      </View>
      {tasks.length === 0 && <Note>All done</Note>}
      {tasks.map((task) => (
        <TaskRow key={task.id} task={task} />
      ))}
    </Card>
  );
}

function TaskRow({ task }: { task: Schemas["HomeItem"] }) {
  const params = { path: { id: task.id } };
  const done = task.is_completed;
  return (
    <View style={styles.row}>
      <Pressable
        role="checkbox"
        aria-label={task.title}
        aria-checked={done}
        style={styles.task}
        onPress={() => {
          change("home", api.PATCH("/api/home/items/{id}", { params, body: { is_completed: !done } })).catch(showError);
        }}
      >
        <View style={[styles.box, done && styles.checked]}>{done && <Text style={styles.tick}>✓</Text>}</View>
        <Text style={[styles.title, done && styles.done]}>{task.title}</Text>
      </Pressable>
      <Button
        label="✕"
        name={`Delete ${task.title}`}
        onPress={() => {
          change("home", api.DELETE("/api/home/items/{id}", { params })).catch(showError);
        }}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", alignItems: "center", gap: 10 },
  task: { flex: 1, flexDirection: "row", alignItems: "center", gap: 12, minHeight: 44 },
  box: {
    width: 24,
    height: 24,
    alignItems: "center",
    justifyContent: "center",
    borderWidth: 2,
    borderColor: color.muted,
    borderRadius: 7,
  },
  checked: { backgroundColor: color.accent, borderColor: color.accent },
  tick: { color: color.onAccent, fontWeight: "800" },
  title: { flex: 1, color: color.text, fontSize: 17 },
  done: { color: color.muted, textDecorationLine: "line-through" },
});
