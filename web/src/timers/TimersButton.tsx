import { useState } from "react";

import { BarButton } from "../ui/BarButton";
import { TimerSheet } from "./TimerSheet";

/** Opens the timers that do not belong to a recipe. */
export function TimersButton() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <BarButton icon="stopwatch" label="Timers" onPress={() => setOpen(true)} />
      {open && <TimerSheet onClose={() => setOpen(false)} />}
    </>
  );
}
