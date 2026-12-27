import { StyleSheet, View } from "react-native";

import { api, change, type Schemas } from "../api/client";
import { Button, Note } from "../ui/controls";
import { Sheet } from "../ui/Sheet";
import { showError } from "../ui/toast";

/** Spotify asks who is there, and then leads back to the app. */
export const signIn = () => window.location.assign("/api/music/login");

/** The Spotify accounts of the household. One of them plays. */
export function AccountSheet({ accounts, onClose }: { accounts: Schemas["MusicAccount"][]; onClose: () => void }) {
  const use = (id: string) => {
    change("music", api.PUT("/api/music/account", { body: { id } }))
      .then(onClose)
      .catch(showError);
  };
  const forget = (id: string) => {
    change("music", api.DELETE("/api/music/accounts/{id}", { params: { path: { id } } })).catch(showError);
  };
  return (
    <Sheet title="Spotify accounts" onClose={onClose}>
      {accounts.length === 0 && <Note>Nobody has signed in yet.</Note>}
      {accounts.map(({ id, name, active, expired }) => (
        <View key={id} style={styles.row}>
          <View style={styles.account}>
            <Button
              label={active ? `${name} (connected)` : expired ? `${name} (sign in again)` : name}
              icon="person"
              kind={active ? "primary" : "plain"}
              onPress={active ? onClose : expired ? signIn : () => use(id)}
            />
          </View>
          <Button label="✕" name={`Forget ${name}`} onPress={() => forget(id)} />
        </View>
      ))}
      <Button label="Add an account" onPress={signIn} />
      <Note>
        Spotify suggests the account that this browser is signed in with. If it is the wrong one, switch to another account on that page.
        Other people also have to be added at developer.spotify.com/dashboard, under User Management.
      </Note>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", gap: 8 },
  account: { flex: 1, minWidth: 0 },
});
