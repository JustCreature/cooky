import { expect, test } from "vitest";

import { blend, describeOrigin } from "./origin";

test("blends sources by calories", () => {
  const estimate = { kcal: 200, source: "estimate" as const, confidence: 70 };
  const typed = { kcal: 100, source: "manual" as const, confidence: 100 };
  const salt = { kcal: 0, source: "off" as const, confidence: 10 };
  expect(blend([estimate, typed, salt])).toEqual({ source: "mixed", confidence: 80 });
  expect(blend([typed, salt])).toEqual({ source: "manual", confidence: 100 });
  expect(blend([typed, { kcal: 1, source: "manual" }])).toEqual({ source: "manual" }); // unknown for one part
  expect(blend([salt])).toEqual({ source: "off", confidence: 10 });
  expect(blend([salt, { kcal: 0, source: "manual", confidence: 100 }])).toEqual({ source: "mixed", confidence: 55 }); // the order does not matter
  expect(blend([])).toBeUndefined();
});

test("describes an origin", () => {
  expect(describeOrigin({ source: "off", confidence: 95 })).toBe("Open Food Facts · 95% sure");
  expect(describeOrigin({ source: "estimate", confidence: 0 })).toBe("Estimated by Gemini · 0% sure");
  expect(describeOrigin({ source: "mixed" })).toBe("Several sources · not rated");
  expect(describeOrigin({ source: "shopping" })).toBe("No nutrition yet");
});
