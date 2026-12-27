import { useState } from "react";
import { StyleSheet, View } from "react-native";

import { api, change } from "../../api/client";
import { Button, Card, CardHeader, Field, Note } from "../../ui/controls";
import { useBusy } from "../../ui/useBusy";
import type { Profile } from "./stats";

export const saveName = (person: Profile["person"], name: string) =>
  change("macros", api.PUT("/api/household/{person}/name", { params: { path: { person } }, body: { name } }));

/** Asks who the two people are, until the app knows both names. */
export function NamesCard({ people }: { people: Profile[] }) {
  const [names, setNames] = useState<Partial<Record<Profile["person"], string>>>({});
  const [busy, run] = useBusy();
  const nameless = people.filter(({ has_name }) => !has_name);
  const typed = nameless.flatMap(({ person }) => (names[person]?.trim() ? [{ person, name: names[person] }] : []));
  const save = () =>
    run(async () => {
      for (const { person, name } of typed) await saveName(person, name); // one after another, because two equal names are refused
    });
  return (
    <Card>
      <CardHeader icon="person" title="What are your names?">
        <Button label="Save" name="Save names" kind="primary" disabled={busy || typed.length === 0} onPress={save} />
      </CardHeader>
      <View style={styles.row}>
        {nameless.map(({ person, display_name }) => (
          <Field
            key={person}
            aria-label={`Name of ${display_name}`}
            placeholder={display_name}
            maxLength={40}
            value={names[person] ?? ""}
            onChangeText={(name) => setNames({ ...names, [person]: name })}
            onSubmitEditing={save}
          />
        ))}
      </View>
      <Note>Each of you can also send the bot /name and your name.</Note>
    </Card>
  );
}

const styles = StyleSheet.create({ row: { flexDirection: "row", gap: 10 } });
