import { type DimensionValue, ScrollView, StyleSheet, View } from "react-native";

import { useLiveConnection } from "./api/useLive";
import { ComingSoon } from "./screens/ComingSoon";
import { BottomNav } from "./shell/BottomNav";
import { type TabId, useTab } from "./shell/tabs";
import { TopBar } from "./shell/TopBar";
import { color } from "./theme";

const screens: Record<TabId, { title: string; text: string }> = {
  home: { title: "Home", text: "Clock, weather, calendar and tasks are next." },
  cook: { title: "Cook", text: "Recipes and active cooking are on the way." },
  fridge: { title: "Virtual Fridge", text: "Products and the shopping list arrive in Stage 1." },
  macros: { title: "Macros", text: "The food diary arrives in Stage 2." },
  media: { title: "Media & Drops", text: "YouTube and Reels arrive in Stage 3." },
};

export function App() {
  useLiveConnection();
  const [tab, setTab] = useTab();
  return (
    <View style={styles.app}>
      <TopBar />
      <ScrollView key={tab} role="main" style={styles.main} contentContainerStyle={styles.content}>
        <ComingSoon {...screens[tab]} />
      </ScrollView>
      <BottomNav active={tab} onSelect={setTab} />
    </View>
  );
}

// The installed app also draws under the iPad's status bar and home indicator, so keep the content away from them.
const edge = (side: "top" | "right" | "bottom" | "left") =>
  `max(12px, env(safe-area-inset-${side}))` as DimensionValue;

const styles = StyleSheet.create({
  app: {
    flex: 1,
    gap: 12,
    paddingTop: edge("top"),
    paddingRight: edge("right"),
    paddingBottom: edge("bottom"),
    paddingLeft: edge("left"),
    backgroundColor: color.bg,
  },
  main: { flex: 1 },
  content: { flexGrow: 1 },
});
