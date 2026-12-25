import { afterEach, expect, test, vi } from "vitest";

import { copyText } from "./clipboard";

/** Browsers wait for the promise inside the item and report their own error when it fails. */
class FakeItem {
  constructor(readonly data: Record<string, Promise<Blob>>) {}
}

const write = vi.fn(async ([item]: FakeItem[]) => {
  const blob = await item?.data["text/plain"]?.catch(() => Promise.reject(new Error("not allowed")));
  return blob?.text();
});

afterEach(() => vi.unstubAllGlobals());

test("starts copying before the text is loaded", async () => {
  vi.stubGlobal("ClipboardItem", FakeItem);
  vi.stubGlobal("navigator", { clipboard: { write } });
  let loaded: (text: string) => void = () => {};
  const done = copyText(new Promise((resolve) => (loaded = resolve)));
  expect(write).toHaveBeenCalledOnce();
  loaded("Recipe: Ramen");
  await done;
  await expect(write.mock.results[0]?.value).resolves.toBe("Recipe: Ramen");
});

test("reports why the text could not be loaded", async () => {
  vi.stubGlobal("ClipboardItem", FakeItem);
  vi.stubGlobal("navigator", { clipboard: { write } });
  await expect(copyText(Promise.reject(new Error("offline")))).rejects.toThrow("offline");
});

test("copies in browsers without ClipboardItem", async () => {
  const writeText = vi.fn();
  vi.stubGlobal("ClipboardItem", undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  await copyText(Promise.resolve("Recipe: Ramen"));
  expect(writeText).toHaveBeenCalledWith("Recipe: Ramen");
});
