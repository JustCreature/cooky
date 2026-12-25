import { useSyncExternalStore } from "react";

export const tabs = [
  { id: "home", label: "Home" },
  { id: "cook", label: "Cook" },
  { id: "fridge", label: "Fridge" },
  { id: "macros", label: "Macros" },
  { id: "media", label: "Media" },
] as const;

export type TabId = (typeof tabs)[number]["id"];

export interface Route {
  tab: TabId;
  /** Selected item inside the tab, for example a recipe. */
  id?: number;
}

/** Opens a tab. The place lives in the URL hash, so it survives iPadOS reloading a suspended page. */
export function open(tab: TabId, id?: number) {
  window.location.hash = id === undefined ? tab : `${tab}/${id}`;
}

export function parseRoute(hash: string): Route {
  const [name, item] = hash.replace(/^#/, "").split("/");
  const tab = tabs.find((candidate) => candidate.id === name)?.id ?? "home";
  const id = Number(item);
  return Number.isInteger(id) && id > 0 ? { tab, id } : { tab };
}

function subscribe(listener: () => void) {
  window.addEventListener("hashchange", listener);
  return () => window.removeEventListener("hashchange", listener);
}

export function useRoute(): Route {
  return parseRoute(useSyncExternalStore(subscribe, () => window.location.hash));
}
