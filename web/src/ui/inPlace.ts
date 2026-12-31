const isTyping = () => document.activeElement?.matches("input, textarea") ?? false;

/**
 * The keyboard of an iPad pushes the whole page up, and Safari often leaves it there when the keyboard is gone. Then the top bar is
 * out of sight, and taps land about a centimetre below the finger. Nothing in this app scrolls the page itself, so it always belongs at the top.
 */
export function keepPageInPlace() {
  const back = () => {
    const moved = window.scrollY !== 0 || (window.visualViewport?.offsetTop ?? 0) !== 0;
    if (moved && !isTyping()) window.scrollTo(0, 0);
  };
  const soon = () => {
    for (const wait of [0, 100, 400]) setTimeout(back, wait); // the keyboard takes a moment to leave
  };
  document.addEventListener("focusout", soon);
  window.visualViewport?.addEventListener("resize", soon); // a field that disappears with its dialog does not report that it lost the focus
  document.addEventListener("touchstart", back, { passive: true }); // in case that Safari has reported nothing
}
