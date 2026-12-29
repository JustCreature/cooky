import { useSyncExternalStore } from "react";

const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/** How somebody wants the app to look on this device, such as without a list. It is still so after a reload. */
export function useKept(key: string): [on: boolean, toggle: () => void] {
  const on = useSyncExternalStore(subscribe, () => localStorage.getItem(key) === "yes");
  const toggle = () => {
    if (on) localStorage.removeItem(key);
    else localStorage.setItem(key, "yes");
    for (const listener of listeners) listener();
  };
  return [on, toggle];
}
