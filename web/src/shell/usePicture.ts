import { useEffect, useState } from "react";

import { useCooking, useImprovised } from "../cooking/CookingContext";
import type { Route } from "./tabs";

const minute = 60_000;
const touches = ["pointerdown", "touchmove", "wheel", "keydown", "input"] as const;

/** Whether something is going on that the picture must not cover, although nobody touches the screen. */
function occupied(): boolean {
  if (document.querySelector("[role=dialog], [aria-label=Conversation], iframe")) return true; // a YouTube video does not say whether it plays
  if (Array.from(document.querySelectorAll("video")).some((video) => !video.paused)) return true;
  const field = document.activeElement;
  return (field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement) && field.value !== "";
}

interface Picture {
  shown: boolean;
  show: () => void;
  hide: () => void;
}

/**
 * The picture of the day without the app in front of it. It comes when nobody has touched the screen for some minutes, and
 * leaves when the route changes. While a dish is on the stove, it stays away from everything but the home screen.
 */
export function usePicture({ tab, id }: Route): Picture {
  const { session } = useCooking();
  const improvised = useImprovised();
  const place = `${tab}/${id}`;
  const [shownAt, setShownAt] = useState<string>();
  const shown = shownAt === place;
  const wait = tab === "home" ? 3 * minute : 15 * minute;
  const waiting = !shown && (tab === "home" || (session ?? improvised) === undefined);
  useEffect(() => {
    if (!waiting) return;
    let last = Date.now();
    const touched = () => {
      last = Date.now();
    };
    const timer = setInterval(() => {
      if (Date.now() - last >= wait && !occupied()) setShownAt(place);
    }, 5000);
    for (const type of touches) window.addEventListener(type, touched, { capture: true, passive: true });
    document.addEventListener("visibilitychange", touched); // whoever wakes up the iPad wants to see the app
    return () => {
      clearInterval(timer);
      for (const type of touches) window.removeEventListener(type, touched, { capture: true });
      document.removeEventListener("visibilitychange", touched);
    };
  }, [waiting, wait, place]);
  return { shown, show: () => setShownAt(place), hide: () => setShownAt(undefined) };
}
