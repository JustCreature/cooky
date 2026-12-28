import { useState } from "react";
import { Pressable, StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { useCooking } from "../../cooking/CookingContext";
import { formatSeconds } from "../../cooking/timers";
import { open } from "../../shell/tabs";
import { color, compactWidth, radius } from "../../theme";
import { Card, Note } from "../../ui/controls";
import { Icon } from "../../ui/Icon";
import { plain, Pills } from "../../ui/Pills";
import { LanguageButton, LanguageSheet } from "./LanguageSheet";
import { RecipeDetail } from "./RecipeDetail";
import { WishForm } from "./WishForm";

type Summary = Schemas["RecipeSummary"];

const filters = {
  All: () => true,
  Planned: (recipe: Summary) => recipe.is_planned,
  Cooked: (recipe: Summary) => recipe.is_cooked,
  Favorites: (recipe: Summary) => recipe.is_favorite,
  "Under 20m": (recipe: Summary) => recipe.est_total_sec > 0 && recipe.est_total_sec <= 1200,
  "From fridge": (recipe: Summary) => recipe.from_fridge,
};
type Filter = keyof typeof filters;

/** Library grid without a selection; a sidebar next to the recipe on wide screens; only the recipe on narrow ones. */
export function CookScreen({ recipeId }: { recipeId?: number }) {
  const compact = useWindowDimensions().width < compactWidth;
  if (recipeId === undefined) return <Library />;
  return (
    <View style={styles.split}>
      {!compact && (
        <View style={styles.sidebar}>
          <Library selected={recipeId} />
        </View>
      )}
      <View style={styles.detail}>
        <RecipeDetail key={recipeId} id={recipeId} />
      </View>
    </View>
  );
}

function Library({ selected }: { selected?: number }) {
  const [filter, setFilter] = useState<Filter>("All");
  const [choosing, setChoosing] = useState(false);
  const { data, error } = useData("recipes fridge", () => unwrap(api.GET("/api/recipes")));
  const recipes = data?.filter(filters[filter]);
  const sidebar = selected !== undefined;
  return (
    <Card style={styles.library}>
      <View style={styles.titleRow}>
        <Text role="heading" style={styles.heading}>Recipes</Text>
        {!sidebar && <LanguageButton onPress={() => setChoosing(true)} />}
      </View>
      {!sidebar && <WishForm />}
      <Pills label="Filter recipes" options={plain(Object.keys(filters) as Filter[])} value={filter} onChange={setFilter} />
      {error && !data && <Note>Could not load recipes: {error}</Note>}
      {recipes?.length === 0 && <Note>{filter === "All" ? "No recipes yet" : "No recipes match this filter"}</Note>}
      <View style={sidebar ? styles.list : styles.grid}>
        {recipes?.map((recipe) => (
          <RecipeTile key={recipe.id} recipe={recipe} selected={recipe.id === selected} wide={!sidebar} />
        ))}
      </View>
      {choosing && <LanguageSheet onClose={() => setChoosing(false)} />}
    </Card>
  );
}

function RecipeTile({ recipe, selected, wide }: { recipe: Summary; selected: boolean; wide: boolean }) {
  const { session } = useCooking();
  const cooking = session?.recipe_id === recipe.id;
  const state = cooking ? "Cooking now" : recipe.is_planned ? "Planned" : recipe.is_cooked ? "Cooked" : "";
  const facts = [
    recipe.est_total_sec > 0 && `${Math.round(recipe.est_total_sec / 60)} min`,
    recipe.last_actual_sec !== undefined && `took ${formatSeconds(recipe.last_actual_sec)}`,
  ];
  return (
    <Pressable
      role="link"
      aria-label={recipe.title}
      onPress={() => open("cook", recipe.id)}
      style={[styles.tile, wide && styles.wideTile, selected && styles.active]}
    >
      <View style={styles.tileRow}>
        <Text style={styles.tileTitle}>{recipe.title}</Text>
        {recipe.is_locked && <Icon name="lock" color={color.muted} size={16} />}
        {recipe.is_favorite && <Text style={styles.star}>★</Text>}
      </View>
      <Text style={styles.meta}>
        <Text style={cooking || recipe.is_planned ? styles.activeText : undefined}>{state}</Text>
        {(state ? " · " : "") + facts.filter(Boolean).join(" · ")}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  split: { flexDirection: "row", alignItems: "flex-start", gap: 12 },
  sidebar: { width: 270 },
  detail: { flex: 1, minWidth: 0 },
  library: { gap: 12 },
  titleRow: { flexDirection: "row", alignItems: "center", gap: 10 },
  heading: { flex: 1, color: color.text, fontSize: 22, fontWeight: "700" },
  active: { backgroundColor: color.accentSoft, borderColor: color.accent },
  activeText: { color: color.accent },
  list: { gap: 8 },
  grid: { flexDirection: "row", flexWrap: "wrap", gap: 12 },
  tile: {
    minHeight: 60,
    padding: 12,
    gap: 4,
    justifyContent: "center",
    backgroundColor: color.control,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.control,
  },
  wideTile: { flexGrow: 1, flexBasis: 280, maxWidth: 480, minHeight: 84 },
  tileRow: { flexDirection: "row", gap: 8 },
  tileTitle: { flex: 1, color: color.text, fontSize: 16, fontWeight: "600" },
  star: { color: color.accent, fontSize: 16 },
  meta: { color: color.muted, fontSize: 13 },
});
