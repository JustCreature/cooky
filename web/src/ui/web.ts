import type { DimensionValue, ViewStyle } from "react-native";

/** CSS that react-native-web passes on to the browser, but that the types of React Native do not know. */
export const css = (style: Record<string, unknown>) => style as ViewStyle;

/** The installed app also draws under the iPad's status bar and home indicator, so keep the content away from them. */
export const edge = (side: "top" | "right" | "bottom" | "left") => `max(12px, env(safe-area-inset-${side}))` as DimensionValue;

/** Fading is cheap, also for an old iPad: the graphics chip does it alone. */
export const fading = css({ transitionProperty: "opacity, visibility", transitionDuration: "600ms" });
