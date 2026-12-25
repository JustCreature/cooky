import { useEffect, useState } from "react";

export const tabs = [
  { id: "home", label: "Home" },
  { id: "cook", label: "Cook" },
  { id: "fridge", label: "Fridge" },
  { id: "macros", label: "Macros" },
  { id: "media", label: "Media" },
] as const;

export type TabId = (typeof tabs)[number]["id"];

function currentTab(): TabId {
  const hash = window.location.hash.slice(1);
  return tabs.find((tab) => tab.id === hash)?.id ?? "home";
}

/** The open tab lives in the URL hash, so it survives iPadOS reloading a suspended page. */
export function useTab(): [TabId, (tab: TabId) => void] {
  const [tab, setTab] = useState(currentTab);
  useEffect(() => {
    const update = () => setTab(currentTab());
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, []);
  return [tab, (next) => (window.location.hash = next)];
}
