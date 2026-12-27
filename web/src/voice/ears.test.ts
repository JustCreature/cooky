import { expect, test } from "vitest";

import { Ears } from "./ears";

const piece = 640; // 40 ms

/** Pieces of noise with a loudness from 0 to 1, the same in every run. */
function noise(seconds: number, level: number) {
  let seed = 7;
  return Array.from({ length: Math.round((seconds * 16_000) / piece) }, () =>
    Int16Array.from({ length: piece }, () => {
      seed = (seed * 16_807) % 2_147_483_647;
      return ((seed / 2_147_483_647) * 2 - 1) * Math.sqrt(3) * level * 0x7fff;
    }),
  );
}

/** What happens while somebody hears this: "talks" and "stops" with the second. */
function listen(...sounds: Int16Array<ArrayBuffer>[][]) {
  const ears = new Ears();
  const events: string[] = [];
  let before = false;
  sounds.flat().forEach((sound, i) => {
    ears.hear(sound);
    if (ears.talking !== before) events.push(`${ears.talking ? "talks" : "stops"} ${(((i + 1) * piece) / 16_000).toFixed(0)}`);
    before = ears.talking;
  });
  return { events: events.join(", "), kept: ears.recent().length * piece };
}

test("notices when somebody talks and stops", () => {
  expect(listen(noise(5, 0.003), noise(2, 0.05), noise(3, 0.003)).events).toBe("talks 5, stops 8");
  // A pot begins to boil after 20 seconds, and somebody talks beside it.
  expect(listen(noise(20, 0.003), noise(20, 0.04), noise(2, 0.15), noise(8, 0.04)).events).toBe("talks 20, stops 25, talks 40, stops 43");
  expect(listen(noise(5, 0.003), noise(0.08, 0.5), noise(3, 0.003)).events).toBe(""); // something fell down
  expect(listen(noise(60, 0.003)).events).toBe("");
});

test("keeps the sentence from its beginning, and little else", () => {
  expect(listen(noise(20, 0.003)).kept).toBeLessThanOrEqual(1.3 * 16_000);
  const { kept } = listen(noise(20, 0.003), noise(4, 0.05));
  expect(kept).toBeGreaterThan(4.5 * 16_000);
  expect(kept).toBeLessThan(5.5 * 16_000);
  expect(listen(noise(2, 0.003), noise(40, 0.05)).kept).toBeLessThanOrEqual(10.1 * 16_000);
});
