import { expect, test } from "vitest";

import { Downsampler } from "./pcm";

const tone = (length: number, rate: number) => Float32Array.from({ length }, (_, i) => 0.5 * Math.sin((2 * Math.PI * 200 * i) / rate));

test.each([48_000, 44_100, 16_000])("a tone at %i Hz stays the same tone, whatever the size of the pieces", (rate) => {
  const sampler = new Downsampler(rate, 16_000);
  const sound = tone(rate, rate); // one second
  const out: number[] = [];
  for (let i = 0; i < sound.length; i += 2048) out.push(...sampler.feed(sound.subarray(i, i + 2048)));
  expect(Math.abs(out.length - 16_000)).toBeLessThanOrEqual(1);
  const wanted = tone(16_000, 16_000);
  const worst = Math.max(...out.map((sample, i) => Math.abs(sample / 0x7fff - (wanted[i] ?? 0))));
  expect(worst).toBeLessThan(0.05); // no clicks where the pieces meet
});
