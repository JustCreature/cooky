import { useState } from "react";
import { Pressable, StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { useCooking } from "../../cooking/CookingContext";
import { formatSeconds } from "../../cooking/timers";
import { open } from "../../shell/tabs";
import { color, compactWidth, radius } from "../../theme";
import { Card, Note } from "../../ui/controls";
import { RecipeDetail } from "./RecipeDetail";
import { WishForm } from "./WishForm";

type Summary = Schemas["RecipeSummary"];

const filters = {
  All: () => true,
  Planned: (recipe: Summary) => recipe.status === "planned",
  Cooked: (recipe: Summary) => recipe.status === "cooked",
  Favorites: (recipe: Summary) => recipe.is_favorite,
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
  const { data, error } = useData("recipes", () => unwrap(api.GET("/api/recipes")));
  const recipes = data?.filter(filters[filter]);
  const sidebar = selected !== undefined;
  return (
    <Card style={styles.library}>
      <Text role="heading" style={styles.heading}>Recipes</Text>
      {!sidebar && <WishForm />}
      <View role="radiogroup" aria-label="Filter recipes" style={styles.filters}>
        {(Object.keys(filters) as Filter[]).map((name) => (
          <Pressable
            key={name}
            role="radio"
            aria-label={name}
            aria-checked={name === filter}
            onPress={() => setFilter(name)}
            style={[styles.filter, name === filter && styles.active]}
          >
            <Text style={[styles.filterText, name === filter && styles.activeText]}>{name}</Text>
          </Pressable>
        ))}
      </View>
      {error && !data && <Note>Could not load recipes: {error}</Note>}
      {recipes?.length === 0 && <Note>{filter === "All" ? "No recipes yet" : "No recipes match this filter"}</Note>}
      <View style={sidebar ? styles.list : styles.grid}>
        {recipes?.map((recipe) => (
          <RecipeTile key={recipe.id} recipe={recipe} selected={recipe.id === selected} wide={!sidebar} />
        ))}
      </View>
    </Card>
  );
}

function RecipeTile({ recipe, selected, wide }: { recipe: Summary; selected: boolean; wide: boolean }) {
  const { session } = useCooking();
  const cooking = session?.recipe_id === recipe.id;
  return (
    <Pressable
      role="link"
      aria-label={recipe.title}
      onPress={() => open("cook", recipe.id)}
      style={[styles.tile, wide && styles.wideTile, selected && styles.active]}
    >
      <View style={styles.tileRow}>
        <Text style={styles.tileTitle}>{recipe.title}</Text>
        {recipe.is_favorite && <Text style={styles.star}>★</Text>}
      </View>
      <Text style={styles.meta}>
        <Text style={cooking ? styles.activeText : undefined}>
          {cooking ? "Cooking now" : recipe.status === "cooked" ? "Cooked" : "Planned"}
        </Text>
        {recipe.est_total_sec > 0 && ` · ${Math.round(recipe.est_total_sec / 60)} min`}
        {recipe.last_actual_sec !== undefined && ` · took ${formatSeconds(recipe.last_actual_sec)}`}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  split: { flexDirection: "row", alignItems: "flex-start", gap: 12 },
  sidebar: { width: 270 },
  detail: { flex: 1, minWidth: 0 },
  library: { gap: 12 },
  heading: { color: color.text, fontSize: 22, fontWeight: "700" },
  filters: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  filter: {
    minHeight: 40,
    paddingHorizontal: 12,
    justifyContent: "center",
    backgroundColor: color.control,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: 999,
  },
  active: { backgroundColor: color.accentSoft, borderColor: color.accent },
  filterText: { color: color.muted, fontSize: 14, fontWeight: "600" },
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
