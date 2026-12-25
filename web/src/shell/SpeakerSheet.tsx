import { StyleSheet, View } from "react-native";

import { api, change, unwrap } from "../api/client";
import { useData } from "../api/useData";
import { Button, Note } from "../ui/controls";
import { Sheet } from "../ui/Sheet";
import { showError } from "../ui/toast";

export function SpeakerSheet({ onClose }: { onClose: () => void }) {
  const { data, error } = useData("speakers", () => unwrap(api.GET("/api/music/speakers")));
  const choose = (id: string) => {
    change("music", api.PUT("/api/music/speaker", { body: { id } }))
      .then(onClose)
      .catch(showError);
  };
  const disconnect = () => {
    change("music", api.DELETE("/api/music/connection"))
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
        <Button label="Disconnect Spotify" kind="danger" onPress={disconnect} />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({ footer: { alignItems: "flex-end", paddingTop: 8 } });
