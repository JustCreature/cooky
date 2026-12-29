import { useState } from "react";
import { type DimensionValue, Pressable, ScrollView, StyleSheet, Text } from "react-native";

import { useServerNow } from "../cooking/CookingContext";
import { formatSeconds } from "../cooking/timers";
import { color, radius } from "../theme";
import { Icon } from "../ui/Icon";
import { OnTop } from "../ui/OnTop";
import { useBusy } from "../ui/useBusy";
import { useAlarm, useWarning } from "./alarm";
import { TimerSheet } from "./TimerSheet";
import { counted, countsDown, isOver, isPaused, type KitchenTimer, tintOf, warningOfTimer } from "./timers";
import { removeTimer, useTimers } from "./TimersContext";

/** All timers in one line above the bottom bar, on every tab. It lies on top of the page, which can be scrolled out from under it (`RoomForBubble`). */
export function TimerBubble() {
  const timers = useTimers();
  const [open, setOpen] = useState(false);
  return (
    <>
      {timers.length > 0 && <Chips timers={timers} onOpen={() => setOpen(true)} />}
      {open && <TimerSheet onClose={() => setOpen(false)} />}
    </>
  );
}

function Chips({ timers, onOpen }: { timers: KitchenTimer[]; onOpen: () => void }) {
  const now = useServerNow();
  const over = timers.filter((timer) => isOver(timer, now));
  useAlarm(over);
  useWarning(timers.flatMap(warningOfTimer), now);
  const others = timers.filter((timer) => !isOver(timer, now));
  return (
    <OnTop role="group" aria-label="Running timers" style={styles.bubble}>
      <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.line}>
        {/* What is over comes first, because on a phone not everything fits. */}
        {[...over, ...others].map((timer) => (
          <Chip key={timer.id} timer={timer} now={now} onOpen={onOpen} />
        ))}
      </ScrollView>
    </OnTop>
  );
}

/** A tap opens the timers, or removes one that is over: then somebody has noticed it. */
function Chip({ timer, now, onOpen }: { timer: KitchenTimer; now: number; onOpen: () => void }) {
  const [, run] = useBusy();
  const over = isOver(timer, now);
  return (
    <Pressable
      role="button"
      aria-label={over ? `Dismiss ${timer.name}` : `Timer ${timer.name}${isPaused(timer) ? ", paused" : ""}`}
      onPress={() => (over ? run(() => removeTimer(timer.id)) : onOpen())}
      style={[styles.chip, { backgroundColor: tintOf(timer, now) }]}
    >
      <Icon name={isPaused(timer) ? "pause" : countsDown(timer) ? "hourglass" : "stopwatch"} color={color.onAccent} size={18} />
      <Text numberOfLines={1} style={styles.name}>{timer.name}</Text>
      <Text style={styles.time}>{formatSeconds(counted(timer, now))}</Text>
      {over && <Icon name="check" color={color.onAccent} size={18} />}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  bubble: {
    right: 12,
    bottom: "calc(max(12px, env(safe-area-inset-bottom)) + 74px)" as DimensionValue, // the bottom bar is 66 high
    maxWidth: "calc(100% - 24px)" as DimensionValue,
    padding: 5,
    backgroundColor: "#1b1815",
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: 16,
  },
  line: { flexDirection: "row", gap: 6 },
  chip: {
    minHeight: 44,
    paddingHorizontal: 12,
    flexDirection: "row",
    alignItems: "center",
    gap: 7,
    borderRadius: radius.control,
  },
  name: { maxWidth: 150, color: color.onAccent, fontSize: 15, fontWeight: "600" },
  time: { color: color.onAccent, fontSize: 16, fontWeight: "700", fontVariant: ["tabular-nums"] },
});
