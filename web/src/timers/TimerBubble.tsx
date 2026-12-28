import { useEffect, useRef, useState } from "react";
import { Pressable, ScrollView, StyleSheet, Text, View } from "react-native";

import { useServerNow } from "../cooking/CookingContext";
import { formatSeconds } from "../cooking/timers";
import { color, radius } from "../theme";
import { Icon } from "../ui/Icon";
import { useBusy } from "../ui/useBusy";
import { ring } from "./alarm";
import { TimerSheet } from "./TimerSheet";
import { counted, isOver, type KitchenTimer, tintOf } from "./timers";
import { removeTimer, useTimers } from "./TimersContext";

/** All timers in one line above the bottom bar, on every tab. */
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
  const others = timers.filter((timer) => !isOver(timer, now));
  return (
    <View role="group" aria-label="Running timers" style={styles.bubble}>
      <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.line}>
        {/* What is over comes first, because on a phone not everything fits. */}
        {[...over, ...others].map((timer) => (
          <Chip key={timer.id} timer={timer} now={now} onOpen={onOpen} />
        ))}
      </ScrollView>
    </View>
  );
}

/** Rings when another timer is over, but not for the ones that were over before the page was opened. */
function useAlarm(over: KitchenTimer[]) {
  const ids = over.map(({ id }) => id).join();
  const known = useRef(ids);
  useEffect(() => {
    const before = known.current.split(",");
    known.current = ids;
    if (ids.split(",").some((id) => id !== "" && !before.includes(id))) void ring();
  }, [ids]);
}

/** A tap opens the timers, or removes one that is over or stopped: then somebody has noticed it. */
function Chip({ timer, now, onOpen }: { timer: KitchenTimer; now: number; onOpen: () => void }) {
  const [, run] = useBusy();
  const over = isOver(timer, now);
  const finished = over || timer.stopped_at !== undefined;
  return (
    <Pressable
      role="button"
      aria-label={finished ? `Dismiss ${timer.name}` : `Timer ${timer.name}`}
      onPress={() => (finished ? run(() => removeTimer(timer.id)) : onOpen())}
      style={[styles.chip, { backgroundColor: tintOf(timer, now) }]}
    >
      <Icon name={timer.ends_at === undefined ? "stopwatch" : "hourglass"} color={color.onAccent} size={18} />
      <Text numberOfLines={1} style={styles.name}>{timer.name}</Text>
      <Text style={styles.time}>{formatSeconds(counted(timer, now))}</Text>
      {finished && <Icon name="check" color={color.onAccent} size={18} />}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  bubble: {
    alignSelf: "flex-end",
    maxWidth: "100%",
    padding: 5,
    backgroundColor: color.bar,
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
