import { encodeWav } from "./wav";

// Web only: a native build needs the audio modules of Expo here.

const rate = 16_000; // enough for speech, and small

let holds = 0;
const holdListeners = new Set<(held: boolean) => void>();
const changeHolds = (by: number) => {
  holds += by;
  for (const listener of holdListeners) listener(holds > 0);
};

/** Keeps the microphone for one recording until the returned function is called. The assistant hears nothing meanwhile. */
export function holdMicrophone(): () => void {
  changeHolds(1);
  let held = true;
  return () => {
    if (held) changeHolds(-1);
    held = false;
  };
}

export const onMicrophoneHeld = (listener: (held: boolean) => void) => void holdListeners.add(listener);

let context: AudioContext | undefined;

/** Conversations go through one context: Safari allows only a few, and plays nothing before a tap has started it. */
export function soundContext(): AudioContext {
  context ??= new AudioContext();
  return context;
}

/** Starts again with a new context. After a call or a long pause, the old one can say that it runs, and stay silent. */
export function renewSoundContext(): void {
  void context?.close().catch(() => undefined);
  context = undefined;
}

/** One question for the microphone, and how many use what came of it. */
interface Microphone {
  stream: Promise<MediaStream>;
  users: number;
}
let shared: Microphone | undefined;

const askForMicrophone = async () =>
  navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true } });

/**
 * Everything uses the same microphone. iPadOS asks for permission again a minute after nobody uses it any more, so while the assistant is
 * on, nothing else has to ask.
 */
async function openStream(): Promise<{ stream: MediaStream; close: () => void }> {
  const mine = (shared ??= { stream: askForMicrophone(), users: 0 });
  mine.users++;
  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    if (--mine.users > 0) return;
    void mine.stream.then((stream) => stream.getTracks().forEach((track) => track.stop())).catch(() => undefined); // turns off the red light
    if (shared === mine) shared = undefined;
  };
  const stream = await mine.stream.catch(() => undefined);
  if (stream?.active) return { stream, close };
  if (shared === mine) shared = undefined; // the next one asks again
  close();
  if (stream) return openStream(); // iPadOS has taken it away, for example for a call
  throw new Error("The microphone is not available. Allow it in the settings of the browser.");
}

/**
 * Reports everything that the microphone hears until the returned function is called. It does not hear what the app itself says. The
 * system can take it away, and then it has to be opened again.
 */
export async function openMicrophone(sound: AudioContext, onSound: (samples: Float32Array) => void, onLost: () => void): Promise<() => void> {
  const { stream, close } = await openStream();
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
  const track = stream.getAudioTracks()[0];
  track?.addEventListener("ended", onLost);
  return () => {
    track?.removeEventListener("ended", onLost);
    listener.port.onmessage = null;
    source.disconnect();
    listener.disconnect();
    close();
  };
}

/** Records until the returned function is called, which gives a base64 encoded WAV file. */
export async function record(): Promise<() => Promise<string>> {
  const { stream, close } = await openStream();
  const recorder = new MediaRecorder(stream);
  const parts: Blob[] = [];
  recorder.ondataavailable = ({ data }) => parts.push(data);
  const stopped = new Promise((resolve) => (recorder.onstop = resolve));
  recorder.start();
  return async () => {
    if (recorder.state !== "inactive") recorder.stop();
    await stopped;
    close();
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

/** Safari only speaks after a tap made it speak. Answers come seconds later, so the first tap on the page says nothing aloud. */
export function unlockSpeech(): () => void {
  const unlock = () => {
    window.speechSynthesis?.speak(new SpeechSynthesisUtterance(""));
    void soundContext().resume(); // from now on, it can start without a tap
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
