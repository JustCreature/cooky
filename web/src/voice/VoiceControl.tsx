import { useEffect, useEffectEvent, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, type Schemas, unwrap } from "../api/client";
import { color, radius } from "../theme";
import { Button, Field, Note } from "../ui/controls";
import { Icon } from "../ui/Icon";
import { Sheet } from "../ui/Sheet";
import { showError, showToast } from "../ui/toast";
import { converse, type Dialogue, follow, silence, type VoiceEvent } from "./conversation";
import { canListen, holdMicrophone, listen, speak, unlockSpeech, useMicrophoneHeld } from "./microphone";
import { Talk } from "./Talk";
import { WakeWord } from "./wakeWord";

const wordKey = "wake-word";
const listenKey = "wake-word-on";

type Reply = Schemas["VoiceReply"];

/**
 * Microphone button. A tap or the wake word starts a conversation with Gemini. When it cannot talk, people record one sentence after the
 * other. Listening for the wake word is optional and off by default.
 */
export function VoiceControl() {
  const [open, setOpen] = useState(false);
  const [reply, setReply] = useState<Reply>();
  const [dialogue, setDialogue] = useState<Dialogue>(); // while somebody talks with Gemini
  const [alone, setAlone] = useState(false); // Gemini cannot talk
  const hangUp = useRef<() => void>(undefined);
  const release = useRef<() => void>(undefined);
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
  const talking = useMicrophoneHeld(); // somebody taps to talk, here or in another dialog

  const answer = async (get: () => Promise<Reply>) => {
    deaf.current = true;
    try {
      const answer = await get();
      setReply(answer);
      if (!open) showToast(answer.text);
      await speak(answer.text, answer.language);
    } catch (error) {
      showError(error);
    } finally {
      deaf.current = false;
    }
  };
  const begin = (first = "") => {
    if (dialogue) return;
    window.speechSynthesis?.cancel();
    release.current ??= holdMicrophone();
    setReply(undefined);
    setDialogue(silence);
    const happened = (event: VoiceEvent) => {
      if (event.type !== "end" && event.type !== "answered" && event.type !== "unavailable") return setDialogue((now) => now && follow(now, event));
      setDialogue(undefined);
      if (event.type === "unavailable") {
        setAlone(true);
        setOpen(true); // after the wake word, it was closed
      }
      if (event.type === "answered") void answer(() => Promise.resolve({ heard: first, text: event.text ?? "", language: event.language ?? "en" }));
    };
    hangUp.current = converse(first, happened, (error) => {
      setDialogue(undefined);
      showError(error);
    });
  };
  const stop = () => {
    hangUp.current?.();
    setDialogue(undefined);
  };
  const close = () => {
    stop();
    setAlone(false);
    setOpen(false);
  };
  const command = useEffectEvent((text: string) => begin(text));
  useEffect(() => {
    if (dialogue) return;
    // The recording that replaces a conversation takes the microphone first, so that the wake word stays off in between.
    const timer = window.setTimeout(() => {
      release.current?.();
      release.current = undefined;
    }, 0);
    return () => window.clearTimeout(timer);
  }, [dialogue]);
  useEffect(() => () => hangUp.current?.(), []);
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
    return listen(
      (sentence) => {
        const text = deaf.current ? undefined : wake.hear(sentence, Date.now());
        if (text !== undefined) command(text);
      },
      () => refused(),
    );
  }, [listening, talking, word]);

  return (
    <>
      <Pressable role="button" aria-label="Voice control" onPress={() => setOpen(true)} style={[styles.button, listening && styles.active]}>
        <Icon name="mic" color={listening ? color.accent : color.text} size={20} />
      </Pressable>
      {!open &&
        dialogue &&
        createPortal(
          <View style={styles.corner}>
            <Conversation dialogue={dialogue} onStop={stop} />
          </View>,
          document.body,
        )}
      {open && (
        <Sheet title="Voice control" onClose={close}>
          {dialogue && <Conversation dialogue={dialogue} onStop={stop} />}
          {!dialogue && alone && <Talk immediately onRecorded={(audio) => answer(() => unwrap(api.POST("/api/voice", { body: { audio } })))} />}
          {!dialogue && !alone && <Button label="Tap and talk" icon="mic" kind="primary" onPress={() => begin()} />}
          {reply && (
            <View role="status" aria-label="Answer" style={styles.reply}>
              {reply.heard !== "" && <Text style={styles.heard}>{`“${reply.heard}”`}</Text>}
              <Text style={styles.text}>{reply.text}</Text>
            </View>
          )}
          <Note>“Start the timer”, “next step”, “how long is left”, “two more minutes”, “we need milk”, or any question about the dish. Talk as long as you like, and interrupt whenever you want.</Note>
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

function Conversation({ dialogue: { ready, heard, said }, onStop }: { dialogue: Dialogue; onStop: () => void }) {
  return (
    <View role="status" aria-label="Conversation" style={styles.conversation}>
      <View style={styles.words}>
        {heard !== "" && <Text style={styles.heard}>{`“${heard.trim()}”`}</Text>}
        <Text style={styles.text}>{said.trim() || (!ready ? "Connecting…" : heard === "" ? "I am listening…" : "…")}</Text>
      </View>
      <Button label="Hang up" onPress={onStop} />
    </View>
  );
}

const styles = StyleSheet.create({
  button: { width: 44, height: 44, alignItems: "center", justifyContent: "center", backgroundColor: color.control, borderRadius: radius.control },
  active: { backgroundColor: color.accentSoft },
  row: { flexDirection: "row", gap: 8 },
  reply: { gap: 4 },
  conversation: {
    flexDirection: "row",
    alignItems: "center",
    gap: 14,
    padding: 14,
    backgroundColor: "#1b1815",
    borderWidth: 1,
    borderColor: color.accent,
    borderRadius: radius.card,
  },
  words: { flex: 1, gap: 4 },
  corner: { position: "fixed" as "absolute", left: 16, right: 16, bottom: 96, maxWidth: 560, marginHorizontal: "auto", zIndex: 10_000 }, // above everything, like a toast
  heard: { color: color.muted, fontSize: 15 },
  text: { color: color.text, fontSize: 19, lineHeight: 27 },
});
