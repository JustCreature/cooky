import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { Button, Note } from "../../ui/controls";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { showError } from "../../ui/toast";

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

/** Shows the language of recipes and opens the dialog to change it. */
export function LanguageButton({ onPress }: { onPress: () => void }) {
  const { data, error } = useData("settings", () => unwrap(api.GET("/api/settings")));
  return <Button label={data ? names[data.language] : error ? "Language" : "…"} name="Language of recipes" onPress={onPress} />;
}

export function LanguageSheet({ onClose }: { onClose: () => void }) {
  const { data, error } = useData("settings", () => unwrap(api.GET("/api/settings")));
  const choose = (language: Language) => {
    if (language === data?.language) return;
    change("settings", api.PUT("/api/settings", { body: { language } })).catch(showError);
  };
  return (
    <Sheet title="Language of recipes" onClose={onClose}>
      <Pills label="Language" options={languages} value={data?.language} onChange={choose} />
      {error && !data && <Note>Could not load the language: {error}</Note>}
      <Note>
        New recipes and goods are always in this language, also when a video or a message is in another one. Recipes that you already have stay as they are.
      </Note>
    </Sheet>
  );
}
