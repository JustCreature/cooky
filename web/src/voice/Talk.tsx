import { useEffect, useEffectEvent, useRef, useState } from "react";

import { Button } from "../ui/controls";
import { showError } from "../ui/toast";
import { holdMicrophone, record } from "./microphone";

interface TalkProps {
  /** Gets a base64 encoded WAV file. The microphone stays reserved until the promise ends. */
  onRecorded: (audio: string) => Promise<void>;
  /** Milliseconds of one recording. */
  longest?: number;
  kind?: "primary" | "plain";
  disabled?: boolean;
  /** Starts without a tap, because there was one already. */
  immediately?: boolean;
  /** Called with true when somebody starts to talk, and with false when the recording was handled. */
  onActive?: (active: boolean) => void;
}

/** The button to record something. */
export function Talk({ onRecorded, longest = 15_000, kind = "primary", disabled = false, immediately = false, onActive }: TalkProps) {
  const [state, setState] = useState<"ready" | "starting" | "recording" | "thinking">(immediately ? "starting" : "ready");
  const stop = useRef<() => Promise<string>>(undefined);
  const release = useRef<() => void>(undefined);
  const timer = useRef<number>(undefined);
  const closed = useRef(false);
  const finish = async () => {
    window.clearTimeout(timer.current);
    const [end, free] = [stop.current, release.current];
    stop.current = undefined;
    if (!end) return;
    setState("thinking");
    try {
      await onRecorded(await end());
    } catch (error) {
      showError(error);
    }
    free?.();
    setState("ready");
    onActive?.(false);
  };
  const discard = async () => {
    const [end, free] = [stop.current, release.current]; // the dialog can be opened again before this is done
    stop.current = undefined;
    if (!end) return;
    await end().catch(() => undefined);
    free?.();
  };
  const start = async () => {
    release.current = holdMicrophone();
    try {
      window.speechSynthesis?.cancel();
      stop.current = await record();
    } catch (error) {
      release.current();
      setState("ready");
      onActive?.(false);
      showError(error);
      return;
    }
    if (closed.current) return discard();
    setState("recording");
    timer.current = window.setTimeout(() => void finish(), longest);
  };
  const begin = () => {
    setState("starting"); // the browser may ask for permission first
    onActive?.(true);
    void start();
  };
  // Closing the dialog must also turn off the microphone.
  const close = useEffectEvent(() => {
    closed.current = true;
    window.clearTimeout(timer.current);
    void discard();
  });
  const open = useEffectEvent(() => {
    if (immediately && !closed.current) void start();
  });
  useEffect(() => {
    closed.current = false;
    queueMicrotask(open);
    return () => close();
  }, []);
  const labels = { ready: "Tap and talk", starting: "Starting…", recording: "Listening… tap when you are done", thinking: "Thinking…" };
  return (
    <Button
      label={labels[state]}
      icon="mic"
      kind={state === "recording" ? "primary" : kind}
      disabled={disabled || state === "starting" || state === "thinking"}
      onPress={() => (state === "recording" ? void finish() : begin())}
    />
  );
}
