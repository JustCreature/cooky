/** Reads a typed amount. Accepts the German decimal comma; returns undefined when it is not a number. */
export function parseAmount(text: string): number | undefined {
  const value = Number(text.trim().replace(",", "."));
  return text.trim() === "" || !Number.isFinite(value) || value < 0 ? undefined : value;
}
