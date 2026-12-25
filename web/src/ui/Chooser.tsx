import { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { color, radius } from "../theme";
import { Field, Note } from "./controls";

const maxResults = 8;

interface ChooserProps {
  label: string;
  empty: string;
  options?: { id: number; name: string; detail: string; disabled?: boolean }[];
  selected?: number;
  onSelect: (id: number) => void;
}

/** Finds one item in a long list by typing a part of its name. */
export function Chooser({ label, empty, options, selected, onSelect }: ChooserProps) {
  const [search, setSearch] = useState("");
  const found = options?.filter(({ name }) => name.toLowerCase().includes(search.trim().toLowerCase()));
  return (
    <>
      <Field aria-label={label} placeholder={label} value={search} onChangeText={setSearch} />
      {found?.length === 0 && <Note>{search ? "Nothing found" : empty}</Note>}
      <View role="radiogroup" aria-label="Results" style={styles.list}>
        {found?.slice(0, maxResults).map(({ id, name, detail, disabled = false }) => (
          <Pressable
            key={id}
            role="radio"
            aria-label={name}
            aria-checked={id === selected}
            disabled={disabled}
            onPress={() => onSelect(id)}
            style={[styles.option, id === selected && styles.selected, disabled && styles.disabled]}
          >
            <Text style={styles.name}>{name}</Text>
            <Text style={styles.detail}>{detail}</Text>
          </Pressable>
        ))}
      </View>
      {found && found.length > maxResults && <Text style={styles.detail}>{`${found.length - maxResults} more, type to find them`}</Text>}
    </>
  );
}

const styles = StyleSheet.create({
  list: { gap: 6 },
  option: {
    minHeight: 44,
    paddingHorizontal: 12,
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
    backgroundColor: color.control,
    borderWidth: 1,
    borderColor: "transparent",
    borderRadius: radius.control,
  },
  selected: { borderColor: color.accent, backgroundColor: color.accentSoft },
  disabled: { opacity: 0.5 },
  name: { flex: 1, color: color.text, fontSize: 16 },
  detail: { color: color.muted, fontSize: 13 },
});
