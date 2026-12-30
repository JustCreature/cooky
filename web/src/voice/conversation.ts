import type { Schemas } from "../api/client";
import { place } from "../shell/tabs";
import { soundContext } from "./microphone";

export type VoiceEvent = Schemas["VoiceEvent"];

const spokenRate = 24_000;
const patience = 8000; // milliseconds until the connection has to be there
const often = 1000; // milliseconds between two messages that somebody is talking

/** Plays pieces of sound without gaps. */
class Speaker {
  private readonly playing = new Set<AudioBufferSourceNode>();
  private end = 0; // when everything has been played, in the time of the context
  private readonly context: AudioContext;

  constructor(context: AudioContext) {
    this.context = context;
  }

  play(data: ArrayBuffer) {
    const samples = new Int16Array(data, 0, Math.floor(data.byteLength / 2));
    if (samples.length < 4) return; // an answer can start with an empty piece
    const buffer = this.context.createBuffer(1, samples.length, spokenRate);
    const channel = buffer.getChannelData(0);
    samples.forEach((sample, i) => (channel[i] = sample / 0x8000));
    const source = this.context.createBufferSource();
    source.buffer = buffer;
    source.connect(this.context.destination);
    source.onended = () => this.playing.delete(source);
    this.end = Math.max(this.end, this.context.currentTime + 0.05);
    source.start(this.end);
    this.end += buffer.duration;
    this.playing.add(source);
  }

  silence() {
    for (const source of this.playing) source.stop();
    this.playing.clear();
    this.end = 0;
  }

  /** Milliseconds until everything has been played. */
  left = () => Math.max(0, this.end - this.context.currentTime) * 1000;
}

export interface Conversation {
  /** Sound from the microphone, 16 bit at 16 kHz. It must also get the silence. */
  hear: (sound: Int16Array<ArrayBuffer>) => void;
  /** Somebody is talking, so the conversation must not end now. */
  goOn: () => void;
  hangUp: () => void;
}

/**
 * Talks with Gemini until nobody says anything. People can interrupt the answer. With always, nobody has asked for the conversation, and
 * Gemini only reacts when it is meant. The last event is "end" or "unavailable". After hanging up, nothing happens any more.
 */
export function converse(always: boolean, onEvent: (event: VoiceEvent) => void): Conversation {
  const speaker = new Speaker(soundContext());
  let early: Int16Array<ArrayBuffer>[] = []; // what people said before the connection was there
  let over = false;
  let told = 0;
  const address = new URL("/api/voice/live", window.location.href.replace(/^http/, "ws"));
  if (always) address.searchParams.set("always", "true");
  if (place()) address.searchParams.set("page", place());
  const socket = new WebSocket(address);
  socket.binaryType = "arraybuffer";

  const hangUp = () => {
    over = true;
    window.clearTimeout(timer);
    speaker.silence();
    socket.close();
  };
  const finish = (event: VoiceEvent) => {
    if (over) return;
    window.clearTimeout(timer);
    timer = window.setTimeout(() => {
      hangUp();
      onEvent(event);
    }, speaker.left());
  };
  let timer = window.setTimeout(() => finish({ type: "unavailable" }), patience);
  let last: VoiceEvent = { type: "unavailable" };
  socket.onopen = () => {
    for (const sound of early) socket.send(sound);
    early = [];
  };
  socket.onmessage = ({ data }: MessageEvent<ArrayBuffer | string>) => {
    if (over) return;
    if (typeof data !== "string") return speaker.play(data);
    last = JSON.parse(data) as VoiceEvent;
    if (last.type === "interrupted") speaker.silence();
    if (["end", "unavailable"].includes(last.type)) return finish(last);
    window.clearTimeout(timer);
    onEvent(last);
  };
  // Without a last event, the connection has broken: before the conversation, somebody can still record a sentence.
  socket.onclose = () => {
    if (last.type !== "end") finish({ type: last.type === "unavailable" ? "unavailable" : "end" });
  };
  return {
    hear: (sound) => {
      if (socket.readyState === WebSocket.OPEN) socket.send(sound);
      else if (socket.readyState === WebSocket.CONNECTING) early.push(sound);
    },
    goOn: () => {
      if (socket.readyState !== WebSocket.OPEN || Date.now() - told < often) return;
      told = Date.now();
      socket.send("talking");
    },
    hangUp,
  };
}

export interface Dialogue {
  ready: boolean;
  heard: string;
  said: string;
  /** Nobody has said anything after the end of a question or an answer, so the next words belong to another one. */
  complete: boolean;
}

export const silence: Dialogue = { ready: false, heard: "", said: "", complete: false };

/** What the screen shows after an event: the last words of both sides. */
export function follow(now: Dialogue, { type, text = "" }: VoiceEvent): Dialogue {
  switch (type) {
    case "ready":
      return { ...now, ready: true };
    case "heard":
      return now.said === "" ? { ...now, heard: now.heard + text } : { ...now, heard: text.trimStart(), said: "", complete: false };
    case "said":
      return { ...now, said: now.complete ? text : now.said + text, complete: false };
    case "interrupted":
    case "finished":
      return { ...now, complete: now.said !== "" };
    default:
      return now;
  }
}
