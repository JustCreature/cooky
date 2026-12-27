import type { Schemas } from "../api/client";
import { openMicrophone, soundContext } from "./microphone";
import { Downsampler } from "./pcm";

export type VoiceEvent = Schemas["VoiceEvent"];

const heardRate = 16_000;
const spokenRate = 24_000;
const patience = 8000; // milliseconds until the connection has to be there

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

/**
 * Talks with Gemini until nobody says anything. The microphone is on all the time, so people can interrupt the answer. The last event is
 * "end", "answered" or "unavailable", or there is an error. The returned function hangs up, and nothing happens after that.
 */
export function converse(first: string, onEvent: (event: VoiceEvent) => void, onError: (error: unknown) => void): () => void {
  const context = soundContext();
  const speaker = new Speaker(context);
  const sampler = new Downsampler(context.sampleRate, heardRate);
  let early: ArrayBuffer[] = []; // what people said before the connection was there
  let socket: WebSocket | undefined;
  let closeMicrophone: (() => void) | undefined;
  let timer: number | undefined;
  let over = false;

  const hangUp = () => {
    over = true;
    window.clearTimeout(timer);
    closeMicrophone?.();
    socket?.close();
    void context.suspend(); // an idle one still costs power
  };
  const finish = (event: VoiceEvent) => {
    if (over) return;
    closeMicrophone?.();
    window.clearTimeout(timer);
    timer = window.setTimeout(() => {
      hangUp();
      onEvent(event);
    }, speaker.left());
  };
  const hear = (samples: Float32Array) => {
    const sound = sampler.feed(samples).buffer;
    if (socket?.readyState === WebSocket.OPEN) socket.send(sound);
    else early.push(sound);
  };
  const connect = () => {
    const address = new URL("/api/voice/live", window.location.href.replace(/^http/, "ws"));
    if (first !== "") address.searchParams.set("text", first);
    socket = new WebSocket(address);
    socket.binaryType = "arraybuffer";
    socket.onopen = () => {
      for (const sound of early) socket?.send(sound);
      early = [];
    };
    timer = window.setTimeout(() => finish({ type: "unavailable" }), patience);
    let last: VoiceEvent = { type: "unavailable" };
    socket.onmessage = ({ data }: MessageEvent<ArrayBuffer | string>) => {
      if (over) return;
      if (typeof data !== "string") return speaker.play(data);
      last = JSON.parse(data) as VoiceEvent;
      if (last.type === "interrupted") speaker.silence();
      if (["end", "answered", "unavailable"].includes(last.type)) return finish(last);
      window.clearTimeout(timer);
      onEvent(last);
    };
    // Without a last event, the connection has broken: before the conversation, somebody can still record a sentence.
    socket.onclose = () => {
      if (!["end", "answered"].includes(last.type)) finish({ type: last.type === "unavailable" ? "unavailable" : "end" });
    };
  };
  openMicrophone(context, hear)
    .then((close) => {
      closeMicrophone = close;
      if (over) return close(); // somebody hung up while the browser asked for permission
      connect();
    })
    .catch((error: unknown) => {
      if (over) return;
      hangUp();
      onError(error);
    });
  return () => {
    speaker.silence();
    hangUp();
  };
}

export interface Dialogue {
  ready: boolean;
  heard: string;
  said: string;
  /** The answer is complete, so the next words belong to another one. */
  complete: boolean;
}

export const silence: Dialogue = { ready: false, heard: "", said: "", complete: false };

/** What the screen shows after an event: the last words of both sides. */
export function follow(now: Dialogue, { type, text = "" }: VoiceEvent): Dialogue {
  switch (type) {
    case "ready":
      return { ...now, ready: true };
    case "heard":
      return now.said === "" ? { ...now, heard: now.heard + text } : { ...now, heard: text, said: "", complete: false };
    case "said":
      return { ...now, said: now.complete ? text : now.said + text, complete: false };
    case "interrupted":
    case "finished":
      return { ...now, complete: now.said !== "" };
    default:
      return now;
  }
}
