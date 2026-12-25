import { expect, test } from "@playwright/test";

import { addRecipe, emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

test("records a question and shows the answer", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Voice control" }).click();
  await page.getByRole("button", { name: "Tap and talk" }).click();
  await page.waitForTimeout(2000); // Chrome plays beeps into its pretend microphone, which starts slowly
  await page.getByRole("button", { name: /tap when you are done/ }).click();
  const answer = page.getByRole("status", { name: "Answer" });
  await expect(answer).toContainText("“It is too salty”");
  await expect(answer).toContainText("Add some water.");
});

test("obeys after the wake word only", async ({ page, request }) => {
  // Speech recognition needs the internet, so the test says the sentences itself.
  await page.addInitScript(() => {
    class Recognition {
      onresult?: (event: object) => void;
      start() {
        Object.assign(window, { hear: (transcript: string) => this.onresult?.({ resultIndex: 0, results: [Object.assign([{ transcript }], { isFinal: true })] }) });
      }
      abort() {}
    }
    Object.assign(window, { SpeechRecognition: Recognition });
  });
  const hear = (sentence: string) => page.evaluate((text) => (window as unknown as { hear: (text: string) => void }).hear(text), sentence);
  const id = await addRecipe(request, "Miso Ramen");
  await request.post("/api/cooking/start", { data: { recipe_id: id } });

  await page.goto(`/#cook/${id}`);
  await page.getByRole("button", { name: "Voice control" }).click();
  await page.getByLabel("Wake word").fill("Computer");
  await page.getByLabel("Wake word").press("Enter");
  await page.getByRole("button", { name: "Always listen" }).click();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  const step = page.getByRole("group", { name: "Step 1" });
  const finished = step.getByRole("button", { name: "Restart this step" });
  await hear("next step");
  await page.waitForTimeout(300); // nothing may happen
  await expect(finished).toHaveCount(0);
  await hear("Computer, next step!");
  await expect(finished).toBeVisible();
});

test("does not listen for the wake word during tap to talk", async ({ page }) => {
  await page.addInitScript(() => {
    const log: string[] = [];
    class Recognition {
      start() {
        log.push("listen");
      }
      abort() {
        if (log.at(-1) === "listen") log.push("stop");
      }
    }
    Object.assign(window, { SpeechRecognition: Recognition, log });
    const open = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
    navigator.mediaDevices.getUserMedia = (wanted) => {
      log.push("record");
      return open(wanted);
    };
  });
  const log = () => page.evaluate(() => (window as unknown as { log: string[] }).log.join(" "));
  await page.goto("/");
  await page.getByRole("button", { name: "Voice control" }).click();
  await page.getByRole("button", { name: "Always listen" }).click();
  await expect.poll(log).toBe("listen");
  await page.getByRole("button", { name: "Tap and talk" }).click();
  await page.waitForTimeout(2000); // Chrome plays beeps into its pretend microphone, which starts slowly
  expect(await log()).toBe("listen stop record");
  await page.getByRole("button", { name: /tap when you are done/ }).click();
  await expect(page.getByRole("status", { name: "Answer" })).toContainText("Add some water.");
  await expect.poll(log, { timeout: 10_000 }).toBe("listen stop record listen"); // after the answer was spoken
});

test("turns off a microphone that is allowed after the dialog was closed", async ({ page }) => {
  await page.addInitScript(() => {
    const open = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
    navigator.mediaDevices.getUserMedia = async (wanted) => {
      const stream = await open(wanted);
      await new Promise((resolve) => Object.assign(window, { allow: resolve, stream })); // someone thinks about the question
      return stream;
    };
  });
  const microphone = () => page.evaluate(() => (window as unknown as { stream?: MediaStream }).stream?.getTracks()[0]?.readyState);
  await page.goto("/");
  await page.getByRole("button", { name: "Voice control" }).click();
  await page.getByRole("button", { name: "Tap and talk" }).click();
  await expect(page.getByRole("button", { name: "Starting…" })).toBeDisabled();
  await expect.poll(microphone).toBe("live");
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await page.evaluate(() => (window as unknown as { allow: () => void }).allow());
  await expect.poll(microphone).toBe("ended");
});
