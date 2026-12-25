import { useEffect, useSyncExternalStore } from "react";

import { Live } from "./live";

export const live = new Live({ open: () => new EventSource("/api/events") });

/** Runs the live connection for as long as the app is mounted. */
export function useLiveConnection() {
  useEffect(() => {
    live.connect();
    const wake = () => {
      if (document.visibilityState === "visible") live.connect();
    };
    document.addEventListener("visibilitychange", wake);
    return () => {
      document.removeEventListener("visibilitychange", wake);
      live.close();
    };
  }, []);
}

export function useConnected(): boolean {
  return useSyncExternalStore(live.onStatus, () => live.connected);
}
