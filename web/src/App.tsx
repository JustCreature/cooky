import { useEffect } from "react";
import { type DimensionValue, ScrollView, StyleSheet, View } from "react-native";

import { useLiveConnection } from "./api/useLive";
import { CookingProvider } from "./cooking/CookingContext";
import { CookScreen } from "./screens/cook/CookScreen";
import { FridgeScreen } from "./screens/fridge/FridgeScreen";
import { HomeScreen } from "./screens/home/HomeScreen";
import { MacrosScreen } from "./screens/macros/MacrosScreen";
import { MediaScreen } from "./screens/media/MediaScreen";
import { Background } from "./shell/Background";
import { BottomNav } from "./shell/BottomNav";
import { reportFailedSignIn } from "./shell/signIn";
import { type TabId, useRoute } from "./shell/tabs";
import { TopBar } from "./shell/TopBar";
import { color } from "./theme";
import { Toast } from "./ui/toast";

export function App() {
  useLiveConnection();
  useEffect(reportFailedSignIn, []);
  const { tab, id } = useRoute();
  return (
    <CookingProvider>
      <View style={styles.app}>
        <Background dimmed={tab !== "home"} />
        <TopBar />
        <ScrollView key={`${tab}/${id}`} role="main" style={styles.main} contentContainerStyle={styles.content}>
          <Screen tab={tab} id={id} />
        </ScrollView>
        <BottomNav active={tab} />
        <Toast />
      </View>
    </CookingProvider>
  );
}

// The installed app also draws under the iPad's status bar and home indicator, so keep the content away from them.
const edge = (side: "top" | "right" | "bottom" | "left") =>
  `max(12px, env(safe-area-inset-${side}))` as DimensionValue;

function Screen({ tab, id }: { tab: TabId; id?: number }) {
  if (tab === "home") return <HomeScreen />;
  if (tab === "cook") return <CookScreen recipeId={id} />;
  if (tab === "fridge") return <FridgeScreen />;
  if (tab === "macros") return <MacrosScreen />;
  return <MediaScreen id={id} />;
}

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
