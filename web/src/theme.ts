/** Design tokens from the UI preview. Cards are nearly opaque: blur is too slow on the target iPad. */
export const color = {
  bg: "#11100f",
  bar: "rgba(28, 25, 23, 0.88)",
  card: "rgba(34, 30, 27, 0.88)",
  control: "rgba(255, 255, 255, 0.07)",
  border: "rgba(255, 240, 220, 0.14)",
  text: "#faf6f0",
  muted: "#b6aba0",
  accent: "#f59e0b",
  accentSoft: "rgba(245, 158, 11, 0.16)",
  onAccent: "#14110f",
  green: "#22c55e",
  red: "#ef4444",
} as const;

export const radius = { control: 10, card: 14 } as const;

/** Below this width, labels and secondary controls are hidden. */
export const compactWidth = 780;
/** Below this width, the volume slider is hidden (PRD section 3). */
export const narrowWidth = 720;
/** Below this width, only what matters most fits into the top bar. */
export const phoneWidth = 480;
