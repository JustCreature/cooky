import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { openMicrophone, speak } from "./microphone";

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("window", globalThis);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("replaces what is being read, but not in the same moment", async () => {
  class Utterance {
    onend?: () => void;
    constructor(public text: string) {}
  }
  const spoken: Utterance[] = [];
  const synthesis = { speaking: false, pending: false, cancel: vi.fn(), speak: (speech: Utterance) => spoken.push(speech) };
  vi.stubGlobal("speechSynthesis", synthesis);
  vi.stubGlobal("SpeechSynthesisUtterance", Utterance);

  const first = speak("Step 1", "en");
  expect(spoken.map(({ text }) => text)).toEqual(["Step 1"]);
  expect(synthesis.cancel).not.toHaveBeenCalled();
  synthesis.speaking = true;
  const second = speak("Step 2", "en");
  expect(synthesis.cancel).toHaveBeenCalledOnce();
  expect(spoken).toHaveLength(1);
  vi.advanceTimersByTime(0);
  expect(spoken.map(({ text }) => text)).toEqual(["Step 1", "Step 2"]);

  spoken[0]?.onend?.();
  await first;
  spoken[1]?.onend?.();
  await second;
  expect(vi.getTimerCount()).toBe(0); // the fallback for browsers that do not report the end
});

test("whoever closes a microphone late or twice does not end the one of the others", async () => {
  const streams: { active: boolean; stop: () => void }[] = [];
  const getUserMedia = vi.fn(() => {
    const stream = { active: true, stop: vi.fn() };
    streams.push(stream);
    const track = { stop: stream.stop, addEventListener: vi.fn(), removeEventListener: vi.fn() };
    return Promise.resolve(Object.assign(stream, { getTracks: () => [track], getAudioTracks: () => [track] }));
  });
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } });
  const node = { port: {}, connect: () => node, disconnect: vi.fn() };
  vi.stubGlobal("AudioWorkletNode", function () {
    return node;
  });
  const sound = { audioWorklet: { addModule: () => Promise.resolve() }, createMediaStreamSource: () => node } as unknown as AudioContext;
  const listen = () => openMicrophone(sound, vi.fn(), vi.fn());

  const closeOld = await listen();
  streams[0]!.active = false; // the system has taken it away
  const closeAssistant = await listen();
  const closeRecording = await listen();
  expect(getUserMedia).toHaveBeenCalledTimes(2);
  closeOld();
  closeRecording();
  closeRecording();
  await vi.advanceTimersByTimeAsync(0);
  expect(streams[1]!.stop).not.toHaveBeenCalled();
  closeAssistant();
  await vi.advanceTimersByTimeAsync(0);
  expect(streams[1]!.stop).toHaveBeenCalledOnce();

  getUserMedia.mockRejectedValueOnce(new Error("denied"));
  await expect(listen()).rejects.toThrow("The microphone is not available");
  (await listen())(); // somebody has allowed it
  expect(getUserMedia).toHaveBeenCalledTimes(4);
});
