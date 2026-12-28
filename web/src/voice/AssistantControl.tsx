import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, type Schemas, unwrap } from "../api/client";
import { useData } from "../api/useData";
import { color, radius } from "../theme";
import { useBubbleSpace } from "../timers/TimersContext";
import { Button, Note } from "../ui/controls";
import { Icon } from "../ui/Icon";
import { type Assistant, beQuiet, restoreAssistant, tapAssistant, useAssistant } from "./assistant";
import { speak, unlockSpeech } from "./microphone";
import { Talk } from "./Talk";

function describe({ on, microphone, dialogue }: Assistant): string {
  if (!on) return "Tap to talk";
  if (microphone === "starting") return "Starting…";
  if (microphone === "asleep") return "Tap to continue";
  return dialogue ? "Talking" : "Listening";
}

/** Turns the voice assistant on and off. While it is on, the app works as usual, and a small window shows what the assistant says. */
export function AssistantControl({ compact }: { compact: boolean }) {
  const assistant = useAssistant();
  const { on } = assistant;
  const { data } = useData("settings", () => unwrap(api.GET("/api/settings")));
  const name = data?.assistant_name;
  useEffect(unlockSpeech, []);
  useEffect(restoreAssistant, []);
  return (
    <>
      <Pressable
        role="switch"
        aria-label={name ? `Assistant ${name}` : "Assistant"}
        aria-checked={on}
        onPress={tapAssistant}
        style={[styles.switch, compact ? styles.compact : styles.wide, on && styles.on]}
      >
        <Icon name="mic" color={on ? color.accent : color.text} size={20} />
        {!compact && (
          <View style={styles.words}>
            <Text numberOfLines={1} style={styles.title}>{name ?? "Assistant"}</Text>
            <Text numberOfLines={1} style={styles.subtitle}>{describe(assistant)}</Text>
          </View>
        )}
      </Pressable>
      {on && (assistant.dialogue || assistant.alone) && createPortal(<Window {...assistant} />, document.body)}
    </>
  );
}

/** What was said last, above the bottom bar. The rest of the screen stays free. */
function Window({ dialogue, alone }: Assistant) {
  const space = useBubbleSpace();
  return (
    <View role="status" aria-label="Conversation" style={[styles.window, { bottom: 96 + space }]}>
      {alone || !dialogue ? <Recorder /> : <Words {...dialogue} />}
      <Button label="✕" name="Hang up" onPress={beQuiet} />
    </View>
  );
}

function Words({ ready, heard, said }: NonNullable<Assistant["dialogue"]>) {
  const nothing = heard === "" && said === "";
  return (
    <View style={styles.words}>
      {heard !== "" && <Text numberOfLines={2} style={styles.heard}>{`“${heard.trim()}”`}</Text>}
      <Text style={styles.said}>{said.trim() || (!ready ? "Connecting…" : nothing ? "I am listening…" : "…")}</Text>
      {ready && nothing && <Note>“Two more minutes”, “We need milk”, “I had two eggs”, or any question about cooking</Note>}
    </View>
  );
}

/** Replaces a conversation when Gemini cannot talk: people record one sentence after the other, and the iPad reads the answers aloud. */
function Recorder() {
  const [reply, setReply] = useState<Schemas["VoiceReply"]>();
  const ask = async (audio: string) => {
    const answer = await unwrap(api.POST("/api/voice", { body: { audio } }));
    setReply(answer);
    await speak(answer.text, answer.language);
  };
  return (
    <View style={styles.words}>
      {reply ? (
        <>
          {reply.heard !== "" && <Text style={styles.heard}>{`“${reply.heard}”`}</Text>}
          <Text style={styles.said}>{reply.text}</Text>
        </>
      ) : (
        <Note>Gemini cannot talk right now, but it understands recordings.</Note>
      )}
      <Talk immediately onRecorded={ask} />
    </View>
  );
}

const styles = StyleSheet.create({
  switch: {
    minHeight: 44,
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
    backgroundColor: color.control,
    borderWidth: 1,
    borderColor: "transparent",
    borderRadius: radius.control,
  },
  on: { backgroundColor: color.accentSoft, borderColor: color.accent },
  wide: { flex: 1, minWidth: 0, paddingHorizontal: 12 },
  compact: { width: 44, justifyContent: "center" },
  words: { flex: 1, minWidth: 0, gap: 4 },
  title: { color: color.text, fontSize: 15, fontWeight: "600" },
  subtitle: { color: color.muted, fontSize: 12 },
  window: {
    position: "fixed" as "absolute", // works in browsers, but react-native has no type for it
    left: 16,
    right: 16,
    zIndex: 10_000, // above everything, like a toast
    flexDirection: "row",
    alignItems: "center",
    gap: 14,
    maxWidth: 560,
    marginHorizontal: "auto",
    padding: 14,
    backgroundColor: "#1b1815",
    borderWidth: 1,
    borderColor: color.accent,
    borderRadius: radius.card,
  },
  heard: { color: color.muted, fontSize: 15 },
  said: { color: color.text, fontSize: 19, lineHeight: 27 },
});
