import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { spent } from "../../cooking/timers";
import { open } from "../../shell/tabs";
import { color } from "../../theme";
import { Button, Card, CardHeader, Field, Note } from "../../ui/controls";
import { Estimated } from "../../ui/Estimated";
import { readAmount } from "../../ui/numbers";
import { clockTime } from "../../ui/time";
import { Scroller } from "../../ui/Scroller";
import { showError, showToast } from "../../ui/toast";
import { emptied } from "../../ui/typed";
import { useBusy } from "../../ui/useBusy";
import { type Action, ActionBar, smallFrom, undoAndRedo, useFolded } from "./ActionBar";
import { EatenSheet } from "./EatenSheet";
import { Elapsed } from "./Elapsed";
import { everywhere, type Improvised, kcalOf } from "./improvised";
import { useLayout } from "./layout";
import { SplitSheet } from "./SplitSheet";

type CookingNote = Schemas["CookingNote"];

/** A dish without a recipe. It is never over: people pause it, go on, correct it, and have its recipe written when they like. */
export function Improvisation({ id }: { id: number }) {
  const { data: dish, error } = useData(everywhere, () => unwrap(api.GET("/api/improvisations/{id}", { params: { path: { id } } })), id);
  const { panes } = useLayout();
  if (!dish) {
    return (
      <Card>
        <Note>{error ? `Could not open this improvisation: ${error}` : "Loading…"}</Note>
        {error && <Button label="All recipes" onPress={() => open("cook")} />}
      </Card>
    );
  }
  return (
    <View style={[styles.page, panes && styles.fill]}>
      <Header dish={dish} />
      <View style={[styles.columns, panes && styles.wide]}>
        <View style={panes ? styles.fill : undefined}>
          <Log dish={dish} />
        </View>
        <View style={panes ? styles.side : undefined}>
          <InTheDish dish={dish} />
        </View>
      </View>
    </View>
  );
}

function Header({ dish }: { dish: Improvised }) {
  const { id, title, cooking_since, writing, recipe_id, notes, eaten } = dish;
  const [sheet, setSheet] = useState<"eaten" | "split">();
  const details = useFolded(id);
  const [folded] = details;
  const [busy, run] = useBusy();
  const params = { path: { id } };
  const cooking = cooking_since !== undefined;
  const write = async () => {
    await change("cooking", api.POST("/api/improvisations/{id}/write", { params, body: {} }));
    showToast("The recipe will be here in a minute.");
  };
  const remove = async () => {
    if (!window.confirm(`Delete ${title} with all of its notes? Its recipe and the food diary stay.`)) return;
    await change(everywhere, api.DELETE("/api/improvisations/{id}", { params }));
    open("cook");
  };
  const goOn = () => run(() => change(everywhere, api.POST("/api/improvisations/{id}/continue", { params })));
  const written: Action = {
    label: writing === "queued" ? "Writing…" : recipe_id === undefined ? "Write the recipe" : "Write it again",
    icon: "sparkles",
    kind: !cooking && recipe_id === undefined ? "primary" : undefined,
    disabled: busy || writing === "queued" || !notes.some(({ kind }) => kind === "said"),
    from: recipe_id === undefined || writing === "queued" ? 700 : undefined,
    onPress: () => run(write),
  };
  const actions: Action[] = [
    cooking
      ? { label: "Finish", kind: "primary", from: 0, onPress: () => setSheet("eaten") }
      : { label: "Continue", icon: "play", kind: "primary", from: 0, disabled: busy, onPress: goOn },
    written,
    ...undoAndRedo(dish, busy, run),
    { label: "Delete", name: "Delete improvisation", icon: "remove", kind: "danger", bare: true, from: smallFrom, disabled: busy, onPress: () => run(remove) },
    { label: "Split or merge", icon: "split", onPress: () => setSheet("split") },
  ];
  if (recipe_id !== undefined) actions.splice(1, 0, { label: "Open the recipe", icon: "cook", from: writing === "queued" ? undefined : 700, onPress: () => open("cook", recipe_id) });
  if (!cooking) actions.push({ label: eaten.length > 0 ? "Change who ate it" : "Log the meal", icon: "macros", onPress: () => setSheet("eaten") });
  return (
    <Card style={styles.header}>
      {!folded && (
        <>
          <View style={[styles.row, styles.names]}>
            <Text style={[styles.badge, !cooking && styles.paused]}>{cooking ? "IMPROVISATION · COOKING NOW" : "IMPROVISATION · PAUSED"}</Text>
            <Name key={title} dish={dish} />
          </View>
          <NoteForm id={id} />
        </>
      )}
      <ActionBar details={details} actions={actions} time={<Elapsed seconds={(now) => spent(dish, now)} paused={!cooking} />} />
      {writing === "failed" && <Note>Gemini could not write the recipe. Your notes are safe, so try it again later.</Note>}
      {sheet === "eaten" && <EatenSheet dish={dish} onClose={() => setSheet(undefined)} />}
      {sheet === "split" && <SplitSheet dish={dish} onClose={() => setSheet(undefined)} />}
    </Card>
  );
}

/** The app finds a name by itself, until somebody types one. */
function Name({ dish: { id, title } }: { dish: Improvised }) {
  const [text, setText] = useState(title);
  const save = () => {
    const name = text.trim();
    if (name === "") setText(title);
    if (name === "" || name === title) return;
    change(everywhere, api.PATCH("/api/recipes/{id}", { params: { path: { id } }, body: { title: name } })).catch(showError);
  };
  return <Field aria-label="Name of this dish" maxLength={200} value={text} onChangeText={setText} onBlur={save} onSubmitEditing={save} style={styles.title} />;
}

function NoteForm({ id }: { id: number }) {
  const [text, setText] = useState("");
  const [busy, run] = useBusy();
  const save = () =>
    run(async () => {
      if (text.trim() === "") return;
      await change("cooking", api.POST("/api/improvisations/{id}/notes", { params: { path: { id } }, body: { text } }));
      setText(emptied(text));
    });
  return (
    <View style={styles.row}>
      <Field aria-label="What do you do or add?" placeholder="What do you do or add? 200 g of cream…" maxLength={1000} value={text} onChangeText={setText} onSubmitEditing={save} style={styles.field} />
      <Button label="Note" name="Save note" kind="primary" disabled={busy || text.trim() === ""} onPress={save} />
    </View>
  );
}

function Log({ dish: { id, notes } }: { dish: Improvised }) {
  const { panes } = useLayout();
  return (
    <Card style={panes ? styles.pane : undefined}>
      <CardHeader icon="list" title="What you did" />
      <Scroller>
        {notes.length === 0 && <Note>Say or type what you do and what you add, in your words. Timers that you start are written down as well.</Note>}
        <View role="list" aria-label="Notes">
          {notes.toReversed().map((note) => (
            <LogLine key={note.id} id={id} note={note} />
          ))}
        </View>
      </Scroller>
    </Card>
  );
}

function LogLine({ id, note }: { id: number; note: CookingNote }) {
  const [busy, run] = useBusy();
  const params = { path: { id, note: note.id } };
  return (
    <View role="listitem" style={[styles.line, styles.wrap]}>
      <Text style={styles.time}>{clockTime(new Date(note.at))}</Text>
      <View style={[styles.fill, styles.note]}>
        <Text style={note.kind === "timer" ? styles.timer : styles.text}>{note.kind === "timer" ? `⏱ ${note.text}` : note.text}</Text>
        {note.state === "failed" && <Text style={styles.warning}>Its ingredients are not in the dish</Text>}
      </View>
      {note.state === "pending" && <Text role="status" aria-label="Looking for ingredients" style={styles.time}>…</Text>}
      {note.state === "failed" && (
        <Button label="Try again" disabled={busy} onPress={() => run(() => change("cooking", api.POST("/api/improvisations/{id}/notes/{note}/read", { params })))} />
      )}
      <Button
        label="✕"
        name={`Remove note: ${note.text}`}
        disabled={busy}
        onPress={() => run(() => change("cooking", api.DELETE("/api/improvisations/{id}/notes/{note}", { params })))}
      />
    </View>
  );
}

function InTheDish({ dish }: { dish: Improvised }) {
  const { ingredients, notes, nutrition, unknown } = dish;
  const { panes } = useLayout();
  const waiting = notes.some(({ state }) => state === "pending");
  return (
    <Card style={panes ? styles.pane : undefined}>
      <CardHeader icon="scale" title="In the dish" />
      <Scroller>
        {ingredients.length === 0 && <Note>{waiting ? "Looking at your notes…" : "Nothing yet"}</Note>}
        {ingredients.map((item) => (
          <Ingredient key={item.id} id={dish.id} item={item} />
        ))}
        {ingredients.length > 0 && <Text style={[styles.time, styles.total]}>{kcalOf(nutrition.kcal, unknown)}</Text>}
      </Scroller>
    </Card>
  );
}

function Ingredient({ id, item }: { id: number; item: Improvised["ingredients"][number] }) {
  const [text, setText] = useState<string>(); // undefined while nobody is typing
  const edit = (ingredient: Schemas["IngredientChange"]) => {
    const body = { ingredients: [{ ...ingredient, id: item.id }] };
    change(everywhere, api.PATCH("/api/recipes/{id}", { params: { path: { id } }, body })).catch(showError);
  };
  const save = () => {
    setText(undefined);
    try {
      const amount = readAmount(text ?? "", item.name);
      if (amount !== undefined && amount !== item.amount) edit({ amount });
    } catch (error) {
      showError(error);
    }
  };
  return (
    <View style={styles.line}>
      <Text style={[styles.text, styles.fill]}>{item.name}</Text>
      {item.is_estimated && <Estimated name={item.name} />}
      <Field
        aria-label={`Amount of ${item.name}`}
        inputMode="decimal"
        placeholder="?"
        value={text ?? (item.amount > 0 ? String(item.amount) : "")}
        onChangeText={setText}
        onBlur={save}
        onSubmitEditing={save}
        style={styles.amount}
      />
      <Text style={styles.time}>{item.unit}</Text>
      <Button label="✕" name={`Remove ${item.name}`} onPress={() => edit({ remove: true })} />
    </View>
  );
}

const styles = StyleSheet.create({
  page: { gap: 12 },
  row: { flexDirection: "row", alignItems: "center", gap: 10 },
  fill: { flex: 1, minWidth: 0 },
  pane: { flex: 1, paddingTop: 6 },
  total: { paddingTop: 8 },
  header: { padding: 12 },
  names: { flexWrap: "wrap", rowGap: 4 },
  side: { width: 330 },
  columns: { gap: 12 },
  wide: { flex: 1, flexDirection: "row" },
  badge: { color: color.accent, fontSize: 13, fontWeight: "700", letterSpacing: 1 },
  paused: { color: color.muted },
  field: { minHeight: 40 },
  title: { minHeight: 40, flexBasis: 240, fontSize: 17, fontWeight: "700" },
  line: { flexDirection: "row", alignItems: "center", gap: 8, minHeight: 48, paddingVertical: 4, borderTopWidth: 1, borderColor: color.border },
  wrap: { flexWrap: "wrap", justifyContent: "flex-end" },
  note: { minWidth: 150, gap: 2 },
  time: { color: color.muted, fontSize: 13, fontVariant: ["tabular-nums"] },
  text: { color: color.text, fontSize: 16 },
  timer: { color: color.muted, fontSize: 15 },
  warning: { color: color.accent, fontSize: 13 },
  amount: { flexGrow: 0, flexShrink: 0, flexBasis: 66, paddingHorizontal: 8, textAlign: "right" },
});
