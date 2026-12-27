import type { ViewStyle } from "react-native";

/** CSS that react-native-web passes on to the browser, but that the types of React Native do not know. */
export const css = (style: Record<string, unknown>) => style as ViewStyle;

/** Fading is cheap, also for an old iPad: the graphics chip does it alone. */
export const fading = css({ transitionProperty: "opacity, visibility", transitionDuration: "600ms" });
