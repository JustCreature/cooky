import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../api/client";
import { useData } from "../api/useData";
import { color, radius } from "../theme";
import { Button, Field, Note } from "../ui/controls";
import { Icon } from "../ui/Icon";
import { Sheet } from "../ui/Sheet";
import { showError, showToast } from "../ui/toast";
import { useBusy } from "../ui/useBusy";
import { Talk } from "../voice/Talk";
import { place } from "./tabs";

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
    await unwrap(api.POST("/api/feedback", { body: { text, page: place() || undefined } }));
    showToast("Stored, thank you");
    onClose();
  };
  return (
    <Sheet title="Feedback" unsaved={talking || unheard !== undefined || text.trim() !== ""} onClose={onClose}>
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
      <Collected />
    </Sheet>
  );
}

const shownDone = 10; // the ones that were done last are enough
const doneAt = ({ addressed_at = "" }: { addressed_at?: string }) => Date.parse(addressed_at);

/** What people have said before, and what has become of it: first what is still open. */
function Collected() {
  const { data } = useData("feedback", () => unwrap(api.GET("/api/feedback", {})));
  const open = data?.filter((f) => !f.addressed_at) ?? [];
  const done = data?.filter((f) => f.addressed_at).sort((a, b) => doneAt(b) - doneAt(a)).slice(0, shownDone) ?? [];
  const mark = (id: number, addressed: boolean) => {
    const link = addressed ? window.prompt("Done. Link of the pull request, if there is one:") : "";
    if (link === null) return; // cancelled
    const body = { addressed, pr_url: link.trim() || undefined };
    change("feedback", api.PATCH("/api/feedback/{id}", { params: { path: { id } }, body })).catch(showError);
  };
  return [...open, ...done].map(({ id, text, sender, page, created_at, addressed_at, pr_url }) => (
    <View key={id} role="group" aria-label={text.slice(0, 60)} style={styles.item}>
      <View style={styles.words}>
        <Text numberOfLines={3} style={addressed_at ? styles.done : styles.said}>{text}</Text>
        <Text style={styles.about}>
          {[sender, page, new Date(created_at).toLocaleDateString("en-US", { month: "short", day: "numeric" }), addressed_at && "done"].filter(Boolean).join(" · ")}
        </Text>
      </View>
      {pr_url && <Button label={`#${pr_url.split("/").pop()}`} name="Open the pull request" onPress={() => window.open(pr_url, "_blank", "noopener")} />}
      <Button label={addressed_at ? "Reopen" : "Done"} onPress={() => mark(id, !addressed_at)} />
    </View>
  ));
}

const styles = StyleSheet.create({
  button: { width: 44, height: 48, alignItems: "center", justifyContent: "center", borderRadius: radius.control },
  text: { minHeight: 120, paddingVertical: 12, textAlignVertical: "top" },
  row: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8 },
  fill: { flexGrow: 1 },
  item: { flexDirection: "row", alignItems: "center", gap: 8, paddingTop: 10, borderTopWidth: 1, borderColor: color.border },
  words: { flex: 1, minWidth: 0, gap: 2 },
  said: { color: color.text, fontSize: 16 },
  done: { color: color.muted, fontSize: 16 },
  about: { color: color.muted, fontSize: 13 },
});
