import { useState } from "react";
import { Pressable, StyleSheet, View } from "react-native";

import { api, unwrap } from "../api/client";
import { color, radius } from "../theme";
import { Button, Field, Note } from "../ui/controls";
import { Icon } from "../ui/Icon";
import { Sheet } from "../ui/Sheet";
import { showToast } from "../ui/toast";
import { useBusy } from "../ui/useBusy";
import { Talk } from "../voice/Talk";

/** For everything about the app that does not work well. It is only stored, to plan work from it later. */
export function FeedbackButton() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Pressable role="button" aria-label="Feedback" onPress={() => setOpen(true)} style={styles.button}>
        <Icon name="feedback" color={color.muted} size={20} />
      </Pressable>
      {open && <FeedbackSheet onClose={() => setOpen(false)} />}
    </>
  );
}

function FeedbackSheet({ onClose }: { onClose: () => void }) {
  const [text, setText] = useState("");
  const [unheard, setUnheard] = useState<string>(); // a recording that could not be written down, because Gemini can be busy
  const [talking, setTalking] = useState(false);
  const [working, run] = useBusy();
  const busy = working || talking; // saving now would lose what is being said
  const hear = async (audio: string) => {
    try {
      const { text: heard } = await unwrap(api.POST("/api/feedback/transcript", { body: { audio } }));
      setUnheard(undefined);
      setText((before) => [before.trim(), heard].filter(Boolean).join(" "));
    } catch (error) {
      setUnheard(audio);
      throw error;
    }
  };
  const save = async () => {
    await unwrap(api.POST("/api/feedback", { body: { text, page: window.location.hash || undefined } }));
    showToast("Stored, thank you");
    onClose();
  };
  return (
    <Sheet title="Feedback" onClose={onClose}>
      <Note>What does not work well, or what is missing in this app?</Note>
      <Field
        aria-label="Your feedback"
        placeholder="Type it, or tap and talk"
        multiline
        maxLength={5000}
        value={text}
        onChangeText={setText}
        style={styles.text}
      />
      <View style={styles.row}>
        <Talk kind="plain" onRecorded={hear} longest={60_000} disabled={working} onActive={setTalking} />
        {unheard && <Button label="Try the recording again" disabled={busy} onPress={() => run(() => hear(unheard))} />}
        <View style={styles.fill} />
        <Button label="Save" name="Save feedback" kind="primary" disabled={busy || text.trim() === ""} onPress={() => run(save)} />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  button: { width: 44, height: 48, alignItems: "center", justifyContent: "center", borderRadius: radius.control },
  text: { minHeight: 120, paddingVertical: 12, textAlignVertical: "top" },
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8 },
  fill: { flexGrow: 1 },
});
