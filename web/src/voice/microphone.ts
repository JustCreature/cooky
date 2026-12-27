import { useSyncExternalStore } from "react";

import { encodeWav } from "./wav";

// Web only: a native build needs the audio modules of Expo here.

const rate = 16_000; // enough for speech, and small

let holds = 0;
let stopListening: (() => void) | undefined; // of the wake word
const holdListeners = new Set<() => void>();
const changeHolds = (by: number) => {
  holds += by;
  for (const listener of holdListeners) listener();
};

/** Keeps the microphone for one dialog until the returned function is called. Listening for the wake word pauses meanwhile. */
export function holdMicrophone(): () => void {
  stopListening?.(); // now, not with the next render: the recording starts immediately
  changeHolds(1);
  let held = true;
  return () => {
    if (held) changeHolds(-1);
    held = false;
  };
}

const subscribe = (listener: () => void) => {
  holdListeners.add(listener);
  return () => void holdListeners.delete(listener);
};

export const useMicrophoneHeld = () => useSyncExternalStore(subscribe, () => holds > 0);

let context: AudioContext | undefined;

/** Conversations go through one context: Safari allows only a few, and plays nothing before a tap has started it. */
export function soundContext(): AudioContext {
  context ??= new AudioContext();
  void context.resume();
  return context;
}

const permission = (audio: MediaTrackConstraints | true) =>
  navigator.mediaDevices.getUserMedia({ audio }).catch(() => {
    throw new Error("The microphone is not available. Allow it in the settings of the browser.");
  });

/** Reports everything that the microphone hears until the returned function is called. It does not hear what the app itself says. */
export async function openMicrophone(sound: AudioContext, onSound: (samples: Float32Array) => void): Promise<() => void> {
  const stream = await permission({ echoCancellation: true, noiseSuppression: true, autoGainControl: true });
  const close = () => {
    for (const track of stream.getTracks()) track.stop(); // turns off the red light
  };
  try {
    await sound.audioWorklet.addModule("/microphone.js"); // the browser loads it only once
  } catch (error) {
    close();
    throw error;
  }
  const source = sound.createMediaStreamSource(stream);
  const listener = new AudioWorkletNode(sound, "microphone");
  listener.port.onmessage = ({ data }: MessageEvent<Float32Array>) => onSound(data);
  source.connect(listener).connect(sound.destination); // it plays nothing, but Safari only runs what leads to the speaker
  return () => {
    listener.port.onmessage = null;
    source.disconnect();
    listener.disconnect();
    close();
  };
}

/** Records until the returned function is called, which gives a base64 encoded WAV file. */
export async function record(): Promise<() => Promise<string>> {
  const stream = await permission(true);
  const recorder = new MediaRecorder(stream);
  const parts: Blob[] = [];
  recorder.ondataavailable = ({ data }) => parts.push(data);
  const stopped = new Promise((resolve) => (recorder.onstop = resolve));
  recorder.start();
  return async () => {
    if (recorder.state !== "inactive") recorder.stop();
    await stopped;
    for (const track of stream.getTracks()) track.stop(); // turns off the red light
    return toWav(new Blob(parts));
  };
}

/** Browsers record in different formats, and Gemini reads all of them as WAV. */
async function toWav(recording: Blob): Promise<string> {
  const context = new AudioContext();
  try {
    // A microphone can take a moment to start. A very short recording then contains no sound at all.
    const sound = await context.decodeAudioData(await recording.arrayBuffer()).catch(() => {
      throw new Error("I heard nothing. Please talk a little longer.");
    });
    const offline = new OfflineAudioContext(1, Math.max(1, Math.ceil(sound.duration * rate)), rate);
    const source = offline.createBufferSource();
    source.buffer = sound;
    source.connect(offline.destination);
    source.start();
    const wav = encodeWav((await offline.startRendering()).getChannelData(0), rate);
    let binary = "";
    for (let i = 0; i < wav.length; i += 8192) binary += String.fromCharCode(...wav.subarray(i, i + 8192));
    return btoa(binary);
  } finally {
    await context.close(); // Safari allows only a few at the same time
  }
}

interface Recognition {
  lang: string;
  continuous: boolean;
  onresult: ((event: { resultIndex: number; results: ArrayLike<ArrayLike<{ transcript: string }> & { isFinal: boolean }> }) => void) | null;
  onerror: ((event: { error: string }) => void) | null;
  onend: (() => void) | null;
  start: () => void;
  abort: () => void;
}

const recognitionType = () => {
  const names = window as unknown as Record<string, (new () => Recognition) | undefined>;
  return names["SpeechRecognition"] ?? names["webkitSpeechRecognition"];
};

export const canListen = () => recognitionType() !== undefined;

/** Listens all the time and reports every sentence. The browser ends this now and then, so it starts again. */
export function listen(onSentence: (text: string) => void, onRefused: () => void): () => void {
  const Type = recognitionType();
  if (!Type) {
    onRefused();
    return () => undefined;
  }
  const recognition = new Type();
  let active = true;
  let timer: number | undefined;
  recognition.lang = navigator.language;
  recognition.continuous = true;
  recognition.onresult = ({ resultIndex, results }) => {
    for (let i = resultIndex; i < results.length; i++) {
      const result = results[i];
      if (result?.isFinal && result[0]) onSentence(result[0].transcript);
    }
  };
  recognition.onerror = ({ error }) => {
    if (!active || !["not-allowed", "service-not-allowed", "audio-capture"].includes(error)) return; // silence is an error, too
    active = false;
    onRefused();
  };
  const start = () => {
    try {
      recognition.start();
    } catch {
      startLater(); // the browser has not finished the last round yet
    }
  };
  const startLater = () => {
    window.clearTimeout(timer);
    timer = window.setTimeout(start, 500);
  };
  recognition.onend = () => {
    if (active) startLater();
  };
  start();
  const stop = () => {
    active = false;
    window.clearTimeout(timer);
    recognition.abort();
  };
  stopListening = stop;
  return stop;
}

/** Safari only speaks after a tap made it speak. Answers come seconds later, so the first tap on the page says nothing aloud. */
export function unlockSpeech(): () => void {
  const unlock = () => {
    window.speechSynthesis?.speak(new SpeechSynthesisUtterance(""));
    void soundContext().suspend(); // from now on, it can start without a tap
  };
  const options = { capture: true, once: true };
  window.addEventListener("click", unlock, options);
  return () => window.removeEventListener("click", unlock, options);
}

let speaking: SpeechSynthesisUtterance | undefined; // Safari never reports the end of a speech that nobody refers to

/** Reads a text aloud and resolves when it is finished. */
export function speak(text: string, language: string): Promise<void> {
  return new Promise((resolve) => {
    const synthesis = window.speechSynthesis;
    if (!synthesis || text === "") return resolve();
    const speech = new SpeechSynthesisUtterance(text);
    const done = () => {
      window.clearTimeout(timer);
      if (speaking === speech) speaking = undefined;
      resolve();
    };
    const timer = window.setTimeout(done, 2000 + text.length * 100); // some browsers forget to report the end
    speech.lang = language;
    speech.onend = speech.onerror = done;
    speaking = speech;
    if (synthesis.speaking || synthesis.pending) {
      synthesis.cancel();
      window.setTimeout(() => synthesis.speak(speech), 0); // cancel can also stop what starts in the same moment
    } else {
      synthesis.speak(speech);
    }
  });
}
