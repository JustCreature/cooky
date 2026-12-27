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

// On the Home Screen of an iPad, the microphone stops and needs a new permission when the address changes, also after the "#".
// See https://bugs.webkit.org/show_bug.cgi?id=215884. There, the place is only stored.
const placeKey = "place";
const installed = () => "standalone" in navigator && navigator.standalone === true;

/** Where the app is, such as "#cook/12". It survives iPadOS reloading a suspended page. */
export const place = () => (installed() && sessionStorage.getItem(placeKey)) || window.location.hash;

/** Opens a tab. */
export function open(tab: TabId, id?: number) {
  const next = id === undefined ? tab : `${tab}/${id}`;
  if (!installed()) {
    window.location.hash = next;
    return;
  }
  sessionStorage.setItem(placeKey, `#${next}`);
  window.dispatchEvent(new HashChangeEvent("hashchange"));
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
  return parseRoute(useSyncExternalStore(subscribe, place));
}
