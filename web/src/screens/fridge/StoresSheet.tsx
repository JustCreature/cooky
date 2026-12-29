import { useState } from "react";
import { Image, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Field, Note } from "../../ui/controls";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { showError } from "../../ui/toast";
import { emptied } from "../../ui/typed";
import { useBusy } from "../../ui/useBusy";
import { choosePhoto, toBase64 } from "./photo";
import { pictureUrl } from "./products";

type Store = Schemas["Store"];

/** Teaches the app the way through a supermarket, aisle by aisle. */
export function StoresSheet({ onClose }: { onClose: () => void }) {
  const { data: stores } = useData("stores", () => unwrap(api.GET("/api/stores")));
  const [picked, setPicked] = useState<string>();
  const [name, setName] = useState("");
  const [busy, run] = useBusy();
  const store = stores?.find(({ id }) => String(id) === picked) ?? stores?.[0];
  const add = () => {
    if (name.trim() === "") return;
    run(async () => {
      const { id } = await change("stores", api.POST("/api/stores", { body: { name } }));
      setName(emptied(name));
      setPicked(String(id));
    });
  };
  return (
    <Sheet title="Supermarkets" onClose={onClose}>
      <View style={styles.row}>
        <Field aria-label="New supermarket" placeholder="REWE, Edeka…" value={name} onChangeText={setName} onSubmitEditing={add} />
        <Button label="Add" name="Add supermarket" disabled={busy || name.trim() === ""} onPress={add} />
      </View>
      {store && (
        <>
          <Pills
            label="Supermarket"
            options={(stores ?? []).map(({ id, name }) => ({ value: String(id), label: name }))}
            value={String(store.id)}
            onChange={setPicked}
          />
          <Aisles key={store.id} store={store} />
        </>
      )}
    </Sheet>
  );
}

function Aisles({ store }: { store: Store }) {
  const [name, setName] = useState("");
  const [busy, run] = useBusy();
  const params = { path: { id: store.id } };
  const add = (file?: File) => {
    run(async () => {
      const photo = file && (await toBase64(file));
      await change("stores", api.POST("/api/stores/{id}/aisles", { params, body: { name, photo } }));
      setName(emptied(name));
    });
  };
  const addPhoto = async () => {
    const file = await choosePhoto();
    if (file) add(file);
  };
  return (
    <>
      <Note>Add the aisles in the order in which you walk. In the shop it is easiest with Telegram: send photos with the caption “/aisle {store.name}”.</Note>
      {store.aisles.map((aisle, index) => (
        <AisleRow key={aisle.id} store={store} aisle={aisle} first={index === 0} />
      ))}
      <View style={styles.row}>
        <Field aria-label="Next aisle" placeholder="Next aisle, for example Dairy" value={name} onChangeText={setName} />
        <Button label="Photo" name="Add aisle photo" icon="scan" disabled={busy} onPress={() => void addPhoto()} />
        <Button label="Add" name="Add aisle" kind="primary" disabled={busy || name.trim() === ""} onPress={() => add()} />
      </View>
      {busy && <Note>Reading the signs…</Note>}
      <View style={styles.footer}>
        <Button
          label={`Delete ${store.name}`}
          kind="danger"
          onPress={() => {
            if (!window.confirm(`Delete ${store.name} and its aisles?`)) return;
            change("stores", api.DELETE("/api/stores/{id}", { params })).catch(showError);
          }}
        />
      </View>
    </>
  );
}

function AisleRow({ store, aisle, first }: { store: Store; aisle: Schemas["Aisle"]; first: boolean }) {
  const params = { path: { id: store.id, aisle: aisle.id } };
  return (
    <View style={styles.row}>
      {aisle.photo && <Image source={{ uri: pictureUrl(aisle.photo) }} style={styles.photo} />}
      <View style={styles.fill}>
        <Text style={styles.name}>{aisle.name}</Text>
        {aisle.goods && <Text numberOfLines={1} style={styles.detail}>{aisle.goods}</Text>}
      </View>
      <Button
        label="↑"
        name={`Visit ${aisle.name} earlier`}
        disabled={first}
        onPress={() => {
          change("stores", api.POST("/api/stores/{id}/aisles/{aisle}/up", { params })).catch(showError);
        }}
      />
      <Button
        label="✕"
        name={`Delete ${aisle.name}`}
        onPress={() => {
          change("stores", api.DELETE("/api/stores/{id}/aisles/{aisle}", { params })).catch(showError);
        }}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", alignItems: "center", gap: 8 },
  photo: { width: 56, height: 44, borderRadius: 8 },
  fill: { flex: 1, minWidth: 0 },
  name: { color: color.text, fontSize: 16 },
  detail: { color: color.muted, fontSize: 13 },
  footer: { alignItems: "flex-end", paddingTop: 8 },
});
