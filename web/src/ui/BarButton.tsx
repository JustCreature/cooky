import { Pressable, StyleSheet } from "react-native";

import { color, radius } from "../theme";
import { Icon, type IconName } from "./Icon";

interface BarButtonProps {
  icon: IconName;
  label: string;
  disabled?: boolean;
  onPress: () => void;
}

/** A button of the top bar. Its picture has to say enough, because there is no room for words. */
export function BarButton({ icon, label, disabled = false, onPress }: BarButtonProps) {
  return (
    <Pressable
      role="button"
      aria-label={label}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [styles.button, (disabled || pressed) && styles.dimmed]}
    >
      <Icon name={icon} color={color.text} size={20} />
    </Pressable>
  );
}

const styles = StyleSheet.create({
  button: { width: 44, height: 44, alignItems: "center", justifyContent: "center", backgroundColor: color.control, borderRadius: radius.control },
  dimmed: { opacity: 0.45 },
});
