import { useState } from "react";

/** Reports whether a form says something else than in the beginning. Whoever changes something and then takes it back has changed nothing. */
export function useChanged(form: unknown): boolean {
  const now = JSON.stringify(form);
  const [start] = useState(now);
  return now !== start;
}
