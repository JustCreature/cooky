import { expect, test } from "vitest";

import { WakeWord } from "./wakeWord";

test("only listens after the wake word", () => {
  const wake = new WakeWord("Hey Kitchen");
  expect(wake.hear("Shall we stop the timer?", 0)).toBeUndefined();
  expect(wake.hear("Hey, kitchen: stop the timer!", 0)).toBe("stop the timer");
  expect(wake.hear("they kitchens stop", 0)).toBeUndefined();
  expect(wake.hear("hey kitchen no wait hey kitchen nächster Schritt", 0)).toBe("nächster schritt");
});

test("waits a moment for the command", () => {
  const wake = new WakeWord("hey kitchen");
  expect(wake.hear("hey kitchen", 1000)).toBe("");
  expect(wake.hear("how long is left", 5000)).toBe("how long is left");
  expect(wake.hear("and now something else", 6000)).toBeUndefined();
  expect(wake.hear("hey kitchen", 10_000)).toBe("");
  expect(wake.hear("too late", 20_000)).toBeUndefined();
});

test("never reacts without a wake word", () => {
  expect(new WakeWord(" ! ").hear("stop", 0)).toBeUndefined();
});
