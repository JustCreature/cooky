import { expect, type Page, test, type WebSocketRoute } from "@playwright/test";


interface Tested {
  asked: number; // how often the browser has asked for the microphone
  stream?: MediaStream;
  talk: (on: boolean) => void;
  played: { seconds: number; stopped: number };
}

/** A microphone in which somebody talks only when the test says so, and a count of everything that the page plays. The first ones can be broken: they are open, and give nothing. */
async function pretend(page: Page, broken = 0) {
  await page.addInitScript((broken) => {
    const tested: Tested = { asked: 0, talk: () => undefined, played: { seconds: 0, stopped: 0 } };
    Object.assign(window, { tested });
    navigator.mediaDevices.getUserMedia = () => {
      tested.asked++;
      const context = new AudioContext();
      const [voice, loud, microphone] = [context.createOscillator(), context.createGain(), context.createMediaStreamDestination()];
      const room = tested.asked > broken ? 0.00001 : 0; // a quiet room is never completely silent
      loud.gain.value = room;
      voice.connect(loud).connect(microphone);
      voice.start();
      tested.talk = (on) => {
        void context.resume(); // after a reload, Chrome does not start it without a click
        loud.gain.value = on && room ? 0.3 : room;
      };
      tested.stream = microphone.stream;
      return Promise.resolve(microphone.stream);
    };
    const { start, stop } = AudioBufferSourceNode.prototype;
    AudioBufferSourceNode.prototype.start = function (...args) {
      tested.played.seconds += this.buffer?.duration ?? 0;
      return start.apply(this, args);
    };
    AudioBufferSourceNode.prototype.stop = function (...args) {
      tested.played.stopped++;
      return stop.apply(this, args);
    };
  }, broken);
  const tested = <T,>(what: (tested: Tested) => T) => page.evaluate(`(${what.toString()})(window.tested)`) as Promise<T>;
  return {
    talk: (on: boolean) => (on ? tested((t) => t.talk(true)) : tested((t) => t.talk(false))),
    asked: () => tested((t) => t.asked),
    played: () => tested((t) => t.played),
    microphone: () => tested((t) => t.stream?.getTracks()[0]?.readyState),
  };
}

/** Our server, as far as conversations go. */
async function answering(page: Page) {
  const server = { calls: [] as string[], heard: 0, told: 0, open: 0, send: (_type: string, _text?: string) => {}, play: (_seconds: number) => {} };
  await page.routeWebSocket("**/api/voice/live*", (ws: WebSocketRoute) => {
    server.calls.push(new URL(ws.url()).search);
    server.open++;
    server.heard = 0;
    server.send = (type, text) => ws.send(JSON.stringify({ type, text }));
    server.play = (seconds) => ws.send(Buffer.alloc(seconds * 48_000));
    ws.onMessage((sound) => void (typeof sound === "string" ? server.told++ : (server.heard += sound.length / 32_000))); // seconds
    ws.onClose(() => void server.open--);
  });
  return server;
}

test("the assistant talks and listens on all tabs until somebody turns it off", async ({ page }) => {
  const { talk, asked, played, microphone } = await pretend(page);
  const server = await answering(page);
  await page.goto("/");
  const assistant = page.getByRole("switch", { name: "Assistant" });
  const conversation = page.getByRole("status", { name: "Conversation" });
  await expect(assistant).toHaveText(/Tap to talk/);
  await assistant.click();
  await expect(conversation).toHaveText(/Connecting…/);
  await expect.poll(() => server.heard).toBeGreaterThan(0.5); // also the silence
  server.send("ready");
  await expect(conversation).toHaveText(/I am listening…/);

  await page.getByRole("tab", { name: "Fridge" }).click(); // the app works as usual
  await expect(page.getByRole("heading", { name: "Virtual Fridge" })).toBeVisible();
  server.send("heard", "How long ");
  server.send("heard", "is left?");
  await expect(conversation).toHaveText(/“How long is left\?”…/);
  server.send("said", "Five minutes.");
  server.play(3);
  await expect(conversation).toHaveText(/“How long is left\?”Five minutes\./);
  await expect.poll(played).toEqual({ seconds: 3, stopped: 0 });
  server.send("interrupted"); // because somebody talks
  await expect.poll(played).toEqual({ seconds: 3, stopped: 1 });
  server.send("heard", "And now?");
  server.send("said", "Four.");
  server.play(1);
  server.send("end");
  await page.waitForTimeout(400);
  await expect(conversation).toHaveText(/“And now\?”Four\./); // until everything was played
  await expect(conversation).toHaveCount(0);
  await expect(assistant).toHaveText(/Listening/);
  expect(server.open).toBe(0); // and nothing leaves the kitchen

  // Somebody talks: the server gets the sentence from its beginning, and the screen only shows what was meant for the kitchen.
  await page.waitForTimeout(500);
  expect(server.calls).toEqual([""]);
  await talk(true);
  await expect.poll(() => server.calls).toEqual(["", "?always=true&page=%23fridge"]);
  await expect.poll(() => server.heard).toBeGreaterThan(1);
  await expect.poll(() => server.told).toBeGreaterThan(0); // so that nobody hangs up meanwhile
  server.send("ready");
  await expect(assistant).toHaveText(/Listening/);
  await expect(conversation).toHaveCount(0);
  server.send("heard", "We need milk");
  server.send("said", "It is on the list.");
  await expect(conversation).toHaveText(/“We need milk”It is on the list\./);
  await page.getByRole("button", { name: "Hang up" }).click();
  await expect(conversation).toHaveCount(0);
  await talk(false);

  // Feedback uses the same microphone, and the assistant does not listen to it.
  const calls = server.calls.length;
  await expect.poll(() => server.open).toBe(0);
  await page.getByRole("button", { name: "Feedback" }).click();
  await page.getByRole("button", { name: "Tap and talk" }).click();
  await expect(page.getByRole("button", { name: /tap when you are done/ })).toBeVisible();
  await talk(true);
  await page.waitForTimeout(800);
  expect(server.calls).toHaveLength(calls);
  await talk(false);
  await page.getByRole("button", { name: "Close", exact: true }).click();
  expect(await asked()).toBe(1);
  expect(await microphone()).toBe("live");

  await assistant.click();
  await expect(assistant).toHaveText(/Tap to talk/);
  expect(await microphone()).toBe("ended");
});

test("a microphone that gives nothing is opened once more", async ({ page }) => {
  const { talk, asked, microphone } = await pretend(page, 1);
  const server = await answering(page);
  await page.goto("/");
  const assistant = page.getByRole("switch", { name: "Assistant" });
  await assistant.click();
  await expect.poll(() => server.calls).toEqual(["", ""]); // a new conversation, without another tap
  expect(server.open).toBe(1);
  await talk(true);
  await expect.poll(() => server.heard).toBeGreaterThan(0.5);
  await page.waitForTimeout(3500);
  expect(await asked()).toBe(2);
  await expect(assistant).toBeChecked();
  expect(await microphone()).toBe("live");
});

test("somebody hears about a microphone that stays silent", async ({ page }) => {
  const { asked, microphone } = await pretend(page, 2);
  const server = await answering(page);
  await page.goto("/");
  const assistant = page.getByRole("switch", { name: "Assistant" });
  await assistant.click();
  await expect(page.getByText("The microphone is silent. Close the app and open it again.")).toBeVisible({ timeout: 9000 });
  await expect(assistant).not.toBeChecked();
  expect(await asked()).toBe(2);
  expect(server.open).toBe(0);
  expect(await microphone()).toBe("ended");
});

test("the assistant is still on after a reload", async ({ page }) => {
  const { talk } = await pretend(page);
  const server = await answering(page);
  await page.goto("/");
  const assistant = page.getByRole("switch", { name: "Assistant" });
  await assistant.click();
  await expect.poll(() => server.calls).toHaveLength(1);
  await page.reload();
  await expect(assistant).toBeChecked();
  await expect(assistant).toHaveText(/Tap to continue|Listening/); // it depends on the browser whether it needs a tap
  await page.getByRole("tab", { name: "Cook" }).click();
  await expect(assistant).toHaveText(/Listening/);
  await talk(true);
  await expect.poll(() => server.calls).toEqual(["", "?always=true&page=%23cook"]);
  await assistant.click();
  await page.reload();
  await expect(assistant).not.toBeChecked();
});

// The server of these tests has no Gemini that can talk.
test("records a question when Gemini cannot talk", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("switch", { name: "Assistant" }).click();
  const conversation = page.getByRole("status", { name: "Conversation" });
  await expect(conversation).toHaveText(/understands recordings/);
  await page.waitForTimeout(2000); // Chrome plays beeps into its pretend microphone, which starts slowly
  await page.getByRole("button", { name: /tap when you are done/ }).click();
  await expect(conversation).toHaveText(/“It is too salty”.*Add some water\./);
  await page.getByRole("button", { name: "Hang up" }).click();
  await expect(conversation).toHaveCount(0);
});

/** Somebody thinks about the question for the microphone until the test allows it. */
async function hesitate(page: Page) {
  await page.addInitScript(() => {
    const open = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
    navigator.mediaDevices.getUserMedia = async (wanted) => {
      const stream = await open(wanted);
      await new Promise((resolve) => Object.assign(window, { allow: resolve, stream })); // someone thinks about the question
      return stream;
    };
  });
  return {
    microphone: () => page.evaluate(() => (window as unknown as { stream?: MediaStream }).stream?.getTracks()[0]?.readyState),
    allow: () => page.evaluate(() => (window as unknown as { allow: () => void }).allow()),
  };
}

test("turns off a microphone that is allowed too late", async ({ page }) => {
  const { microphone, allow } = await hesitate(page);
  await page.goto("/");
  const assistant = page.getByRole("switch", { name: "Assistant" });
  await assistant.click();
  await expect.poll(microphone).toBe("live");
  await assistant.click(); // still waiting for the microphone
  await expect(assistant).not.toBeChecked();
  await allow();
  await expect.poll(microphone).toBe("ended");
});

test("a tap counts while the microphone from before the reload is still being opened", async ({ page }) => {
  const { microphone, allow } = await hesitate(page);
  const server = await answering(page);
  await page.addInitScript(() => localStorage.setItem("assistant-on", "yes"));
  await page.goto("/");
  const assistant = page.getByRole("switch", { name: "Assistant" });
  await expect(assistant).toBeChecked();
  await expect.poll(microphone).toBe("live");
  await assistant.click();
  await expect(assistant).not.toBeChecked();
  await assistant.click();
  await expect(assistant).toBeChecked();
  await allow();
  await expect.poll(() => server.calls).toEqual([""]);
  server.send("ready");
  await expect(page.getByRole("status", { name: "Conversation" })).toHaveText(/I am listening…/);
  expect(await microphone()).toBe("live");
});

// On the Home Screen of an iPad, another address stops the microphone.
test("an app on the Home Screen keeps its address", async ({ page }) => {
  await page.addInitScript(() => Object.defineProperty(navigator, "standalone", { value: true }));
  await page.goto("/");
  const address = page.url();
  await page.getByRole("tab", { name: "Fridge" }).click();
  await expect(page.getByRole("heading", { name: "Virtual Fridge" })).toBeVisible();
  expect(page.url()).toBe(address);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Virtual Fridge" })).toBeVisible();
});
