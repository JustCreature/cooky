import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { useServerNow } from "../cooking/CookingContext";
import { formatSeconds } from "../cooking/timers";
import { color } from "../theme";
import { Button, Field, Note, NumberField } from "../ui/controls";
import { readAmount } from "../ui/numbers";
import { Pills } from "../ui/Pills";
import { Sheet } from "../ui/Sheet";
import { emptied } from "../ui/typed";
import { useBusy } from "../ui/useBusy";
import { counted, countsDown, isOver, isPaused, type KitchenTimer, tintOf } from "./timers";
import { extendTimer, removeTimer, runTimer, startTimer, useTimers } from "./TimersContext";

const types = [
  { value: "countdown", label: "Countdown" },
  { value: "stopwatch", label: "Stopwatch" },
] as const;
const lengths = ["1", "2", "3", "5", "10", "15", "20", "30", "45", "60"].map((value) => ({ value, label: `${value} min` }));

/** Starts timers and changes the running ones. They run on the server, so closing it changes nothing. */
export function TimerSheet({ onClose }: { onClose: () => void }) {
  const timers = useTimers();
  return (
    <Sheet title="Timers" onClose={onClose}>
      <NewTimer />
      {timers.length > 0 && <Running timers={timers} />}
    </Sheet>
  );
}

function NewTimer() {
  const [type, setType] = useState<"countdown" | "stopwatch">("countdown");
  const [name, setName] = useState("");
  const [minutes, setMinutes] = useState("");
  const [seconds, setSeconds] = useState("");
  const [warn, setWarn] = useState("");
  const [busy, run] = useBusy();
  const start = async (waits = false) => {
    let length: number | undefined;
    if (type === "countdown") {
      length = Math.round((readAmount(minutes, "Minutes") ?? 0) * 60 + (readAmount(seconds, "Seconds") ?? 0));
      if (length === 0) throw new Error("How long should the timer run?");
    }
    const warning = Math.round((readAmount(warn, "Warn at minute") ?? 0) * 60) || undefined;
    await startTimer(name, length, waits, warning);
    setName(emptied(name));
    setMinutes(emptied(minutes));
    setSeconds(emptied(seconds));
    setWarn(emptied(warn));
  };
  const pick = (value: string) => {
    setMinutes(value);
    setSeconds("");
  };
  const warning = <NumberField label="Warn at minute" value={warn} onChange={setWarn} />;
  return (
    <>
      <Pills label="Type" options={types} value={type} onChange={setType} />
      {type === "countdown" ? (
        <>
          <Pills label="Length" options={lengths} value={seconds === "" ? minutes : undefined} onChange={pick} />
          <View style={styles.row}>
            <NumberField label="Minutes" value={minutes} onChange={setMinutes} />
            <NumberField label="Seconds" value={seconds} onChange={setSeconds} />
            {warning}
          </View>
        </>
      ) : (
        <View style={styles.row}>
          <Note>It counts up until you stop it.</Note>
          {warning}
        </View>
      )}
      <View style={styles.row}>
        <Field aria-label="Name" placeholder="Name, such as Eggs" maxLength={24} value={name} onChangeText={setName} onSubmitEditing={() => run(() => start())} />
        {type === "countdown" && <Button label="Prepare" name="Prepare timer" disabled={busy} onPress={() => run(() => start(true))} />}
        <Button label="Start" name="Start timer" kind="primary" disabled={busy} onPress={() => run(() => start())} />
      </View>
    </>
  );
}

function Running({ timers }: { timers: KitchenTimer[] }) {
  const now = useServerNow();
  return (
    <View role="list" aria-label="Timers">
      {timers.map((timer) => (
        <Row key={timer.id} timer={timer} now={now} />
      ))}
    </View>
  );
}

function Row({ timer, now }: { timer: KitchenTimer; now: number }) {
  const [busy, run] = useBusy();
  const { id, name } = timer;
  const paused = isPaused(timer);
  const over = isOver(timer, now);
  const button = (label: string, title: string, work: () => Promise<unknown>) => (
    <Button label={label} name={`${title} ${name}`} disabled={busy} onPress={() => run(work)} />
  );
  return (
    <View role="listitem" aria-label={name} style={styles.timer}>
      <View style={[styles.dot, { backgroundColor: tintOf(timer, now) }]} />
      <Text numberOfLines={1} style={styles.name}>{name}</Text>
      <Text style={[styles.time, over && styles.over]}>{formatSeconds(counted(timer, now))}</Text>
      <View style={styles.buttons}>
        {countsDown(timer) && !over && button("−1m", "Shorten", () => extendTimer(id, -60))}
        {countsDown(timer) && button("+1m", "Extend", () => extendTimer(id, 60))}
        {!over && button(paused ? "Start" : "Pause", paused ? "Start" : "Pause", () => runTimer(id, paused))}
        {button(over ? "Done" : "✕", over ? "Dismiss" : "Remove", () => removeTimer(id))}
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", gap: 8 },
  timer: {
    flexDirection: "row",
    flexWrap: "wrap",
    alignItems: "center",
    gap: 10,
    paddingVertical: 10,
    borderTopWidth: 1,
    borderColor: color.border,
  },
  dot: { width: 14, height: 14, borderRadius: 7 },
  name: { flex: 1, minWidth: 90, color: color.text, fontSize: 16, fontWeight: "600" },
  time: { color: color.text, fontSize: 20, fontWeight: "700", fontVariant: ["tabular-nums"] },
  over: { color: color.red },
  buttons: { flexDirection: "row", gap: 6 },
});
