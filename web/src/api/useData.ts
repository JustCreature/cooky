import { useEffect, useEffectEvent, useState } from "react";

import { live } from "./useLive";

export interface Loaded<T> {
  data?: T;
  error?: string;
}

/**
 * Loads data and reloads it when the server reports a change of the topic, when the
 * connection comes back, and when the key changes. Old data stays visible meanwhile.
 * Data that depends on several topics names all of them, separated by spaces.
 */
export function useData<T>(topic: string, load: () => Promise<T>, key: string | number = ""): Loaded<T> {
  const [state, setState] = useState<Loaded<T>>({});
  const loadLatest = useEffectEvent(load);
  useEffect(() => {
    let latest = 0;
    const refresh = async () => {
      const id = ++latest;
      try {
        const data = await loadLatest();
        if (id === latest) setState({ data });
      } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        if (id === latest) setState((previous) => ({ ...previous, error: message }));
      }
    };
    void refresh();
    const stop = live.onEvent((type) => {
      if (topic.split(" ").includes(type) || type === "connected") void refresh();
    });
    return () => {
      latest = -1;
      stop();
    };
  }, [topic, key]);
  return state;
}
