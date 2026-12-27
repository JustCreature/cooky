import { useEffect, useState } from "react";
import { Image, StyleSheet, View } from "react-native";

import { api, unwrap } from "../api/client";
import { useData } from "../api/useData";
import { dayKey, useMinute } from "../ui/time";
import { css, fading } from "../ui/web";

/** Photo of the day behind the whole app. Without a photo the plain background shows. A dark layer keeps the app readable. */
export function Background({ dark }: { dark: number }) {
  const day = dayKey(useMinute());
  const { data } = useData("background", () => unwrap(api.GET("/api/home/background/version")), day);
  const picture = useLoaded(data && `/api/home/background?version=${data.version}`);
  return (
    <View aria-hidden style={StyleSheet.absoluteFill}>
      {picture && <Image source={{ uri: picture }} resizeMode="cover" style={StyleSheet.absoluteFill} />}
      <View style={[StyleSheet.absoluteFill, styles.layer, fading, { opacity: dark }]} />
      <View style={[StyleSheet.absoluteFill, corners, fading, { opacity: dark === 0 ? 1 : 0 }]} />
    </View>
  );
}

/** The address of a picture once it has arrived. Until then it is the one before it, so that the screen never turns dark in between. */
function useLoaded(address?: string): string | undefined {
  const [loaded, setLoaded] = useState<string>();
  useEffect(() => {
    if (!address) return;
    const picture = new window.Image();
    picture.onload = () => setLoaded(address);
    picture.src = address;
    return () => {
      picture.onload = null;
    };
  }, [address]);
  return loaded;
}

const styles = StyleSheet.create({ layer: { backgroundColor: "rgb(12, 10, 9)" } });

// Only what is behind the text of the picture view.
const corners = css({
  backgroundImage: ["top", "bottom"].map((edge) => `radial-gradient(ellipse 65% 50% at ${edge} left, rgba(12, 10, 9, 0.6), transparent)`).join(", "),
});
