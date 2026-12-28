import { useState } from "react";
import { Pressable, StyleSheet } from "react-native";

import { color, radius } from "../theme";
import { Icon } from "../ui/Icon";
import { TimerSheet } from "./TimerSheet";

/** Opens the timers that do not belong to a recipe. */
export function TimersButton() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Pressable role="button" aria-label="Timers" onPress={() => setOpen(true)} style={styles.button}>
        <Icon name="stopwatch" color={color.text} size={20} />
      </Pressable>
      {open && <TimerSheet onClose={() => setOpen(false)} />}
    </>
  );
}

const styles = StyleSheet.create({
  button: { width: 44, height: 44, alignItems: "center", justifyContent: "center", backgroundColor: color.control, borderRadius: radius.control },
});
