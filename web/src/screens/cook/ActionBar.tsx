import type { ReactNode } from "react";
import { StyleSheet, View } from "react-native";

import { api, change } from "../../api/client";
import { open } from "../../shell/tabs";
import { Button } from "../../ui/controls";
import { useKept } from "../../ui/kept";
import { Menu, type MenuItem } from "../../ui/Menu";
import { showToast } from "../../ui/toast";
import { everywhere } from "./improvised";
import { useLayout } from "./layout";

export interface Action extends MenuItem {
  /** How wide the page has to be, so that this gets a button of its own. Otherwise, it is behind the three dots. */
  from?: number;
  /** The picture on the button says enough. */
  bare?: boolean;
  /** Something is switched on, such as a lock. */
  active?: boolean;
}

/** The width from which on small buttons such as the lock are in the row. */
export const smallFrom = 560;

/**
 * Whether somebody wants to see only the buttons and the time. That counts for all recipes, but for an improvisation only when they hide it there:
 * its details have the field for the notes, which a new dish needs.
 */
export const useFolded = (improvisation?: number) => useKept(improvisation === undefined ? "cook.folded" : `cook.folded.${improvisation}`);

/** One row, however narrow the page is: the buttons that matter most, the time, and everything else behind three dots. */
export function ActionBar({ actions, time, details: [folded, fold] }: { actions: Action[]; time?: ReactNode; details: ReturnType<typeof useFolded> }) {
  const { beside, listShown, toggleList, room } = useLayout();
  const folding: Action = { label: folded ? "Show the details" : "Hide the details", icon: folded ? "down" : "up", bare: true, from: 360, onPress: fold };
  const fits = ({ from = Infinity }: Action) => from <= room;
  const hidden = [...actions, folding].filter((action) => !fits(action));
  if (!beside) hidden.push({ label: "All recipes", icon: "cook", onPress: () => open("cook") });
  return (
    <View style={styles.row}>
      {beside && !listShown && <Button label="" name="Show the list" icon="list" onPress={toggleList} />}
      {actions.filter(fits).map((action) => (
        <ActionButton key={action.label} {...action} />
      ))}
      <View style={styles.space} />
      {time}
      {fits(folding) && <ActionButton {...folding} />}
      <Menu name="More" icon="more" items={hidden} />
    </View>
  );
}

const ActionButton = ({ label, name, icon, kind, disabled, onPress, bare, active }: Action) => (
  <Button label={bare ? "" : label} name={name ?? label} icon={icon} kind={kind} disabled={disabled} active={active} onPress={onPress} />
);

/** Both arrows. They are always there, so that the other buttons stay in their places. */
export function undoAndRedo(
  { id, can_undo, can_redo }: { id: number; can_undo: boolean; can_redo: boolean },
  locked: boolean,
  run: (action: () => Promise<unknown>) => void,
): Action[] {
  const params = { path: { id } };
  const undo = async () => {
    await change(everywhere, api.POST("/api/recipes/{id}/undo", { params }));
    showToast("The last change is undone.");
  };
  const redo = async () => {
    await change(everywhere, api.POST("/api/recipes/{id}/redo", { params }));
    showToast("The change is back.");
  };
  return [
    { label: "Undo", name: "Undo the last change", icon: "undo", bare: true, from: 480, disabled: locked || !can_undo, onPress: () => run(undo) },
    { label: "Redo", name: "Redo the change", icon: "redo", bare: true, from: 480, disabled: locked || !can_redo, onPress: () => run(redo) },
  ];
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", alignItems: "center", gap: 6 },
  space: { flex: 1 },
});
