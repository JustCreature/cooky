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

const whole = /^(\d+|[1-9]\d{0,2}([.,\s])\d{3}(\2\d{3})*)$/;

/** Reads a whole number that may have thousands separators: "2,000", "2.000" and "2 000" are all two thousand. */
export function parseWhole(text: string): number | undefined {
  const typed = text.trim();
  return whole.test(typed) ? Number(typed.replace(/\D/g, "")) : undefined;
}
