import { expect, test, type WebSocketRoute } from "@playwright/test";

import { addRecipe, emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

// The server of these tests has no Gemini that can talk, so without a stand-in every conversation becomes a recording.
test("records a question when Gemini cannot talk", async ({ page }) => {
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

test("talks until somebody stops it", async ({ page }) => {
  let server: WebSocketRoute | undefined;
  let heard = 0;
  let closed = false;
  await page.routeWebSocket("**/api/voice/live", (ws) => {
    server = ws;
    ws.onMessage((sound) => {
      heard += sound.length;
    });
    ws.onClose(() => {
      closed = true;
    });
  });
  const send = (type: string, text?: string) => server?.send(JSON.stringify({ type, text }));
  // Everything that the page plays, in seconds, and how often it was cut off.
  await page.addInitScript(() => {
    const played = { seconds: 0, stopped: 0 };
    Object.assign(window, { played });
    const { start, stop } = AudioBufferSourceNode.prototype;
    AudioBufferSourceNode.prototype.start = function (...args) {
      played.seconds += this.buffer?.duration ?? 0;
      return start.apply(this, args);
    };
    AudioBufferSourceNode.prototype.stop = function (...args) {
      played.stopped++;
      return stop.apply(this, args);
    };
  });
  const played = () => page.evaluate(() => (window as unknown as { played: { seconds: number; stopped: number } }).played);

  await page.goto("/");
  await page.getByRole("button", { name: "Voice control" }).click();
  await page.getByRole("button", { name: "Tap and talk" }).click();
  const conversation = page.getByRole("status", { name: "Conversation" });
  await expect.poll(() => heard).toBeGreaterThan(16_000); // half a second of 16 bit sound at 16 kHz
  send("ready");
  await expect(conversation).toHaveText(/I am listening…/);
  send("heard", "How long ");
  send("heard", "is left?");
  await expect(conversation).toHaveText(/“How long is left\?”…/);
  send("said", "Five minutes.");
  server?.send(Buffer.alloc(3 * 48_000)); // three seconds
  await expect(conversation).toHaveText(/“How long is left\?”Five minutes\./);
  await expect.poll(played).toEqual({ seconds: 3, stopped: 0 });
  send("interrupted"); // because somebody talks
  await expect.poll(played).toEqual({ seconds: 3, stopped: 1 });
  send("heard", "And now?");
  await expect(conversation).toHaveText(/“And now\?”…/);

  await page.getByRole("button", { name: "Hang up" }).click();
  await expect(conversation).toHaveCount(0);
  await expect.poll(() => closed).toBe(true);
  await expect(page.getByRole("button", { name: "Tap and talk" })).toBeVisible();
});

test("the wake word starts a conversation, which ends by itself", async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("wake-word-on", "yes");
    class Recognition {
      onresult?: (event: object) => void;
      start() {
        Object.assign(window, { hear: (transcript: string) => this.onresult?.({ resultIndex: 0, results: [Object.assign([{ transcript }], { isFinal: true })] }) });
      }
      abort() {
        Object.assign(window, { hear: undefined });
      }
    }
    Object.assign(window, { SpeechRecognition: Recognition });
  });
  const listens = () => page.evaluate(() => (window as unknown as { hear?: unknown }).hear !== undefined);
  let said: string | null = null;
  let server: WebSocketRoute | undefined;
  await page.routeWebSocket("**/api/voice/live*", (ws) => {
    server = ws;
    said = new URL(ws.url()).searchParams.get("text");
    ws.send(JSON.stringify({ type: "heard", text: said }));
    ws.send(JSON.stringify({ type: "ready" }));
    ws.send(JSON.stringify({ type: "said", text: "Tschüss!" }));
    ws.send(Buffer.alloc(2 * 48_000));
  });
  await page.goto("/");
  await expect.poll(listens).toBe(true);
  await page.evaluate(() => (window as unknown as { hear: (text: string) => void }).hear("Hey kitchen, what is on today?"));
  const conversation = page.getByRole("status", { name: "Conversation" });
  await expect(conversation).toHaveText(/“what is on today”Tschüss!/);
  expect(said).toBe("what is on today");
  expect(await listens()).toBe(false); // the microphone belongs to the conversation
  server?.send(JSON.stringify({ type: "end" }));
  await page.waitForTimeout(500);
  await expect(conversation).toBeVisible(); // until everything was played
  await expect(conversation).toHaveCount(0);
  await expect.poll(listens).toBe(true);
});

test("the wake word alone opens a recording when Gemini cannot talk", async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("wake-word-on", "yes");
    class Recognition {
      onresult?: (event: object) => void;
      start() {
        Object.assign(window, { hear: (transcript: string) => this.onresult?.({ resultIndex: 0, results: [Object.assign([{ transcript }], { isFinal: true })] }) });
      }
      abort() {}
    }
    Object.assign(window, { SpeechRecognition: Recognition });
  });
  await page.goto("/");
  await page.waitForFunction(() => "hear" in window);
  await page.evaluate(() => (window as unknown as { hear: (text: string) => void }).hear("Hey kitchen"));
  await page.waitForTimeout(2000); // Chrome plays beeps into its pretend microphone, which starts slowly
  await page.getByRole("button", { name: /tap when you are done/ }).click();
  await expect(page.getByRole("status", { name: "Answer" })).toContainText("Add some water.");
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
  expect(await log()).toBe("listen stop record record"); // first for a conversation
  await page.getByRole("button", { name: /tap when you are done/ }).click();
  await expect(page.getByRole("status", { name: "Answer" })).toContainText("Add some water.");
  await expect.poll(log, { timeout: 10_000 }).toBe("listen stop record record listen"); // after the answer was spoken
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
  await expect(page.getByRole("status", { name: "Conversation" })).toHaveText(/Connecting…/);
  await expect.poll(microphone).toBe("live");
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await page.evaluate(() => (window as unknown as { allow: () => void }).allow());
  await expect.poll(microphone).toBe("ended");
});
