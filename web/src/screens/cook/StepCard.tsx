import { StyleSheet, Text, View } from "react-native";

import type { Schemas } from "../../api/client";
import { controlTimer, useServerNow } from "../../cooking/CookingContext";
import { canShorten, formatSeconds, remaining, type Timer } from "../../cooking/timers";
import { color, radius } from "../../theme";
import { Button } from "../../ui/controls";

/** One step. Without a timer (nobody is cooking) it only shows the text and the estimate. */
export function StepCard({ step, timer }: { step: Schemas["Step"]; timer?: Timer }) {
  const done = timer?.status === "done";
  const current = timer?.status === "running" || timer?.status === "paused";
  return (
    <View role="group" aria-label={`Step ${step.step_num}`} style={[styles.card, current && styles.current, done && styles.done]}>
      <View style={styles.row}>
        <Text style={[styles.number, current && styles.accent]}>{done ? "✓" : step.step_num}</Text>
        <Text style={styles.title}>{step.title}</Text>
        {!timer && step.est_timer_sec > 0 && <Text style={styles.estimate}>{formatSeconds(step.est_timer_sec)}</Text>}
      </View>
      {!done && step.text !== "" && <Text style={styles.text}>{step.text}</Text>}
      {timer && <Controls timer={timer} />}
    </View>
  );
}

function Controls({ timer }: { timer: Timer }) {
  const { id, status } = timer;
  const act = (action: Parameters<typeof controlTimer>[1], delta?: number) => () => controlTimer(id, action, delta);
  const adjust = (
    <>
      <Button label="-1m" name="Remove one minute" disabled={!canShorten(timer)} onPress={act("adjust", -60)} />
      <Button label="+1m" name="Add one minute" onPress={act("adjust", 60)} />
    </>
  );
  if (status === "done") {
    const actual = timer.actual_sec;
    return (
      <View style={styles.row}>
        {actual !== undefined && (
          <Text style={styles.actual}>{`Actual ${formatSeconds(actual)} / Est ${formatSeconds(timer.est_sec)}`}</Text>
        )}
        {actual !== undefined && adjust}
        <Button label="Undo" name="Restart this step" onPress={act("reset")} />
      </View>
    );
  }
  return (
    <View style={styles.row}>
      {timer.est_sec > 0 && (
        <>
          <TimeLeft timer={timer} />
          {status === "running" ? (
            <Button label="Pause" onPress={act("pause")} />
          ) : (
            <Button label={status === "paused" ? "Resume" : "Start"} name={status === "paused" ? "Resume timer" : "Start timer"} onPress={act("start")} />
          )}
          {adjust}
        </>
      )}
      <Button label="Done" kind={status === "idle" ? "plain" : "primary"} onPress={act("done")} />
    </View>
  );
}

function TimeLeft({ timer }: { timer: Timer }) {
  const left = remaining(timer, useServerNow());
  return (
    <Text role="timer" style={[styles.time, left <= 0 && styles.over]}>
      {formatSeconds(left)}
    </Text>
  );
}

const styles = StyleSheet.create({
  card: {
    padding: 14,
    gap: 8,
    backgroundColor: color.card,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.card,
  },
  current: { borderColor: color.accent, backgroundColor: "rgba(62, 44, 18, 0.92)" },
  done: { opacity: 0.75 },
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8 },
  number: { minWidth: 22, color: color.muted, fontSize: 18, fontWeight: "700" },
  accent: { color: color.accent },
  title: { flex: 1, color: color.text, fontSize: 18, fontWeight: "700" },
  estimate: { color: color.muted, fontSize: 15 },
  text: { color: color.text, fontSize: 16, lineHeight: 24 },
  time: { minWidth: 84, color: color.accent, fontSize: 24, fontWeight: "700", fontVariant: ["tabular-nums"] },
  over: { color: color.red },
  actual: { color: color.green, fontSize: 15, fontWeight: "600" },
});
