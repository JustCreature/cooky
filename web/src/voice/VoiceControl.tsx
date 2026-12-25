import { useEffect, useEffectEvent, useRef, useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, type Schemas, unwrap } from "../api/client";
import { color, radius } from "../theme";
import { Button, Field, Note } from "../ui/controls";
import { Icon } from "../ui/Icon";
import { Sheet } from "../ui/Sheet";
import { showError, showToast } from "../ui/toast";
import { canListen, listen, record, speak, unlockSpeech } from "./microphone";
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
  const stopListening = useRef<() => void>(undefined);
  // Tap to talk needs the microphone for itself, until its answer was spoken. The dialog can be opened again before that.
  const [talks, setTalks] = useState(0);
  const beginTalk = () => {
    stopListening.current?.(); // now, not with the next render: the recording starts immediately
    setTalks((count) => count + 1);
  };
  const endTalk = () => setTalks((count) => count - 1);
  const talking = talks > 0;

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
  useEffect(unlockSpeech, []);
  useEffect(() => {
    if (!listening || talking) return;
    const wake = new WakeWord(word);
    const stop = listen(
      (sentence) => {
        const text = deaf.current ? undefined : wake.hear(sentence, Date.now());
        if (text !== undefined) command(text);
      },
      () => refused(),
    );
    stopListening.current = stop;
    return stop;
  }, [listening, talking, word]);

  return (
    <>
      <Pressable role="button" aria-label="Voice control" onPress={() => setOpen(true)} style={[styles.button, listening && styles.active]}>
        <Icon name="mic" color={listening ? color.accent : color.text} size={20} />
      </Pressable>
      {open && (
        <Sheet title="Voice control" onClose={() => setOpen(false)}>
          <Talk onBegin={beginTalk} onRecorded={(audio) => say({ audio })} onEnd={endTalk} />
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

interface TalkProps {
  onBegin: () => void;
  onRecorded: (audio: string) => Promise<void>;
  /** Called once for every onBegin, also when the dialog was closed meanwhile. */
  onEnd: () => void;
}

function Talk({ onBegin, onRecorded, onEnd }: TalkProps) {
  const [state, setState] = useState<"ready" | "starting" | "recording" | "thinking">("ready");
  const stop = useRef<() => Promise<string>>(undefined);
  const timer = useRef<number>(undefined);
  const closed = useRef(false);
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
    onEnd();
    setState("ready");
  };
  const discard = async () => {
    const end = stop.current;
    stop.current = undefined;
    if (!end) return;
    await end().catch(() => undefined);
    onEnd();
  };
  const begin = async () => {
    setState("starting"); // the browser may ask for permission first
    onBegin();
    try {
      window.speechSynthesis?.cancel();
      stop.current = await record();
    } catch (error) {
      onEnd();
      setState("ready");
      showError(error);
      return;
    }
    if (closed.current) return discard();
    setState("recording");
    timer.current = window.setTimeout(() => void finish(), longest);
  };
  // Closing the dialog must also turn off the microphone.
  const close = useEffectEvent(() => {
    closed.current = true;
    window.clearTimeout(timer.current);
    void discard();
  });
  useEffect(() => {
    closed.current = false;
    return () => close();
  }, []);
  const labels = { ready: "Tap and talk", starting: "Starting…", recording: "Listening… tap when you are done", thinking: "Thinking…" };
  return (
    <Button
      label={labels[state]}
      icon="mic"
      kind="primary"
      disabled={state === "starting" || state === "thinking"}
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
