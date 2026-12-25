import { useRef, useState } from "react";

import { showError } from "./toast";

/** Runs one action at a time: an impatient second tap is ignored until the first one is done. */
export function useBusy() {
  const [busy, setBusy] = useState(false);
  const running = useRef(false); // the state only changes with the next render, two taps can be faster
  const run = (work: () => Promise<unknown>) => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    work()
      .catch(showError)
      .finally(() => {
        running.current = false;
        setBusy(false);
      });
  };
  return [busy, run] as const;
}
