import { useEffect, useEffectEvent, useRef } from "react";

import { api, unwrap } from "../api/client";
import { showToast } from "../ui/toast";
import { tell } from "../voice/assistant";
import { soundContext } from "../voice/microphone";
import { duration } from "./timers";

const beep = 0.12; // seconds, shorter than any word: the assistant must not take the alarm for somebody who talks (see Ears)
const every = 0.45;

/** Browsers play nothing before the first tap on the page. */
async function ring(beeps: number) {
  const asked = Date.now();
  const sound = soundContext();
  await sound.resume();
  if (Date.now() - asked > 2000) return; // it had to wait for a tap, and by then everybody can see it
  for (let n = 0; n < beeps; n++) {
    const start = sound.currentTime + 0.05 + n * every;
    const tone = sound.createOscillator();
    const volume = sound.createGain();
    tone.frequency.value = n % 2 === 0 ? 880 : 1175;
    volume.gain.setValueAtTime(0, start);
    volume.gain.linearRampToValueAtTime(0.5, start + 0.01); // without the ramps, it clicks
    volume.gain.setValueAtTime(0.5, start + beep - 0.02);
    volume.gain.linearRampToValueAtTime(0, start + beep);
    tone.connect(volume).connect(sound.destination);
    tone.start(start);
    tone.stop(start + beep);
  }
}

/** Calls back with what is new in a list, but not with what was in it before the page was opened. */
function useNew<T extends { id: number }>(list: T[], onNew: (found: T[]) => void) {
  const ids = list.map(({ id }) => id).join();
  const known = useRef(ids);
  const compare = useEffectEvent((before: string[]) => {
    const found = list.filter(({ id }) => !before.includes(String(id)));
    if (found.length > 0) onNew(found);
  });
  useEffect(() => {
    const before = known.current.split(",");
    known.current = ids;
    compare(before);
  }, [ids]);
}

/** Rings when another timer is over. */
export const useAlarm = (over: { id: number }[]) => useNew(over, () => void ring(6));

/** Says that a timer is almost over, when somebody wants to know that. Only the assistant says it aloud, in the language of the kitchen. */
export const useWarning = (soon: { id: number; name: string; left: number }[]) =>
  useNew(soon, (timers) => {
    const text = (language: string) => timers.map(({ name, left }) => `${name}: ${duration(left, language)}`).join(". ");
    void ring(2);
    showToast(text("en"));
    unwrap(api.GET("/api/settings"))
      .then(({ language }) => tell(text(language), language))
      .catch(() => undefined); // everybody can still see and hear that something is up
  });
