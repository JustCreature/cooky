import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { abandonCooking, startCooking, useCooking } from "../../cooking/CookingContext";
import { elapsed, type Session } from "../../cooking/timers";
import { open } from "../../shell/tabs";
import { color } from "../../theme";
import { copyText } from "../../ui/clipboard";
import { Button, Card, CardHeader, Note } from "../../ui/controls";
import { Estimated } from "../../ui/Estimated";
import { Icon } from "../../ui/Icon";
import { describeOrigin } from "../../ui/origin";
import { Scroller } from "../../ui/Scroller";
import { showToast } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";
import { lackOf } from "../macros/receipt";
import { type Action, ActionBar, smallFrom, undoAndRedo, useFolded } from "./ActionBar";
import { AskDrawer } from "./AskDrawer";
import { Elapsed } from "./Elapsed";
import { FinishSheet } from "./FinishSheet";
import { Improvisation } from "./Improvisation";
import { useLayout } from "./layout";
import { RecipeEditor } from "./RecipeEditor";
import { StepCard } from "./StepCard";
import { UsedCard } from "./UsedCard";

type Recipe = Schemas["Recipe"];

export function RecipeDetail({ id }: { id: number }) {
  const { data: recipe, error } = useData(
    "recipes fridge",
    () => unwrap(api.GET("/api/recipes/{id}", { params: { path: { id } } })),
    id,
  );
  const active = useCooking().session;
  const session = active?.recipe_id === id ? active : undefined;
  const [reading, setReading] = useState(false);
  const [editing, setEditing] = useState(false);
  const { panes } = useLayout();
  const page = [styles.page, panes && styles.fill];

  if (!recipe) {
    return (
      <Card>
        <Note>{error ? `Could not open this recipe: ${error}` : "Loading…"}</Note>
        {error && <Button label="All recipes" onPress={() => open("cook")} />}
      </Card>
    );
  }
  if (recipe.is_draft) return <Improvisation id={id} />;
  if (editing) {
    return (
      <View style={page}>
        <RecipeEditor recipe={recipe} onClose={() => setEditing(false)} />
      </View>
    );
  }
  return (
    <View style={page}>
      <Header recipe={recipe} session={session} reading={reading} onToggle={() => setReading(!reading)} onEdit={() => setEditing(true)} />
      {reading ? (
        <FullRecipe recipe={recipe} />
      ) : (
        <View style={[styles.columns, panes && styles.row]}>
          <View style={panes ? styles.ingredients : undefined}>
            <Scroller style={styles.steps}>
              <Card>
                <Ingredients recipe={recipe} />
              </Card>
              {session && <UsedCard session={session} />}
            </Scroller>
          </View>
          <View style={panes ? styles.fill : undefined}>
            <Scroller style={styles.steps}>
              {recipe.steps.map((step) => (
                <StepCard key={step.step_num} step={step} timer={session?.timers.find((timer) => timer.step_num === step.step_num)} />
              ))}
            </Scroller>
          </View>
        </View>
      )}
    </View>
  );
}

interface HeaderProps {
  recipe: Recipe;
  session?: Session;
  reading: boolean;
  onToggle: () => void;
  onEdit: () => void;
}

function Header({ recipe, session, reading, onToggle, onEdit }: HeaderProps) {
  const [asking, setAsking] = useState(false);
  const [finishing, setFinishing] = useState<Session>();
  const details = useFolded();
  const [folded] = details;
  const { room } = useLayout();
  const params = { path: { id: recipe.id } };
  const [busy, run] = useBusy();
  const copy = async () => {
    // Browsers hide the clipboard on plain http:// addresses.
    if (!window.isSecureContext) throw new Error("Copying needs the https:// address of Kitchen Hub");
    // Loaded now, so that the prompt has the current step and the time left.
    await copyText(unwrap(api.GET("/api/recipes/{id}/prompt", { params })).then(({ text }) => text));
    showToast("Copied. Paste it into Gemini.");
  };
  const remove = async () => {
    if (!window.confirm(`Delete ${recipe.title}?`)) return;
    await change("recipes fridge", api.DELETE("/api/recipes/{id}", { params }));
    open("cook");
  };
  const plan = async () => {
    await change("recipes fridge", api.PATCH("/api/recipes/{id}", { params, body: { is_planned: !recipe.is_planned } }));
    const planned = recipe.from_fridge ? "Planned. Everything is at home." : "Planned. What is missing is on the shopping list.";
    showToast(recipe.is_planned ? "Off the plan and off the shopping list." : planned);
  };
  const favor = () => change("recipes", api.PATCH("/api/recipes/{id}", { params, body: { is_favorite: !recipe.is_favorite } }));
  const lock = () => change("recipes", api.PUT("/api/recipes/{id}/lock", { params, body: { locked: !recipe.is_locked } }));
  const abandon = () => {
    if (window.confirm("Stop cooking without finishing?")) abandonCooking();
  };
  const { is_locked, is_planned, is_favorite, title } = recipe;
  const cooking = session !== undefined;
  const actions: Action[] = [
    cooking
      ? { label: "Finish", kind: "primary", from: 0, onPress: () => setFinishing(session) }
      : { label: "Start cooking", kind: "primary", from: 0, disabled: busy, onPress: () => run(() => startCooking(recipe.id)) },
  ];
  if (!cooking) actions.push({ label: is_planned ? "Take off the plan" : "Plan", icon: "cart", from: 690, disabled: busy, onPress: () => run(plan) });
  actions.push(
    { label: "Ask Gemini", icon: "sparkles", from: cooking ? 640 : 840, onPress: () => setAsking(true) },
    ...undoAndRedo(recipe, busy || is_locked, run),
    { label: is_locked ? "Unlock recipe" : "Lock recipe", icon: is_locked ? "lock" : "unlock", bare: true, active: is_locked, from: smallFrom, disabled: busy, onPress: () => run(lock) },
  );
  const deleting: Action = { label: "Delete", name: "Delete recipe", icon: "remove", kind: "danger", bare: true, from: smallFrom, disabled: busy, onPress: () => run(remove) };
  if (!cooking && !is_locked) actions.push(deleting);
  if (!is_locked) actions.push({ label: "Edit", name: "Edit recipe", icon: "edit", onPress: onEdit });
  actions.push(
    { label: reading ? "Show steps" : "Full recipe", icon: "list", onPress: onToggle },
    { label: is_favorite ? "Remove from favorites" : "Add to favorites", icon: "star", disabled: busy, onPress: () => run(favor) },
    { label: "Copy prompt", icon: "copy", onPress: () => run(copy) },
  );
  if (cooking) actions.push({ label: "Stop cooking", icon: "stop", kind: "danger", onPress: abandon });
  return (
    <Card style={styles.header}>
      {!folded && (
        <View style={styles.titleRow}>
          <View style={styles.fill}>
            <Text style={cooking ? styles.badge : styles.meta}>
              {cooking ? "ACTIVE COOKING" : `${is_planned ? "Planned · " : ""}${recipe.servings} servings · ${Math.round(recipe.est_total_sec / 60)} min`}
            </Text>
            <Text role="heading" style={styles.title}>{title}</Text>
          </View>
          {is_favorite && <Text style={styles.star}>★</Text>}
          {is_locked && room < smallFrom && (
            <View role="img" aria-label="Locked">
              <Icon name="lock" color={color.muted} size={20} />
            </View>
          )}
        </View>
      )}
      <ActionBar details={details} actions={actions} time={session && <Elapsed seconds={(now) => elapsed(session, now)} />} />
      <AskDrawer recipe={recipe} visible={asking} onClose={() => setAsking(false)} />
      {finishing && <FinishSheet session={session ?? finishing} estimate={recipe.est_total_sec} locked={recipe.is_locked} incomplete={recipe.nutrition.missing.some(({ reason }) => reason !== "nutrition")} onClose={() => setFinishing(undefined)} />}
    </Card>
  );
}

function Ingredients({ recipe }: { recipe: Recipe }) {
  return (
    <>
      <CardHeader icon="list" title="Ingredients" />
      {recipe.ingredients.length === 0 && <Note>No ingredients listed</Note>}
      {recipe.ingredients.map((item, index) => {
        const quantity = `${item.amount} ${item.unit}`;
        const lacks = recipe.nutrition.missing.find(({ name, amount }) => name === item.name && amount === quantity);
        return (
          <View key={index} style={styles.ingredient}>
            <View style={styles.fill}>
              <Text style={styles.name}>{item.name}</Text>
              {lacks && <Text style={styles.missing}>{lackOf(lacks.reason, quantity)}</Text>}
            </View>
            {item.is_estimated && <Estimated name={item.name} />}
            {item.amount > 0 && <Text style={styles.amount}>{quantity}</Text>}
          </View>
        );
      })}
      <Nutrition recipe={recipe} />
    </>
  );
}

function Nutrition({ recipe }: { recipe: Recipe }) {
  const { kcal, protein, missing } = recipe.nutrition;
  if (kcal === 0) return null;
  const share = (value: number) => Math.round(value / recipe.servings);
  return (
    <Text style={styles.meta}>
      {`${missing.length > 0 ? "at least " : ""}${share(kcal)} kcal · ${share(protein)} g protein per serving\n${describeOrigin(recipe.nutrition)}`}
    </Text>
  );
}

function FullRecipe({ recipe }: { recipe: Recipe }) {
  const { panes } = useLayout();
  return (
    <Card style={panes ? styles.fill : undefined}>
      <Scroller style={styles.reading}>
        <Ingredients recipe={recipe} />
        <CardHeader icon="cook" title="Method" />
        {recipe.steps.map((step) => (
          <View key={step.step_num} style={styles.method}>
            <Text style={styles.methodTitle}>{`${step.step_num}. ${step.title}`}</Text>
            <Text style={styles.methodText}>{step.text}</Text>
          </View>
        ))}
      </Scroller>
    </Card>
  );
}

const styles = StyleSheet.create({
  page: { gap: 12 },
  fill: { flex: 1, minWidth: 0 },
  columns: { gap: 12 },
  row: { flex: 1, flexDirection: "row" },
  header: { padding: 12 },
  ingredients: { width: 270 },
  steps: { gap: 10 },
  titleRow: { paddingHorizontal: 4, flexDirection: "row", alignItems: "center", gap: 12 },
  star: { color: color.accent, fontSize: 18 },
  title: { color: color.text, fontSize: 20, fontWeight: "700" },
  badge: { color: color.accent, fontSize: 13, fontWeight: "700", letterSpacing: 1 },
  meta: { color: color.muted, fontSize: 13 },
  missing: { color: color.accent, fontSize: 13 },
  ingredient: {
    flexDirection: "row",
    gap: 10,
    paddingVertical: 9,
    borderTopWidth: 1,
    borderColor: color.border,
  },
  name: { color: color.text, fontSize: 16 },
  amount: { color: color.muted, fontSize: 16 },
  reading: { gap: 8, padding: 8 },
  method: { gap: 6, paddingVertical: 10 },
  methodTitle: { color: color.text, fontSize: 19, fontWeight: "700" },
  methodText: { color: color.text, fontSize: 18, lineHeight: 28 },
});
