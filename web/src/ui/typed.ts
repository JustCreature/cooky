/** Empties a field after its text was saved, but keeps what somebody has typed there in the meantime: `setText(emptied(text))`. */
export const emptied = (saved: string) => (now: string) => (now === saved ? "" : now);
