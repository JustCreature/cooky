import type { Schemas } from "../api/client";

export type Origin = Pick<Schemas["MacroEntry"], "source" | "confidence">;

const names: Record<Origin["source"], string> = {
  manual: "Typed in",
  shopping: "No nutrition yet",
  off: "Open Food Facts",
  label: "Read from the label",
  estimate: "Estimated by Gemini",
  mixed: "Several sources",
};

/** Where calories come from and how reliable they are, for example "Open Food Facts · 95% sure". */
export function describeOrigin({ source, confidence }: Origin): string {
  if (source === "shopping") return names.shopping;
  return `${names[source]} · ${confidence === undefined ? "not rated" : `${confidence}% sure`}`;
}

/** The origin of a sum. The same rule as Blend on the server: parts count by their calories, or all the same when none has any. */
export function blend(parts: (Origin & { kcal: number })[]): Origin | undefined {
  const heavy = parts.filter(({ kcal }) => kcal > 0);
  const counting = heavy.length > 0 ? heavy : parts.map((part) => ({ ...part, kcal: 1 }));
  const [first] = counting;
  if (!first) return undefined;
  const source = counting.every((part) => part.source === first.source) ? first.source : "mixed";
  let weight = 0;
  let sure = 0;
  for (const part of counting) {
    if (part.confidence === undefined) return { source };
    weight += part.kcal;
    sure += part.kcal * part.confidence;
  }
  return { source, confidence: Math.round(sure / weight) };
}
