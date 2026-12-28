import { useState } from "react";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { Button, Field, Note } from "../../ui/controls";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { showError } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";

type Language = Schemas["Settings"]["language"];

const names: Record<Language, string> = {
  en: "English",
  de: "Deutsch",
  ru: "Русский",
  uk: "Українська",
  es: "Español",
  fr: "Français",
  it: "Italiano",
  pl: "Polski",
  tr: "Türkçe",
};
const languages = (Object.keys(names) as Language[]).map((value) => ({ value, label: names[value] }));

/** Shows the language of the kitchen and opens the dialog to change it. */
export function LanguageButton({ onPress }: { onPress: () => void }) {
  const { data, error } = useData("settings", () => unwrap(api.GET("/api/settings")));
  return <Button label={data ? names[data.language] : error ? "Language" : "…"} name="Language of the kitchen" onPress={onPress} />;
}

export function LanguageSheet({ onClose }: { onClose: () => void }) {
  const { data, error } = useData("settings", () => unwrap(api.GET("/api/settings")));
  const choose = (language: Language) => {
    if (language === data?.language) return;
    change("settings", api.PUT("/api/settings", { body: { language } })).catch(showError);
  };
  return (
    <Sheet title="Language and assistant" onClose={onClose}>
      <Pills label="Language" options={languages} value={data?.language} onChange={choose} />
      {error && !data && <Note>Could not load the language: {error}</Note>}
      <Note>
        The assistant always answers in this language, whatever language you speak or write. New recipes and goods are in it, too. Recipes that you already have stay as they are.
      </Note>
      {data && <NameOfTheAssistant key={data.assistant_name} settings={data} />}
    </Sheet>
  );
}

function NameOfTheAssistant({ settings }: { settings: Schemas["Settings"] }) {
  const [name, setName] = useState(settings.assistant_name ?? "");
  const [busy, run] = useBusy();
  const save = () => run(() => change("settings", api.PUT("/api/settings", { body: { language: settings.language, assistant_name: name.trim() } })));
  const changed = name.trim() !== "" && name.trim() !== settings.assistant_name;
  return (
    <>
      <Field aria-label="Name of the assistant" placeholder="Jay" maxLength={20} value={name} onChangeText={setName} onSubmitEditing={() => changed && save()} />
      <Button label="Save the name" kind={changed ? "primary" : undefined} disabled={busy || !changed} onPress={save} />
      <Note>{`“${settings.assistant_name}, …” always reaches the assistant. Without the name, it only reacts when it is sure that you mean it.`}</Note>
    </>
  );
}
