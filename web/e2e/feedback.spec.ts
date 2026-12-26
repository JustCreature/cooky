import { expect, test } from "@playwright/test";

test("stores feedback that was typed and said", async ({ page }) => {
  const stored: unknown[] = [];
  await page.route("**/api/feedback", async (route) => {
    stored.push(route.request().postDataJSON());
    await route.continue();
  });
  await page.goto("/#macros");
  await page.getByRole("button", { name: "Feedback" }).click();
  const form = page.getByRole("dialog", { name: "Feedback" });
  const text = form.getByLabel("Your feedback");
  const save = form.getByRole("button", { name: "Save feedback" });
  await expect(save).toBeDisabled();
  await text.fill("The numbers are small.");

  // Gemini is busy, but the recording is not lost.
  let refuse = () => {};
  const asked = new Promise<void>((resolve) => (refuse = resolve));
  await page.route("**/api/feedback/transcript", async (route) => {
    await asked;
    await route.fulfill({ status: 503, json: { detail: "Gemini is overloaded" } });
  }, { times: 1 });
  await form.getByRole("button", { name: "Tap and talk" }).click();
  await page.waitForTimeout(2000); // Chrome plays beeps into its pretend microphone, which starts slowly
  await expect(save).toBeDisabled(); // or what is being said would be lost
  await form.getByRole("button", { name: /tap when you are done/ }).click();
  await expect(form.getByRole("button", { name: "Thinking…" })).toBeDisabled();
  await expect(save).toBeDisabled();
  await expect(form.getByRole("button", { name: "Try the recording again" })).toBeHidden(); // it is still being tried
  refuse();
  await expect(page.getByRole("alert")).toHaveText("Gemini is overloaded");
  await expect(save).toBeEnabled();
  await form.getByRole("button", { name: "Try the recording again" }).click();
  await expect(text).toHaveValue("The numbers are small. The colors are hard to read.");
  await expect(form.getByRole("button", { name: "Try the recording again" })).toBeHidden();

  await save.click();
  await expect(page.getByRole("alert")).toHaveText("Stored, thank you");
  await expect(form).toBeHidden();
  expect(stored).toEqual([{ text: "The numbers are small. The colors are hard to read.", page: "#macros" }]);
});

test("keeps the text when it cannot be stored", async ({ page }) => {
  await page.route("**/api/feedback", (route) => route.fulfill({ status: 500, json: { detail: "The disk is full" } }));
  await page.goto("/");
  await page.getByRole("button", { name: "Feedback" }).click();
  const form = page.getByRole("dialog", { name: "Feedback" });
  await form.getByLabel("Your feedback").fill("Too loud");
  await form.getByRole("button", { name: "Save feedback" }).click();
  await expect(page.getByRole("alert")).toHaveText("The disk is full");
  await expect(form.getByLabel("Your feedback")).toHaveValue("Too loud");
});
