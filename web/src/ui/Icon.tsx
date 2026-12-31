import Svg, { Path } from "react-native-svg";

const paths = {
  home: "M3 11 12 3l9 8M5 9.5V21h5v-6h4v6h5V9.5",
  cook: "M7 21h10M7 17h10v-4a4 4 0 1 0-1.5-7.7 4 4 0 0 0-7 0A4 4 0 1 0 7 13z",
  fridge: "M6 3h12v18H6zM6 10h12M9 6v1.5M9 13v3",
  macros: "M4 20h16M6 20v-6h3v6M11 20V9h3v11M16 20V5h3v15",
  media: "M9 18V6l11-2v12M9 18a3 3 0 1 1-3-3 3 3 0 0 1 3 3zM20 16a3 3 0 1 1-3-3 3 3 0 0 1 3 3z",
  previous: "M6 5v14M19 5 9 12l10 7z",
  play: "M7 4l13 8-13 8z",
  pause: "M8 5v14M16 5v14",
  next: "M18 5v14M5 5l10 7-10 7z",
  volume: "M4 9v6h4l5 4V5L8 9zM16 9a4 4 0 0 1 0 6M18.5 6.5a8 8 0 0 1 0 11",
  cast: "M4 6h16v10h-4M8 16H4V6M8 20l4-5 4 5z",
  calendar: "M4 6h16v15H4zM4 10.5h16M8 3v5M16 3v5",
  list: "M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01",
  sparkles: "M11 4l1.8 5.2L18 11l-5.2 1.8L11 18l-1.8-5.2L4 11l5.2-1.8zM19 3v4M17 5h4M18.5 17v4M16.5 19h4",
  copy: "M9 9h11v11H9zM5 15H4V4h11v1",
  check: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM8 12l3 3 5-6",
  cart: "M3 4h2.5l2.3 11h10.4L20.5 7H6.2M9 20h.01M17 20h.01",
  scan: "M4 8V4h4M16 4h4v4M20 16v4h-4M8 20H4v-4M8 8v8M11 8v8M13.5 8v8M16 8v8",
  scale: "M5 5h14a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1zM8 11a4 4 0 0 1 8 0zM12 11l1.5-2",
  send: "M21 3 3 10.5l7 3 3 7.5zM21 3 10 13.5",
  feedback: "M4 5h16v11h-9l-4.5 4v-4H4zM12 8v3.5M12 13.5h.01",
  picture: "M4 5h16v14H4zM4 16l4.5-4.5 4 4L15 13l5 5M15.5 9h.01",
  person: "M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0",
  mic: "M9 6a3 3 0 0 1 6 0v5a3 3 0 0 1-6 0zM5 11a7 7 0 0 0 14 0M12 18v3",
  stopwatch: "M12 6a7.5 7.5 0 1 0 0 15 7.5 7.5 0 0 0 0-15zM12 10v4M10 2.5h4M12 2.5V6M18.5 6.5l-1 1",
  hourglass: "M6 3h12M6 21h12M7.5 3v3.5L12 12l4.5-5.5V3M7.5 21v-3.5L12 12l4.5 5.5V21",
  lock: "M6 11h12v9.5H6zM8.5 11V7.5a3.5 3.5 0 0 1 7 0V11M12 14.8v2",
  unlock: "M6 11h12v9.5H6zM8.5 11V7.5a3.5 3.5 0 0 1 6.7-1.4",
  edit: "M4 20l1-4.5L16.5 4 20 7.5 8.5 19zM14 6.5l3.5 3.5",
  undo: "M8 5 4 9l4 4M4 9h10.5a5 5 0 0 1 0 10H10",
  redo: "M16 5l4 4-4 4M20 9H9.5a5 5 0 0 0 0 10H14",
  more: "M5 11.2v1.6M12 11.2v1.6M19 11.2v1.6M4.2 12h1.6M11.2 12h1.6M18.2 12h1.6",
  filter: "M4 5h16l-6.2 7.5v6L10.2 20v-7.5z",
  up: "M6 15l6-6 6 6",
  down: "M6 9l6 6 6-6",
  left: "M15 6l-6 6 6 6",
  right: "M9 6l6 6-6 6",
  star: "M12 3.5l2.6 5.4 5.9.8-4.3 4.1 1 5.9-5.2-2.8-5.2 2.8 1-5.9L3.5 9.7l5.9-.8z",
  split: "M12 21v-7M12 14 6 8V4M12 14l6-6V4M4 6l2-2 2 2M16 6l2-2 2 2",
  remove: "M5 7h14M9.5 7V4h5v3M7 7l1 13h8l1-13M10.5 11v5.5M13.5 11v5.5",
  language: "M5 8l6 6M4 14l6-6 2-3M2 5h12M7 2h1M22 22l-5-10-5 10M14 18h6",
  close: "M6 6l12 12M18 6 6 18",
  stop: "M6 6h12v12H6z",
} as const;

export type IconName = keyof typeof paths;

export function Icon({ name, color, size = 22 }: { name: IconName; color: string; size?: number }) {
  return (
    <Svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden style={{ flexShrink: 0 }}>
      <Path d={paths[name]} stroke={color} strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" />
    </Svg>
  );
}
