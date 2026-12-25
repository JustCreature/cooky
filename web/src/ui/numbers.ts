/** Reads a typed amount. Accepts the German decimal comma; returns undefined when it is not a number. */
export function parseAmount(text: string): number | undefined {
  const value = Number(text.trim().replace(",", "."));
  return text.trim() === "" || !Number.isFinite(value) || value < 0 ? undefined : value;
}

/** Reads a form field. An empty one is undefined; anything else that is not a number throws a message for showError. */
export function readAmount(text: string, label: string): number | undefined {
  const value = parseAmount(text);
  if (value === undefined && text.trim() !== "") throw new Error(`${label}: “${text.trim()}” is not a number`);
  return value;
}
