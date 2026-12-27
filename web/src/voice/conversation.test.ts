import { expect, test } from "vitest";

import { type Dialogue, follow, silence, type VoiceEvent } from "./conversation";

const after = (...events: [VoiceEvent["type"], string?][]) => {
  const { heard, said } = events.reduce<Dialogue>((now, [type, text]) => follow(now, { type, text }), silence);
  return `${heard} | ${said}`;
};

test("shows the last words of both sides", () => {
  const question: [VoiceEvent["type"], string?][] = [["ready"], ["heard", "Two "], ["heard", "eggs"], ["finished"]];
  expect(after(...question)).toBe("Two eggs | ");
  expect(after(...question, ["said", "One "], ["said", "moment"], ["finished"])).toBe("Two eggs | One moment");
  // The kitchen took a while. The result belongs to the same question.
  expect(after(...question, ["said", "One moment"], ["finished"], ["said", "Logged."])).toBe("Two eggs | Logged.");
  expect(after(...question, ["said", "Logged."], ["interrupted"], ["heard", "And milk"])).toBe("And milk | ");
});
