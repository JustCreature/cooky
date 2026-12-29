import { Pressable, StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { useCooking, useImprovised, useServerNow } from "../cooking/CookingContext";
import { elapsed, formatSeconds, type Improvised, overdue, remaining, runningTimers, type Session, spent, timerAlert } from "../cooking/timers";
import { color, phoneWidth } from "../theme";
import { useAlarm, useWarning } from "../timers/alarm";
import { warningOf } from "../timers/timers";
import { useBubbleSpace } from "../timers/TimersContext";
import { Icon } from "../ui/Icon";
import { OnTop } from "../ui/OnTop";
import { open, useRoute } from "./tabs";

/** Shortcut to the dish on the stove, visible on every tab while cooking. */
export function CookingPill() {
  const { session } = useCooking();
  const improvised = useImprovised();
  if (session) return <Pill session={session} />;
  return improvised ? <ImprovisedPill dish={improvised} /> : null;
}

function ImprovisedPill({ dish }: { dish: Improvised }) {
  const seconds = spent(dish, useServerNow());
  const phone = useWindowDimensions().width < phoneWidth;
  return (
    <Pressable role="button" aria-label={`Open active cooking: ${dish.title}`} onPress={() => open("cook", dish.id)} style={styles.pill}>
      <Icon name="cook" color={color.onAccent} />
      {!phone && <Text numberOfLines={1} style={styles.title}>{dish.title}</Text>}
      <Text style={styles.time}>{formatSeconds(seconds)}</Text>
    </Pressable>
  );
}

function Pill({ session }: { session: Session }) {
  const now = useServerNow();
  const route = useRoute();
  const space = useBubbleSpace();
  const phone = useWindowDimensions().width < phoneWidth; // the title would push the tabs on top of each other
  useAlarm(overdue(session, now));
  useWarning(session.timers.flatMap(({ id, label, ends_at, warn_sec }) => warningOf(id, label, ends_at, warn_sec)), now);
  const [urgent] = runningTimers(session, now);
  const seconds = urgent ? remaining(urgent, now) : elapsed(session, now);
  // The cooking page shows its timers itself, and the bubble would cover their buttons.
  const watching = route.tab === "cook" && route.id === session.recipe_id;
  const alert = watching ? undefined : timerAlert(session, now);
  const overtime = urgent !== undefined && seconds <= 0;
  const show = () => open("cook", session.recipe_id);
  return (
    <View>
      {alert && (
        <OnTop style={[styles.above, { bottom: 96 + space }]}>
          <Pressable role="alert" onPress={show} style={styles.bubble}>
            <Text numberOfLines={1} style={styles.alert}>{alert}</Text>
          </Pressable>
        </OnTop>
      )}
      <Pressable role="button" aria-label={`Open active cooking: ${session.recipe_title}`} onPress={show} style={[styles.pill, overtime && styles.overtime]}>
        <Icon name="cook" color={color.onAccent} />
        {!phone && <Text numberOfLines={1} style={styles.title}>{session.recipe_title}</Text>}
        <Text style={styles.time}>{formatSeconds(seconds)}</Text>
      </Pressable>
    </View>
  );
}

const styles = StyleSheet.create({
  pill: {
    minHeight: 48,
    maxWidth: 260,
    paddingHorizontal: 16,
    flexDirection: "row",
    alignItems: "center",
    gap: 8,
    backgroundColor: color.accent,
    borderRadius: 12,
  },
  overtime: { backgroundColor: color.red },
  title: { flexShrink: 1, color: color.onAccent, fontSize: 15, fontWeight: "700" },
  time: { color: color.onAccent, fontSize: 15, fontWeight: "700", fontVariant: ["tabular-nums"] },
  above: { right: 16 },
  bubble: {
    maxWidth: 360,
    paddingVertical: 12,
    paddingHorizontal: 16,
    backgroundColor: color.text,
    borderRadius: 12,
  },
  alert: { color: color.onAccent, fontSize: 16, fontWeight: "700" },
});
