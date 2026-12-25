import { useEffect, useEffectEvent, useRef, useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, type Schemas, unwrap } from "../api/client";
import { color, radius } from "../theme";
import { Button, Field, Note } from "../ui/controls";
import { Icon } from "../ui/Icon";
import { Sheet } from "../ui/Sheet";
import { showError, showToast } from "../ui/toast";
import { canListen, listen, record, speak } from "./microphone";
import { WakeWord } from "./wakeWord";

const longest = 15_000; // milliseconds of one recording
const wordKey = "wake-word";
const listenKey = "wake-word-on";

type Reply = Schemas["VoiceReply"];

/** Microphone button. Tap to talk always works; listening for a wake word is optional and off by default. */
export function VoiceControl() {
  const [open, setOpen] = useState(false);
  const [reply, setReply] = useState<Reply>();
  const [word, setWord] = useState(() => localStorage.getItem(wordKey) ?? "Hey kitchen");
  const [listening, setListening] = useState(() => localStorage.getItem(listenKey) === "yes");
  const [draft, setDraft] = useState(word);
  const saveWord = () => {
    const next = draft.trim() || "Hey kitchen";
    localStorage.setItem(wordKey, next);
    setWord(next);
    setDraft(next);
  };
  const deaf = useRef(false); // while the app talks, so that it does not answer itself

  const say = async (body: { text?: string; audio?: string }) => {
    deaf.current = true;
    try {
      const answer = await unwrap(api.POST("/api/voice", { body }));
      setReply(answer);
      if (!open) showToast(answer.text);
      await speak(answer.text, answer.language);
    } catch (error) {
      showError(error);
    } finally {
      deaf.current = false;
    }
  };
  const command = useEffectEvent((text: string) => {
    if (text !== "") void say({ text });
    else showToast("Yes?");
  });
  const change = (on: boolean) => {
    localStorage.setItem(listenKey, on ? "yes" : "no");
    setListening(on);
  };
  const refused = useEffectEvent(() => {
    change(false);
    showToast("This browser does not allow listening. Tap the microphone to talk instead.");
  });
  useEffect(() => {
    if (!listening) return;
    const wake = new WakeWord(word);
    return listen(
      (sentence) => {
        const text = deaf.current ? undefined : wake.hear(sentence, Date.now());
        if (text !== undefined) command(text);
      },
      () => refused(),
    );
  }, [listening, word]);

  return (
    <>
      <Pressable role="button" aria-label="Voice control" onPress={() => setOpen(true)} style={[styles.button, listening && styles.active]}>
        <Icon name="mic" color={listening ? color.accent : color.text} size={20} />
      </Pressable>
      {open && (
        <Sheet title="Voice control" onClose={() => setOpen(false)}>
          <Talk onRecorded={(audio) => say({ audio })} />
          {reply && (
            <View role="status" aria-label="Answer" style={styles.reply}>
              {reply.heard !== "" && <Text style={styles.heard}>{`“${reply.heard}”`}</Text>}
              <Text style={styles.text}>{reply.text}</Text>
            </View>
          )}
          <Note>“Start the timer”, “next step”, “how long is left”, “two more minutes”, “we need milk”, or any question about the dish.</Note>
          <View style={styles.row}>
            <Field
              aria-label="Wake word"
              value={draft}
              onChangeText={setDraft}
              onBlur={saveWord}
              onSubmitEditing={saveWord}
            />
            <Button
              label={listening ? "Stop listening" : "Always listen"}
              kind={listening ? "primary" : "plain"}
              disabled={!canListen()}
              onPress={() => change(!listening)}
            />
          </View>
          <Note>
            {canListen()
              ? "Always listen: say the wake word, then the command. The browser may send everything it hears to its maker (Apple or Google) to recognise the words."
              : "This browser cannot listen all the time, but tap to talk works."}
          </Note>
        </Sheet>
      )}
    </>
  );
}

function Talk({ onRecorded }: { onRecorded: (audio: string) => Promise<void> }) {
  const [state, setState] = useState<"ready" | "recording" | "thinking">("ready");
  const stop = useRef<() => Promise<string>>(undefined);
  const timer = useRef<number>(undefined);
  const finish = async () => {
    window.clearTimeout(timer.current);
    const end = stop.current;
    stop.current = undefined;
    if (!end) return;
    setState("thinking");
    try {
      await onRecorded(await end());
    } catch (error) {
      showError(error);
    }
    setState("ready");
  };
  const begin = async () => {
    try {
      window.speechSynthesis?.cancel();
      stop.current = await record();
      setState("recording");
      timer.current = window.setTimeout(() => void finish(), longest);
    } catch (error) {
      showError(error);
    }
  };
  // Closing the dialog must also turn off the microphone.
  useEffect(
    () => () => {
      window.clearTimeout(timer.current);
      void stop.current?.().catch(() => undefined);
    },
    [],
  );
  const labels = { ready: "Tap and talk", recording: "Listening… tap when you are done", thinking: "Thinking…" };
  return (
    <Button
      label={labels[state]}
      icon="mic"
      kind="primary"
      disabled={state === "thinking"}
      onPress={() => void (state === "recording" ? finish() : begin())}
    />
  );
}

const styles = StyleSheet.create({
  button: { width: 44, height: 44, alignItems: "center", justifyContent: "center", backgroundColor: color.control, borderRadius: radius.control },
  active: { backgroundColor: color.accentSoft },
  row: { flexDirection: "row", gap: 8 },
  reply: { gap: 4 },
  heard: { color: color.muted, fontSize: 15 },
  text: { color: color.text, fontSize: 19, lineHeight: 27 },
});
