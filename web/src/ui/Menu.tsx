import { useRef, useState } from "react";
import { Pressable, ScrollView, StyleSheet, Text, View, type ViewInstance } from "react-native";

import { color, radius } from "../theme";
import { useCovered } from "../timers/TimersContext";
import { Button } from "./controls";
import { Icon, type IconName } from "./Icon";
import { Overlay } from "./Overlay";

export interface MenuItem {
  label: string;
  /** Read by screen readers instead of the label. */
  name?: string;
  icon?: IconName;
  kind?: "primary" | "plain" | "danger";
  disabled?: boolean;
  /** Only for choices: whether it is the one that counts now. */
  selected?: boolean;
  onPress: () => void;
}

interface MenuProps {
  name: string;
  icon: IconName;
  label?: string;
  active?: boolean;
  items: MenuItem[];
}

const width = 250;
const edge = 12;
const gap = 6; // to the button

/** Below the button, or above it when there is more room. The timers are on top of everything, so the menu ends above them. */
function placeAt({ top, right, bottom }: DOMRect, covered: number) {
  const left = Math.max(edge, Math.min(right, window.innerWidth - edge) - width);
  const end = window.innerHeight - Math.max(edge, covered);
  const under = { left, top: bottom + gap, maxHeight: end - bottom - gap };
  const last = Math.min(top - gap, end);
  const over = { left, bottom: window.innerHeight - last, maxHeight: last - edge };
  return under.maxHeight >= over.maxHeight ? under : over;
}

/** A button that opens a list of actions or choices next to it. */
export function Menu({ name, icon, label = "", active, items }: MenuProps) {
  const button = useRef<ViewInstance>(null);
  const [box, setBox] = useState<DOMRect>(); // of the button, while the menu is open
  const covered = useCovered();
  const close = () => setBox(undefined);
  const show = () => setBox((button.current as unknown as HTMLElement).getBoundingClientRect());
  return (
    <>
      <Button ref={button} label={label} name={name} icon={icon} active={active} expanded={box !== undefined} onPress={show} />
      {box && (
        <Overlay visible onRequestClose={close}>
          <Pressable aria-label="Close menu" onPress={close} style={StyleSheet.absoluteFill} />
          <View role="menu" aria-label={name} style={[styles.menu, placeAt(box, covered)]}>
            <ScrollView>
              {items.map((item) => (
                <Item key={item.label} {...item} onDone={close} />
              ))}
            </ScrollView>
          </View>
        </Overlay>
      )}
    </>
  );
}

function Item({ label, name, icon, kind, disabled, selected, onPress, onDone }: MenuItem & { onDone: () => void }) {
  const tint = kind === "danger" ? color.red : selected ? color.accent : color.text;
  const choose = () => {
    onDone();
    onPress();
  };
  return (
    <Pressable
      role={selected === undefined ? "menuitem" : "radio"}
      aria-label={name ?? label}
      aria-checked={selected}
      disabled={disabled}
      onPress={choose}
      style={({ pressed }) => [styles.item, selected && styles.selected, (disabled || pressed) && styles.dimmed]}
    >
      {icon && <Icon name={icon} color={tint} size={20} />}
      <Text style={[styles.text, { color: tint }]}>{label}</Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  menu: {
    position: "absolute",
    width,
    padding: 6,
    backgroundColor: "#27221d",
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.card,
  },
  item: { minHeight: 46, paddingHorizontal: 12, flexDirection: "row", alignItems: "center", gap: 12, borderRadius: radius.control },
  selected: { backgroundColor: color.accentSoft },
  dimmed: { opacity: 0.5 },
  text: { flex: 1, fontSize: 16, fontWeight: "600" },
});
