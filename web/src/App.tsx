import { useEffect } from "react";
import { type DimensionValue, ScrollView, StyleSheet, View } from "react-native";

import { useLiveConnection } from "./api/useLive";
import { CookingProvider } from "./cooking/CookingContext";
import { CookScreen } from "./screens/cook/CookScreen";
import { FridgeScreen } from "./screens/fridge/FridgeScreen";
import { HomeScreen } from "./screens/home/HomeScreen";
import { PictureView } from "./screens/home/PictureView";
import { MacrosScreen } from "./screens/macros/MacrosScreen";
import { MediaScreen } from "./screens/media/MediaScreen";
import { Background } from "./shell/Background";
import { BottomNav } from "./shell/BottomNav";
import { reportFailedSignIn } from "./shell/signIn";
import { type TabId, useRoute } from "./shell/tabs";
import { TopBar } from "./shell/TopBar";
import { usePicture } from "./shell/usePicture";
import { color } from "./theme";
import { TimerBubble } from "./timers/TimerBubble";
import { TimersProvider } from "./timers/TimersContext";
import { Toast } from "./ui/toast";
import { RoomForBubble, usePanes } from "./ui/Scroller";
import { css, fading } from "./ui/web";

export function App() {
  useLiveConnection();
  useEffect(reportFailedSignIn, []);
  return (
    <CookingProvider>
      <TimersProvider>
        <Shell />
      </TimersProvider>
    </CookingProvider>
  );
}

function Shell() {
  const { tab, id } = useRoute();
  const picture = usePicture({ tab, id });
  const panes = usePanes() && (tab === "cook" || tab === "fridge" || tab === "media"); // their parts scroll on their own
  const shown = [styles.main, fading, picture.shown && hidden];
  const screen = <Screen tab={tab} id={id} onPicture={picture.show} />;
  const dark = picture.shown ? 0 : tab === "home" ? 0.5 : 0.72;
  return (
    <View style={styles.app}>
      <Background dark={dark} />
      <TopBar />
      <View style={styles.main}>
        {/* Behind the picture, the screen stays as it is, with its place on the page and what somebody has typed. */}
        {panes ? (
          <View role="main" style={shown}>{screen}</View>
        ) : (
          <ScrollView key={`${tab}/${id}`} role="main" style={shown} contentContainerStyle={styles.content}>
            {screen}
            <RoomForBubble />
          </ScrollView>
        )}
        {picture.shown && <PictureView onLeave={picture.hide} />}
      </View>
      <TimerBubble />
      <BottomNav active={tab} onOpen={picture.hide} />
      <Toast />
    </View>
  );
}

const hidden = css({ opacity: 0, visibility: "hidden" });

// The installed app also draws under the iPad's status bar and home indicator, so keep the content away from them.
const edge = (side: "top" | "right" | "bottom" | "left") =>
  `max(12px, env(safe-area-inset-${side}))` as DimensionValue;

function Screen({ tab, id, onPicture }: { tab: TabId; id?: number; onPicture: () => void }) {
  if (tab === "home") return <HomeScreen onPicture={onPicture} />;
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
