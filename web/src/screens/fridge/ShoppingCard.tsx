import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Card, CardHeader, Field, Note } from "../../ui/controls";
import { Pills, Toggles } from "../../ui/Pills";
import { Scroller, usePanes } from "../../ui/Scroller";
import { showError } from "../../ui/toast";
import { emptied } from "../../ui/typed";
import { useBusy } from "../../ui/useBusy";
import { type Item, join, type Need, neededFor, recipesOf } from "./shopping";
import { StoresSheet } from "./StoresSheet";

const storeKey = "store"; // every screen remembers its own store

export function ShoppingCard() {
  const panes = usePanes();
  const { data: all, error } = useData("fridge", () => unwrap(api.GET("/api/shopping")));
  const { data: stores } = useData("stores", () => unwrap(api.GET("/api/stores")));
  const [picked, setPicked] = useState(() => localStorage.getItem(storeKey) ?? "");
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState("");
  const [picks, setPicks] = useState<number[]>([]);
  const recipes = recipesOf(all?.filter((item) => !item.is_bought) ?? []);
  const chosen = picks.filter((id) => recipes.some((recipe) => recipe.id === id));
  if (all && chosen.length < picks.length) setPicks(chosen); // the others need nothing any more. The filter must not come back later
  const items = all && neededFor(all, chosen);
  const mapped = stores?.filter(({ aisles }) => aisles.length > 0) ?? []; // without aisles there is no way through the store
  const store = mapped.find(({ id }) => String(id) === picked);
  const pick = (id: string) => {
    localStorage.setItem(storeKey, id);
    setPicked(id);
  };
  const add = async () => {
    if (name.trim() === "") return;
    await change("fridge", api.POST("/api/shopping", { body: { name, store_category: "other" } }));
    setName(emptied(name));
  };
  const submit = () => {
    add().catch(showError);
  };
  return (
    <Card style={panes ? styles.pane : undefined}>
      <CardHeader icon="cart" title="Shopping list">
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
      <Scroller style={styles.list}>
        {error && !all && <Note>Could not load the list: {error}</Note>}
        {all?.length === 0 && <Note>Nothing to buy. Plan a recipe to put its ingredients here.</Note>}
        {recipes.length > 0 && <Toggles label="Only for" options={recipes} chosen={chosen} onChange={setPicks} />}
        {mapped.length > 0 && (
          <Pills
            label="Order"
            options={[{ value: "", label: "By type" }, ...mapped.map(({ id, name }) => ({ value: String(id), label: name }))]}
            value={store ? picked : ""}
            onChange={pick}
          />
        )}
        {store && items && <Route key={store.id} store={store.id} open={items.filter((item) => !item.is_bought)} />}
        {items && join(items.filter((item) => !store || item.is_bought)).map((need) => <Row key={need.key} need={need} />)}
        {all?.some((item) => item.is_bought) && (
          <Button
            label="Clear bought items"
            onPress={() => {
              change("fridge", api.POST("/api/shopping/clear-bought")).catch(showError);
            }}
          />
        )}
      </Scroller>
      {editing && <StoresSheet onClose={() => setEditing(false)} />}
    </Card>
  );
}

/**
 * The open items in walking order. Gemini places new items, which can take some seconds. The route is older than the
 * list until then, so it only tells where an item is, and the list tells which ones are open.
 */
function Route({ store, open }: { store: number; open: Item[] }) {
  const { data: route, error } = useData("fridge stores", () => unwrap(api.GET("/api/stores/{id}/route", { params: { path: { id: store } } })));
  if (!route) return <Note>{error ?? "Finding the way…"}</Note>;
  const placed = new Set(route.stops.flatMap(({ items }) => items.map(({ id }) => id)));
  const stops = [
    ...route.stops.map(({ aisle, items }) => ({ aisle, items: open.filter(({ id }) => items.some((item) => item.id === id)) })),
    { aisle: "Somewhere else", items: open.filter(({ id }) => !placed.has(id)) },
  ].filter(({ items }) => items.length > 0);
  return (
    <>
      {route.busy && <Note>Gemini is busy, so new items have no place yet.</Note>}
      {stops.map((stop, index) => (
        <View key={index} role="group" aria-label={stop.aisle} style={styles.stop}>
          <Text style={styles.aisle}>{stop.aisle}</Text>
          {join(stop.items).map((need) => (
            <Row key={need.key} need={need} />
          ))}
        </View>
      ))}
    </>
  );
}

function Row({ need }: { need: Need }) {
  const { name, detail, isBought: bought, ids } = need;
  const [busy, run] = useBusy(); // the first time, Gemini looks what this is in the fridge
  const tick = () => change("fridge", api.PATCH("/api/shopping", { body: { ids, is_bought: !bought } })); // all at once, so the row stays one
  const remove = async () => {
    for (const id of ids) await change("fridge", api.DELETE("/api/shopping/{id}", { params: { path: { id } } }));
  };
  return (
    <View style={styles.row}>
      <Pressable
        role="checkbox"
        aria-label={name}
        aria-checked={bought}
        disabled={busy}
        style={[styles.item, busy && styles.busy]}
        onPress={() => run(tick)}
      >
        <View style={[styles.box, bought && styles.checked]}>{bought && <Text style={styles.tick}>✓</Text>}</View>
        <View style={styles.fill}>
          <Text style={[styles.name, bought && styles.bought]}>{name}</Text>
          {detail !== "" && <Text style={styles.detail}>{detail}</Text>}
        </View>
      </Pressable>
      <Button
        label="✕"
        name={`Remove ${name} from the list`}
        disabled={busy}
        onPress={() => run(remove)}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  pane: { flex: 1, paddingTop: 6 },
  list: { gap: 8 },
  stop: { gap: 8 },
  aisle: { color: color.accent, fontSize: 14, fontWeight: "700", paddingTop: 6 },
  row: { flexDirection: "row", alignItems: "center", gap: 8 },
  item: { flex: 1, minWidth: 0, minHeight: 44, flexDirection: "row", alignItems: "center", gap: 10 },
  busy: { opacity: 0.5 },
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
