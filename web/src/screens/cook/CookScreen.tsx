import { type ReactNode, useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { useCooking, useServerNow } from "../../cooking/CookingContext";
import { formatSeconds, type Improvised, spent } from "../../cooking/timers";
import { open } from "../../shell/tabs";
import { color, radius } from "../../theme";
import { Button, Card, Note } from "../../ui/controls";
import { Icon } from "../../ui/Icon";
import { Menu } from "../../ui/Menu";
import { Scroller } from "../../ui/Scroller";
import { useBusy } from "../../ui/useBusy";
import { LanguageButton, LanguageSheet } from "./LanguageSheet";
import { useLayout } from "./layout";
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

/** All recipes without a selection. Next to an open recipe they are a narrow list, which people can hide. On narrow screens there is only the recipe. */
export function CookScreen({ recipeId }: { recipeId?: number }) {
  const { panes, listShown } = useLayout();
  const all = recipeId === undefined;
  return (
    <View style={[styles.split, panes && styles.panes]}>
      {/* The same list in both cases, so that it keeps its filter and its place. */}
      {(all || listShown) && (
        <View style={all ? styles.detail : styles.sidebar}>
          <Library selected={recipeId} />
        </View>
      )}
      {!all && (
        <View style={styles.detail}>
          <RecipeDetail key={recipeId} id={recipeId} />
        </View>
      )}
    </View>
  );
}

function Library({ selected }: { selected?: number }) {
  const { panes, toggleList } = useLayout();
  const [filter, setFilter] = useState<Filter>("All");
  const [choosing, setChoosing] = useState(false);
  const { data, error } = useData("recipes fridge", () => unwrap(api.GET("/api/recipes")));
  const recipes = data?.filter(filters[filter]);
  const sidebar = selected !== undefined;
  const { session, improvisations } = useCooking();
  const improvised = filter === "All" ? improvisations : [];
  const choices = (Object.keys(filters) as Filter[]).map((label) => ({ label, selected: label === filter, onPress: () => setFilter(label) }));
  return (
    <Card style={panes ? styles.pane : undefined}>
      <View style={styles.titleRow}>
        <Text role="heading" numberOfLines={1} style={styles.heading}>{filter === "All" ? "Recipes" : filter}</Text>
        <Menu name="Filter recipes" label={sidebar ? "" : "Filter"} icon="filter" active={filter !== "All"} items={choices} />
        {sidebar ? <Button label="" name="Hide the list" icon="left" onPress={toggleList} /> : <LanguageButton onPress={() => setChoosing(true)} />}
      </View>
      <Scroller style={styles.library}>
        {!sidebar && <WishForm />}
        {!sidebar && !session && <Improvise />}
        {error && !data && <Note>Could not load recipes: {error}</Note>}
        {recipes?.length === 0 && improvised.length === 0 && <Note>{filter === "All" ? "No recipes yet" : "No recipes match this filter"}</Note>}
        {improvised.length > 0 && (
          <>
            <Text role="heading" style={styles.section}>Improvisations</Text>
            <View role="list" aria-label="Improvisations" style={sidebar ? styles.list : styles.grid}>
              {improvised.map((dish) => (
                <ImprovisedTile key={dish.id} dish={dish} selected={dish.id === selected} wide={!sidebar} />
              ))}
            </View>
            {recipes && recipes.length > 0 && <Text role="heading" style={styles.section}>Recipes</Text>}
          </>
        )}
        <View style={sidebar ? styles.list : styles.grid}>
          {recipes?.map((recipe) => (
            <RecipeTile key={recipe.id} recipe={recipe} selected={recipe.id === selected} wide={!sidebar} />
          ))}
        </View>
      </Scroller>
      {choosing && <LanguageSheet onClose={() => setChoosing(false)} />}
    </Card>
  );
}

function ImprovisedTile({ dish, selected, wide }: { dish: Improvised; selected: boolean; wide: boolean }) {
  const now = useServerNow();
  const cooking = dish.cooking_since !== undefined;
  const facts = [formatSeconds(spent(dish, now)), dish.writing === "queued" ? "writing the recipe…" : dish.recipe_id !== undefined && "has a recipe"];
  return (
    <Tile title={dish.title} selected={selected} wide={wide} improvised onPress={() => open("cook", dish.id)}>
      <Text style={cooking ? styles.activeText : undefined}>{cooking ? "Cooking now" : "Paused"}</Text>
      {` · ${facts.filter(Boolean).join(" · ")}`}
    </Tile>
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
  const icons = (
    <>
      {recipe.is_locked && <Icon name="lock" color={color.muted} size={16} />}
      {recipe.is_favorite && <Text style={styles.star}>★</Text>}
    </>
  );
  return (
    <Tile title={recipe.title} icons={icons} selected={selected} wide={wide} onPress={() => open("cook", recipe.id)}>
      <Text style={cooking || recipe.is_planned ? styles.activeText : undefined}>{state}</Text>
      {(state ? " · " : "") + facts.filter(Boolean).join(" · ")}
    </Tile>
  );
}

interface TileProps {
  title: string;
  icons?: ReactNode;
  selected: boolean;
  wide: boolean;
  /** It looks different from a recipe. */
  improvised?: boolean;
  onPress: () => void;
  children: ReactNode;
}

function Tile({ title, icons, selected, wide, improvised, onPress, children }: TileProps) {
  return (
    <Pressable role="link" aria-label={title} onPress={onPress} style={[styles.tile, improvised && styles.improvised, wide && styles.wideTile, selected && styles.active]}>
      <View style={styles.tileRow}>
        <Text style={styles.tileTitle}>{title}</Text>
        {icons}
      </View>
      <Text style={styles.meta}>{children}</Text>
    </Pressable>
  );
}

function Improvise() {
  const [busy, run] = useBusy();
  const start = async () => {
    const { id } = await change("cooking", api.POST("/api/improvisations", { body: {} }));
    open("cook", id);
  };
  return (
    <View style={styles.improvise}>
      <Button label="New improvisation" icon="cook" disabled={busy} onPress={() => run(start)} />
      <Text style={[styles.meta, styles.hint]}>Just cook, and say what you do. Pause it, go on, and make a recipe of it when you like.</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  split: { flexDirection: "row", alignItems: "flex-start", gap: 12 },
  panes: { flex: 1, alignItems: "stretch" },
  pane: { flex: 1, paddingTop: 10 },
  sidebar: { width: 270 },
  detail: { flex: 1, minWidth: 0 },
  library: { gap: 12 },
  titleRow: { flexDirection: "row", alignItems: "center", gap: 8 },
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
  improvised: { borderStyle: "dashed", borderColor: color.accent },
  section: { color: color.muted, fontSize: 15, fontWeight: "700" },
  tileRow: { flexDirection: "row", gap: 8 },
  tileTitle: { flex: 1, color: color.text, fontSize: 16, fontWeight: "600" },
  star: { color: color.accent, fontSize: 16 },
  improvise: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 10 },
  hint: { flexShrink: 1 },
  meta: { color: color.muted, fontSize: 13 },
});
