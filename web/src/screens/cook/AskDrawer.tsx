import { useRef, useState } from "react";
import { type DimensionValue, Modal, Pressable, ScrollView, type ScrollViewInstance, StyleSheet, Text, View } from "react-native";

import { api, type Schemas, unwrap } from "../../api/client";
import { color, radius } from "../../theme";
import { Button, Field } from "../../ui/controls";
import { useBubbleSpace } from "../../timers/TimersContext";
import { showError } from "../../ui/toast";

type Message = Schemas["ChatMessage"];

const suggestions = ["It is too salty, how do I fix it?", "What can I use instead?", "How do I know it is done?"];

interface AskDrawerProps {
  recipe: Schemas["Recipe"];
  visible: boolean;
  onClose: () => void;
}

/** Chat about the open recipe. The server adds the recipe, current step and timers to every question. */
export function AskDrawer({ recipe, visible, onClose }: AskDrawerProps) {
  const [messages, setMessages] = useState<Message[]>([]);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const timers = useBubbleSpace(); // they are on top of it
  const log = useRef<ScrollViewInstance>(null);

  const ask = async (question: string) => {
    if (busy || question.trim() === "") return;
    const conversation: Message[] = [...messages, { role: "user", text: question }];
    setMessages(conversation);
    setDraft("");
    setBusy(true);
    try {
      const { text } = await unwrap(
        // The server accepts 40 messages. An odd number keeps the first one a question.
        api.POST("/api/recipes/{id}/ask", { params: { path: { id: recipe.id } }, body: { messages: conversation.slice(-39) } }),
      );
      setMessages([...conversation, { role: "assistant", text }]);
    } catch (error) {
      showError(error);
      setMessages(messages);
      setDraft(question); // ready to send again
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal visible={visible} transparent onRequestClose={onClose}>
      <View style={styles.overlay}>
        <Pressable aria-label="Close chat" onPress={onClose} style={styles.outside} />
        <View role="complementary" aria-label="Ask Gemini" style={[styles.drawer, timers > 0 && { paddingBottom: 88 + timers }]}>
          <View style={styles.header}>
            <View style={styles.fill}>
              <Text role="heading" style={styles.title}>Ask Gemini</Text>
              <Text numberOfLines={1} style={styles.context}>{recipe.title}</Text>
            </View>
            <Button label="✕" name="Close" onPress={onClose} />
          </View>
          <ScrollView
            ref={log}
            role="log"
            style={styles.fill}
            contentContainerStyle={styles.messages}
            onContentSizeChange={() => log.current?.scrollToEnd({ animated: false })}
          >
            {messages.length === 0 && (
              <Text style={styles.context}>Ask about substitutions, rescue tips or timing. Gemini knows the recipe and your current step.</Text>
            )}
            {messages.map((message, index) => (
              <Text key={index} selectable style={[styles.message, message.role === "user" && styles.mine]}>{message.text}</Text>
            ))}
            {busy && <Text style={styles.context}>Thinking…</Text>}
          </ScrollView>
          {messages.length === 0 && (
            <View style={styles.suggestions}>
              {suggestions.map((text) => (
                <Button key={text} label={text} onPress={() => void ask(text)} />
              ))}
            </View>
          )}
          <View style={styles.input}>
            <Field
              aria-label="Your question"
              placeholder="Your question"
              value={draft}
              onChangeText={setDraft}
              onSubmitEditing={() => void ask(draft)}
              submitBehavior="submit"
            />
            <Button label="Send" kind="primary" disabled={busy || draft.trim() === ""} onPress={() => void ask(draft)} />
          </View>
        </View>
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  overlay: { flex: 1, flexDirection: "row" },
  outside: { flex: 1, backgroundColor: "rgba(0, 0, 0, 0.5)" },
  drawer: {
    width: 400,
    maxWidth: "92%",
    padding: 16,
    paddingTop: "max(16px, env(safe-area-inset-top))" as DimensionValue, // the status bar of the installed app
    paddingBottom: "max(16px, env(safe-area-inset-bottom))" as DimensionValue,
    gap: 12,
    backgroundColor: "#1b1815",
    borderLeftWidth: 1,
    borderColor: color.accent,
  },
  fill: { flex: 1, minWidth: 0 },
  header: { flexDirection: "row", alignItems: "center", gap: 10 },
  title: { color: color.text, fontSize: 20, fontWeight: "700" },
  context: { color: color.muted, fontSize: 15, lineHeight: 22 },
  messages: { gap: 10 },
  message: {
    alignSelf: "flex-start",
    maxWidth: "92%",
    padding: 12,
    overflow: "hidden",
    color: color.text,
    fontSize: 16,
    lineHeight: 23,
    backgroundColor: color.control,
    borderRadius: radius.card,
  },
  mine: { alignSelf: "flex-end", backgroundColor: color.accentSoft },
  suggestions: { gap: 8, alignItems: "flex-start" },
  input: { flexDirection: "row", gap: 8 },
});
