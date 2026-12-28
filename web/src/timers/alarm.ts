import { useEffect, useRef } from "react";

import { soundContext } from "../voice/microphone";

const beep = 0.12; // seconds, shorter than any word: the assistant must not take the alarm for somebody who talks (see Ears)
const every = 0.45;
const beeps = 6;

/** Says that a timer is over. Browsers play nothing before the first tap on the page. */
async function ring() {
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

/** Rings when another timer is over, but not for the ones that were over before the page was opened. */
export function useAlarm(over: { id: number }[]) {
  const ids = over.map(({ id }) => id).join();
  const known = useRef(ids);
  useEffect(() => {
    const before = known.current.split(",");
    known.current = ids;
    if (ids.split(",").some((id) => id !== "" && !before.includes(id))) void ring();
  }, [ids]);
}
