/**
 * Copies text that is still loading. Safari only allows copying during a tap, so the
 * clipboard gets the promise right away. Call this before the first await of a tap handler.
 */
export async function copyText(text: Promise<string>): Promise<void> {
  if (typeof ClipboardItem === "undefined") {
    await navigator.clipboard.writeText(await text);
    return;
  }
  const blob = text.then((value) => new Blob([value], { type: "text/plain" }));
  // Waiting for the text as well reports the real reason when loading fails.
  await Promise.all([text, navigator.clipboard.write([new ClipboardItem({ "text/plain": blob })])]);
}
