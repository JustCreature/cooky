import { StyleSheet, View } from "react-native";

import { color } from "../theme";
import { Icon } from "./Icon";

/** The sign of AI, next to food that is not in the fridge: its calories are estimated. */
export function Estimated({ name }: { name: string }) {
  return (
    <View role="img" aria-label={`The calories of ${name} are estimated`} style={styles.sign}>
      <Icon name="sparkles" color={color.accent} size={15} />
    </View>
  );
}

const styles = StyleSheet.create({ sign: { alignSelf: "center" } });
