import { Pressable, StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { color, compactWidth, radius } from "../theme";
import { Icon } from "../ui/Icon";
import { CookingPill } from "./CookingPill";
import { FeedbackButton } from "./FeedbackButton";
import { open, type TabId, tabs } from "./tabs";

export function BottomNav({ active, onOpen }: { active: TabId; onOpen: () => void }) {
  const compact = useWindowDimensions().width < compactWidth;
  return (
    <View style={styles.bar}>
      <View role="tablist" aria-label="Sections" style={styles.tabs}>
        {tabs.map(({ id, label }) => {
          const selected = id === active;
          const tint = selected ? color.accent : color.muted;
          return (
            <Pressable
              key={id}
              role="tab"
              aria-label={label}
              aria-selected={selected}
              onPress={() => {
                onOpen(); // also when the tab is open already
                open(id);
              }}
              style={[styles.tab, selected && styles.selected]}
            >
              <Icon name={id} color={tint} />
              {!compact && <Text style={[styles.label, { color: tint }]}>{label}</Text>}
            </Pressable>
          );
        })}
      </View>
      <FeedbackButton />
      <CookingPill />
    </View>
  );
}

const styles = StyleSheet.create({
  bar: {
    flexDirection: "row",
    alignItems: "center",
    gap: 8,
    padding: 8,
    backgroundColor: color.bar,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: 16,
  },
  tabs: { flex: 1, flexDirection: "row", gap: 4 },
  tab: {
    flex: 1,
    maxWidth: 130,
    minHeight: 48,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: 8,
    borderWidth: 1,
    borderColor: "transparent",
    borderRadius: radius.control,
  },
  selected: { backgroundColor: color.accentSoft, borderColor: color.accent },
  label: { fontSize: 15, fontWeight: "600" },
});
