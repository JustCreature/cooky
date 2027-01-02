import { useSyncExternalStore } from "react";

import { showError, showToast } from "../ui/toast";
import { type Conversation, converse, type Dialogue, follow, silence, type VoiceEvent } from "./conversation";
import { Ears } from "./ears";
import { holdMicrophone, onMicrophoneHeld, openMicrophone, renewSoundContext, soundContext, speak } from "./microphone";
import { Downsampler } from "./pcm";

const onKey = "assistant-on";
const readable = 15_000; // milliseconds that an answer stays on the screen
const rest = 60_000; // until the next try when Gemini cannot talk
const deaf = 3000; // milliseconds without any sound, not even the noise of a quiet room: then the microphone does not work

export interface Assistant {
  on: boolean;
  /** Whether the microphone works by now. After the page was loaded, some browsers need a tap first: then it sleeps. */
  microphone: "starting" | "asleep" | "works";
  /** What was said last, as long as it matters. */
  dialogue?: Dialogue;
  /** Gemini cannot talk, so somebody can record a sentence instead. */
  alone: boolean;
}

/**
 * The voice assistant. While it is on, it listens on all tabs, without a dialog. Only the device hears that, until somebody talks: then a
 * conversation with Gemini begins, which ends by itself.
 */
let state: Assistant = { on: false, microphone: "starting", alone: false };
const listeners = new Set<() => void>();
const set = (change: Partial<Assistant>) => {
  state = { ...state, ...change };
  for (const listener of listeners) listener();
};
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => void listeners.delete(listener);
};
export const useAssistant = () => useSyncExternalStore(subscribe, () => state);

let ears = new Ears();
let closeMicrophone: (() => void) | undefined;
let attempt = 0; // to open the microphone: only the newest one counts, because the question for permission can take long
let conversation: Conversation | undefined;
let held = false; // somebody records something else
let restUntil = 0;
let fading: number | undefined;
let soundAt = 0; // when the microphone has delivered the last sound
let listening: number | undefined; // the timer that waits for it

/** Starts to talk with Gemini: at once after a tap, and otherwise with the sentence that somebody is just saying. */
function talk(tapped: boolean) {
  if (tapped) set({ dialogue: silence, alone: false });
  conversation = converse(!tapped, (event) => happened(event, tapped));
  if (!tapped) for (const sound of ears.recent()) conversation.hear(sound);
}

function happened(event: VoiceEvent, tapped: boolean) {
  if (event.type === "end" || event.type === "unavailable") {
    conversation = undefined;
    window.clearTimeout(fading);
    if (event.type === "unavailable") restUntil = Date.now() + rest;
    set({ dialogue: undefined, alone: event.type === "unavailable" && tapped });
    return;
  }
  const words = event.type === "heard" || event.type === "said";
  if (state.dialogue || words) set({ dialogue: follow(state.dialogue ?? { ...silence, ready: true }, event) });
  if (!words) return;
  window.clearTimeout(fading);
  fading = window.setTimeout(() => set({ dialogue: undefined }), readable); // the conversation goes on
}

function hangUp() {
  conversation?.hangUp();
  conversation = undefined;
  window.clearTimeout(fading);
  set({ dialogue: undefined, alone: false });
}

function hear(sound: Int16Array<ArrayBuffer>) {
  if (held) return;
  ears.hear(sound);
  if (conversation) {
    conversation.hear(sound);
    if (ears.talking) conversation.goOn();
  } else if (ears.talking && !state.alone && Date.now() > restUntil) talk(false);
}

/**
 * After a tap, people talk at once, and nobody notices that the microphone is silent. So it gets one more chance with everything new. When that does not
 * help, they have to know, because they would only talk to themselves.
 */
function expectSound(again: boolean) {
  const since = Date.now();
  window.clearTimeout(listening);
  listening = window.setTimeout(() => {
    if (!state.on || held || soundAt >= since) return;
    closeMicrophone?.();
    closeMicrophone = undefined;
    hangUp();
    if (again) {
      turnOff();
      showToast("The microphone is silent. Close the app and open it again.");
      return;
    }
    renewSoundContext();
    set({ microphone: "starting", dialogue: silence });
    open(true, true).catch(failed);
  }, deaf);
}

async function open(tapped: boolean, again = false) {
  const mine = ++attempt;
  const context = soundContext();
  void context.resume();
  const sampler = new Downsampler(context.sampleRate, 16_000);
  ears = new Ears();
  const close = await openMicrophone(
    context,
    (samples) => {
      if (samples.some((sample) => sample !== 0)) soundAt = Date.now();
      hear(sampler.feed(samples));
    },
    () => void reopen(),
  ).catch((error: unknown) => {
    if (mine === attempt) throw error;
  });
  if (mine !== attempt || !close) return close?.(); // somebody was faster than the question for permission
  closeMicrophone = close;
  const awake = () => state.on && set({ microphone: context.state === "running" ? "works" : "asleep" });
  context.onstatechange = awake;
  awake();
  if (!tapped) return;
  talk(true);
  expectSound(again);
}

/** The system has taken the microphone away, for example for a call. It gives it back when somebody looks at the app again. */
async function reopen() {
  closeMicrophone?.();
  closeMicrophone = undefined;
  hangUp();
  set({ microphone: "starting" });
  if (document.visibilityState !== "visible") {
    await new Promise((resolve) => document.addEventListener("visibilitychange", resolve, { once: true }));
  }
  if (state.on) await open(false).catch(failed);
}

const failed = (error: unknown) => {
  turnOff();
  showError(error);
};

/** Turns the assistant on or off. A tap that wakes up the microphone does nothing else. */
export function tapAssistant() {
  if (state.on) return state.microphone === "asleep" ? undefined : turnOff();
  localStorage.setItem(onKey, "yes");
  restUntil = 0;
  set({ on: true, microphone: "starting", dialogue: silence, alone: false });
  open(true).catch(failed);
}

function turnOff() {
  attempt++;
  window.clearTimeout(listening);
  localStorage.removeItem(onKey);
  set({ on: false });
  hangUp();
  closeMicrophone?.();
  closeMicrophone = undefined;
}

/** Ends what is going on now. The assistant keeps listening. */
export function beQuiet() {
  hangUp();
  ears = new Ears(); // the last sentence has been dealt with
}

onMicrophoneHeld((now) => {
  held = now;
  if (now && conversation) hangUp();
  if (!now) ears = new Ears();
});

/** Lets the assistant say something by itself, when it is on and nobody is talking with it. It does not hear itself meanwhile. */
export function tell(text: string, language: string) {
  if (!state.on || conversation || held) return;
  void speak(text, language).finally(holdMicrophone());
}

/** Turns the assistant on again after the page was loaded, when it was on before. */
export function restoreAssistant(): () => void {
  const wake = () => {
    if (state.on && soundContext().state !== "running") void soundContext().resume();
  };
  window.addEventListener("click", wake, { capture: true });
  document.addEventListener("visibilitychange", wake);
  if (localStorage.getItem(onKey) === "yes" && !state.on) {
    set({ on: true });
    open(false).catch(() => {
      turnOff();
      showToast("The microphone is off. Tap the assistant to turn it on again.");
    });
  }
  return () => {
    window.removeEventListener("click", wake, { capture: true });
    document.removeEventListener("visibilitychange", wake);
  };
}
