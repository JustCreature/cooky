import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Card, CardHeader, Field, Note } from "../../ui/controls";
import { Pills } from "../../ui/Pills";
import { showError } from "../../ui/toast";
import { StoresSheet } from "./StoresSheet";

type Item = Schemas["ShoppingItem"];

const storeKey = "store"; // every screen remembers its own store

export function ShoppingCard() {
  const { data: items, error } = useData("fridge", () => unwrap(api.GET("/api/shopping")));
  const { data: stores } = useData("stores", () => unwrap(api.GET("/api/stores")));
  const [picked, setPicked] = useState(() => localStorage.getItem(storeKey) ?? "");
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState("");
  const store = stores?.find(({ id, aisles }) => String(id) === picked && aisles.length > 0);
  const pick = (id: string) => {
    localStorage.setItem(storeKey, id);
    setPicked(id);
  };
  const add = async () => {
    if (name.trim() === "") return;
    await change("fridge", api.POST("/api/shopping", { body: { name, store_category: "other" } }));
    setName("");
  };
  const submit = () => {
    add().catch(showError);
  };
  return (
    <Card>
      <CardHeader icon="cart" title="Shopping list">
        {items?.some((item) => item.is_bought) && (
          <Button
            label="Clear"
            name="Clear bought items"
            onPress={() => {
              change("fridge", api.POST("/api/shopping/clear-bought")).catch(showError);
            }}
          />
        )}
        <Button label="Stores" name="Supermarkets" onPress={() => setEditing(true)} />
      </CardHeader>
      <View style={styles.row}>
        <Field
          aria-label="New shopping item"
          placeholder="Add an item"
          value={name}
          onChangeText={setName}
          onSubmitEditing={submit}
          submitBehavior="submit"
        />
        <Button label="Add" name="Add shopping item" onPress={submit} />
      </View>
      {error && !items && <Note>Could not load the list: {error}</Note>}
      {items?.length === 0 && <Note>Nothing to buy</Note>}
      {stores && stores.length > 0 && (
        <Pills
          label="Order"
          options={[{ value: "", label: "By type" }, ...stores.map(({ id, name }) => ({ value: String(id), label: name }))]}
          value={store ? picked : ""}
          onChange={pick}
        />
      )}
      {store && <Route key={store.id} store={store.id} />}
      {items?.filter((item) => !store || item.is_bought).map((item) => <Row key={item.id} item={item} />)}
      {editing && <StoresSheet onClose={() => setEditing(false)} />}
    </Card>
  );
}

/** The open items in walking order. Gemini places new items, which can take some seconds. */
function Route({ store }: { store: number }) {
  const { data: route, error } = useData("fridge stores", () => unwrap(api.GET("/api/stores/{id}/route", { params: { path: { id: store } } })));
  if (!route) return <Note>{error ?? "Finding the way…"}</Note>;
  const stops = route.others.length > 0 ? [...route.stops, { aisle: "Somewhere else", items: route.others }] : route.stops;
  return (
    <>
      {route.busy && <Note>Gemini is busy, so new items have no place yet.</Note>}
      {stops.map((stop, index) => (
        <View key={index} role="group" aria-label={stop.aisle} style={styles.stop}>
          <Text style={styles.aisle}>{stop.aisle}</Text>
          {stop.items.map((item) => (
            <Row key={item.id} item={item} />
          ))}
        </View>
      ))}
    </>
  );
}

function Row({ item }: { item: Item }) {
  const params = { path: { id: item.id } };
  const bought = item.is_bought;
  return (
    <View style={styles.row}>
      <Pressable
        role="checkbox"
        aria-label={item.name}
        aria-checked={bought}
        style={styles.item}
        onPress={() => {
          change("fridge", api.PATCH("/api/shopping/{id}", { params, body: { is_bought: !bought } })).catch(showError);
        }}
      >
        <View style={[styles.box, bought && styles.checked]}>{bought && <Text style={styles.tick}>✓</Text>}</View>
        <View style={styles.fill}>
          <Text style={[styles.name, bought && styles.bought]}>{item.name}</Text>
          {(item.quantity || item.recipe_title) && (
            <Text style={styles.detail}>{[item.quantity, item.recipe_title].filter(Boolean).join(" · ")}</Text>
          )}
        </View>
      </Pressable>
      <Button
        label="✕"
        name={`Remove ${item.name} from the list`}
        onPress={() => {
          change("fridge", api.DELETE("/api/shopping/{id}", { params })).catch(showError);
        }}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  stop: { gap: 8 },
  aisle: { color: color.accent, fontSize: 14, fontWeight: "700", paddingTop: 6 },
  row: { flexDirection: "row", alignItems: "center", gap: 8 },
  item: { flex: 1, minWidth: 0, minHeight: 44, flexDirection: "row", alignItems: "center", gap: 10 },
  box: {
    width: 24,
    height: 24,
    alignItems: "center",
    justifyContent: "center",
    borderWidth: 2,
    borderColor: color.muted,
    borderRadius: 7,
  },
  checked: { backgroundColor: color.green, borderColor: color.green },
  tick: { color: color.onAccent, fontWeight: "800" },
  fill: { flex: 1, minWidth: 0 },
  name: { color: color.text, fontSize: 16 },
  bought: { color: color.muted, textDecorationLine: "line-through" },
  detail: { color: color.muted, fontSize: 13 },
});
