import { useState } from "react";
import { StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { abandonCooking, startCooking, useCooking, useServerNow } from "../../cooking/CookingContext";
import { elapsed, formatSeconds, type Session } from "../../cooking/timers";
import { open } from "../../shell/tabs";
import { color } from "../../theme";
import { copyText } from "../../ui/clipboard";
import { Button, Card, CardHeader, Note } from "../../ui/controls";
import { describeOrigin } from "../../ui/origin";
import { showError, showToast } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";
import { AskDrawer } from "./AskDrawer";
import { FinishSheet } from "./FinishSheet";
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
  const roomy = useWindowDimensions().width >= 1000;

  if (!recipe) {
    return (
      <Card>
        <Note>{error ? `Could not open this recipe: ${error}` : "Loading…"}</Note>
        {error && <Button label="All recipes" onPress={() => open("cook")} />}
      </Card>
    );
  }
  if (editing) {
    return (
      <View style={styles.page}>
        <RecipeEditor recipe={recipe} onClose={() => setEditing(false)} />
      </View>
    );
  }
  return (
    <View style={styles.page}>
      <Header recipe={recipe} session={session} reading={reading} onToggle={() => setReading(!reading)} onEdit={() => setEditing(true)} />
      {reading ? (
        <FullRecipe recipe={recipe} />
      ) : (
        <View style={[styles.columns, roomy && styles.row]}>
          <View style={[styles.steps, roomy && styles.ingredients]}>
            <Card>
              <Ingredients recipe={recipe} />
            </Card>
            {session && <UsedCard session={session} />}
          </View>
          <View style={[styles.steps, roomy && styles.fill]}>
            {recipe.steps.map((step) => (
              <StepCard key={step.step_num} step={step} timer={session?.timers.find((timer) => timer.step_num === step.step_num)} />
            ))}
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
  const lock = () => change("recipes", api.PUT("/api/recipes/{id}/lock", { params, body: { locked: !recipe.is_locked } }));
  const undo = async () => {
    await change("recipes fridge cooking", api.POST("/api/recipes/{id}/undo", { params }));
    showToast("The last change is undone.");
  };
  const abandon = () => {
    if (window.confirm("Stop cooking without finishing?")) abandonCooking();
  };
  return (
    <Card>
      <View style={styles.titleRow}>
        <View style={styles.fill}>
          <Text style={session ? styles.badge : styles.meta}>
            {session ? "ACTIVE COOKING" : `${recipe.is_planned ? "Planned · " : ""}${recipe.servings} servings · ${Math.round(recipe.est_total_sec / 60)} min`}
          </Text>
          <Text role="heading" style={styles.title}>{recipe.title}</Text>
        </View>
        {session && <Elapsed session={session} />}
        <Button
          icon={recipe.is_locked ? "lock" : "unlock"}
          label={recipe.is_locked ? "Locked" : ""}
          name={recipe.is_locked ? "Unlock recipe" : "Lock recipe"}
          disabled={busy}
          onPress={() => run(lock)}
        />
      </View>
      <View style={styles.actions}>
        {session ? (
          <Button label="Finish" kind="primary" onPress={() => setFinishing(session)} />
        ) : (
          <Button label="Start cooking" kind="primary" disabled={busy} onPress={() => run(() => startCooking(recipe.id))} />
        )}
        {!session && <Button label={recipe.is_planned ? "Take off the plan" : "Plan"} icon="cart" disabled={busy} onPress={() => run(plan)} />}
        {!recipe.is_locked && <Button label="Edit" name="Edit recipe" icon="edit" onPress={onEdit} />}
        {!recipe.is_locked && recipe.can_undo && <Button label="Undo" name="Undo the last change" icon="undo" disabled={busy} onPress={() => run(undo)} />}
        <Button label="Ask Gemini" icon="sparkles" onPress={() => setAsking(true)} />
        <Button
          label="Copy prompt"
          icon="copy"
          onPress={() => {
            copy().catch(showError);
          }}
        />
        <Button label={reading ? "Show steps" : "Full recipe"} onPress={onToggle} />
        <Button label="All recipes" onPress={() => open("cook")} />
        <Button
          label={recipe.is_favorite ? "★" : "☆"}
          name={recipe.is_favorite ? "Remove from favorites" : "Add to favorites"}
          onPress={() => {
            change("recipes", api.PATCH("/api/recipes/{id}", { params, body: { is_favorite: !recipe.is_favorite } })).catch(showError);
          }}
        />
        {session && <Button label="Stop" name="Stop cooking" kind="danger" onPress={abandon} />}
        {!session && !recipe.is_locked && (
          <Button
            label="Delete"
            name="Delete recipe"
            kind="danger"
            onPress={() => {
              remove().catch(showError);
            }}
          />
        )}
      </View>
      <AskDrawer recipe={recipe} visible={asking} onClose={() => setAsking(false)} />
      {finishing && <FinishSheet session={session ?? finishing} estimate={recipe.est_total_sec} locked={recipe.is_locked} onClose={() => setFinishing(undefined)} />}
    </Card>
  );
}

function Elapsed({ session }: { session: Session }) {
  const seconds = elapsed(session, useServerNow());
  return (
    <View>
      <Text style={styles.meta}>Elapsed</Text>
      <Text style={styles.elapsed}>{formatSeconds(seconds)}</Text>
    </View>
  );
}

function Ingredients({ recipe }: { recipe: Recipe }) {
  return (
    <>
      <CardHeader icon="list" title="Ingredients" />
      {recipe.ingredients.length === 0 && <Note>No ingredients listed</Note>}
      {recipe.ingredients.map((item, index) => (
        <View key={index} style={styles.ingredient}>
          <Text style={styles.name}>{item.name}</Text>
          {item.amount > 0 && <Text style={styles.amount}>{`${item.amount} ${item.unit}`}</Text>}
        </View>
      ))}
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
      {`${share(kcal)} kcal · ${share(protein)} g protein per serving`}
      {missing.length > 0 && `, without ${missing.join(", ")}`}
      {`\n${describeOrigin(recipe.nutrition)}`}
    </Text>
  );
}

function FullRecipe({ recipe }: { recipe: Recipe }) {
  return (
    <Card style={styles.reading}>
      <Ingredients recipe={recipe} />
      <CardHeader icon="cook" title="Method" />
      {recipe.steps.map((step) => (
        <View key={step.step_num} style={styles.method}>
          <Text style={styles.methodTitle}>{`${step.step_num}. ${step.title}`}</Text>
          <Text style={styles.methodText}>{step.text}</Text>
        </View>
      ))}
    </Card>
  );
}

const styles = StyleSheet.create({
  page: { gap: 12 },
  fill: { flex: 1, minWidth: 0 },
  columns: { gap: 12 },
  row: { flexDirection: "row", alignItems: "flex-start" },
  ingredients: { width: 270 },
  steps: { gap: 10 },
  titleRow: { flexDirection: "row", alignItems: "center", gap: 16 },
  title: { color: color.text, fontSize: 26, fontWeight: "700" },
  badge: { color: color.accent, fontSize: 13, fontWeight: "700", letterSpacing: 1 },
  meta: { color: color.muted, fontSize: 13 },
  elapsed: { color: color.accent, fontSize: 24, fontWeight: "700", fontVariant: ["tabular-nums"] },
  actions: { flexDirection: "row", flexWrap: "wrap", gap: 8 },
  ingredient: {
    flexDirection: "row",
    gap: 10,
    paddingVertical: 9,
    borderTopWidth: 1,
    borderColor: color.border,
  },
  name: { flex: 1, color: color.text, fontSize: 16 },
  amount: { color: color.muted, fontSize: 16 },
  reading: { padding: 24 },
  method: { gap: 6, paddingVertical: 10 },
  methodTitle: { color: color.text, fontSize: 19, fontWeight: "700" },
  methodText: { color: color.text, fontSize: 18, lineHeight: 28 },
});
