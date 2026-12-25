import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { listen, speak } from "./microphone";

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("window", globalThis);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("keeps listening when the browser is not ready to start again", () => {
  const start = vi.fn();
  const abort = vi.fn();
  let recognition: { onend?: () => void } = {};
  vi.stubGlobal(
    "SpeechRecognition",
    class {
      start = start;
      abort = abort;
      onend?: () => void;
      constructor() {
        recognition = this;
      }
    },
  );
  const stop = listen(vi.fn(), vi.fn());
  start.mockImplementationOnce(() => {
    throw new Error("InvalidStateError");
  });
  recognition.onend?.();
  vi.advanceTimersByTime(500);
  expect(start).toHaveBeenCalledTimes(2); // this one failed
  vi.advanceTimersByTime(500);
  expect(start).toHaveBeenCalledTimes(3);
  stop();
  recognition.onend?.();
  vi.advanceTimersByTime(5000);
  expect(start).toHaveBeenCalledTimes(3);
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
