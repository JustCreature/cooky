import { StyleSheet, View } from "react-native";

import { api, change, unwrap } from "../api/client";
import { useData } from "../api/useData";
import { Button, Note } from "../ui/controls";
import { Sheet } from "../ui/Sheet";
import { showError } from "../ui/toast";

interface SpeakerSheetProps {
  /** Who is connected. */
  account?: string;
  onAccounts: () => void;
  onClose: () => void;
}

export function SpeakerSheet({ account = "", onAccounts, onClose }: SpeakerSheetProps) {
  const { data, error } = useData("speakers", () => unwrap(api.GET("/api/music/speakers")));
  const choose = (id: string) => {
    change("music", api.PUT("/api/music/speaker", { body: { id } }))
      .then(onClose)
      .catch(showError);
  };
  return (
    <Sheet title="Play on" onClose={onClose}>
      {error && <Note>{error}</Note>}
      {!data && !error && <Note>Looking for speakers…</Note>}
      {data?.length === 0 && <Note>No speaker is online. Open Spotify on the TV, phone or iPad, then come back here.</Note>}
      {data?.map(({ id, name, active }) => (
        <Button
          key={id}
          label={active ? `${name} (playing here)` : (name ?? "Speaker")}
          icon="cast"
          kind={active ? "primary" : "plain"}
          onPress={() => id && choose(id)}
        />
      ))}
      <View style={styles.footer}>
        <Button label={`Account: ${account}`} name="Spotify accounts" icon="person" onPress={onAccounts} />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({ footer: { alignItems: "flex-end", paddingTop: 8 } });
