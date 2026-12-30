import { expect, test } from "@playwright/test";

test("stores feedback that was typed and said", async ({ page }) => {
  const stored: unknown[] = [];
  const pages: (string | undefined)[] = []; // for the journal of the server
  await page.route("**/api/feedback", async (route) => {
    if (route.request().method() === "POST") {
      stored.push(route.request().postDataJSON());
      pages.push(route.request().headers()["x-page"]);
    }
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
  expect(pages).toEqual(["#macros"]);
});

test("shows what has become of feedback", async ({ page, request }) => {
  const text = "The oven symbol looks like a washing machine";
  await request.post("/api/feedback", { data: { text, page: "#cook" } });
  await page.goto("/");
  await page.getByRole("button", { name: "Feedback" }).click();
  const item = page.getByRole("dialog", { name: "Feedback" }).getByRole("group", { name: text });
  page.once("dialog", (question) => void question.dismiss());
  await item.getByRole("button", { name: "Done" }).click();
  await expect(item.getByRole("button", { name: "Reopen" })).toHaveCount(0); // changed their mind
  page.once("dialog", (question) => void question.accept("https://github.com/JustCreature/cooky/pull/36"));
  await item.getByRole("button", { name: "Done" }).click();
  await expect(item).toContainText("done");
  await expect(item.getByRole("button", { name: "Open the pull request" })).toHaveText("#36");
  await item.getByRole("button", { name: "Reopen" }).click();
  await expect(item).not.toContainText("done");
  await expect(item.getByRole("button", { name: "Open the pull request" })).toHaveCount(0);
});

test("keeps what was done last in sight, however old it is", async ({ page, request }) => {
  await request.post("/api/feedback", { data: { text: "The oldest wish" } });
  for (let n = 1; n <= 10; n++) {
    await request.post("/api/feedback", { data: { text: `Newer wish ${n}` } });
  }
  const all: { id: number; text: string }[] = await (await request.get("/api/feedback")).json();
  for (const { id } of all.filter(({ text }) => text.startsWith("Newer wish"))) {
    await request.patch(`/api/feedback/${id}`, { data: { addressed: true } });
  }
  await page.goto("/");
  await page.getByRole("button", { name: "Feedback" }).click();
  const sheet = page.getByRole("dialog", { name: "Feedback" });
  page.once("dialog", (question) => void question.accept(""));
  await sheet.getByRole("group", { name: "The oldest wish" }).getByRole("button", { name: "Done" }).click();
  await sheet.getByRole("group", { name: "The oldest wish" }).getByRole("button", { name: "Reopen" }).click();
  await expect(sheet.getByRole("group", { name: "The oldest wish" }).getByRole("button", { name: "Done" })).toBeVisible();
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
