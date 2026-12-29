import { expect, type Page, test } from "@playwright/test";

import { addRecipe, countBeeps, emptyKitchen } from "./kitchen";

test.afterEach(({ request }) => emptyKitchen(request));

const red = "rgb(239, 68, 68)";
const dialog = (page: Page) => page.getByRole("dialog", { name: "Timers" });
const bubble = (page: Page) => page.getByRole("group", { name: "Running timers" });

test("runs countdowns and stopwatches next to everything else", async ({ page }) => {
  const beeps = await countBeeps(page);
  await page.goto("/");
  await expect(bubble(page)).toBeHidden();
  await page.getByRole("button", { name: "Timers" }).click();
  await dialog(page).getByRole("button", { name: "Start timer" }).click();
  await expect(page.getByRole("alert")).toHaveText("How long should the timer run?");

  await dialog(page).getByRole("radio", { name: "2 min", exact: true }).click();
  await dialog(page).getByRole("textbox", { name: "Name" }).fill("Eggs");
  await dialog(page).getByRole("button", { name: "Start timer" }).click();
  await expect(dialog(page).getByRole("listitem", { name: "Eggs" })).toContainText(/0(2:00|1:5\d)/);
  await dialog(page).getByRole("textbox", { name: "Seconds" }).fill("3");
  await dialog(page).getByRole("textbox", { name: "Name" }).fill("Toast");
  await dialog(page).getByRole("textbox", { name: "Name" }).press("Enter");
  await dialog(page).getByRole("radio", { name: "Stopwatch" }).click();
  await dialog(page).getByRole("textbox", { name: "Name" }).fill("Dough");
  await dialog(page).getByRole("button", { name: "Start timer" }).click();
  await expect(dialog(page).getByRole("listitem")).toHaveCount(3);
  await page.getByRole("button", { name: "Close", exact: true }).click();

  // They run on, each in its own colour, and the one that is over turns red and counts the overtime.
  const chip = (name: string) => bubble(page).getByRole("button", { name });
  await expect(chip("Dismiss Toast")).toContainText(/\+00:0\d/);
  await expect(chip("Dismiss Toast")).toHaveCSS("background-color", red);
  expect(await beeps()).toBe(6);
  await expect(chip("Timer Eggs")).toContainText("01:");
  await expect(chip("Timer Dough")).toContainText("00:0");
  const colors = await bubble(page).getByRole("button").evaluateAll((chips) => chips.map((chip) => getComputedStyle(chip).backgroundColor));
  expect(new Set(colors).size).toBe(3);

  await page.getByRole("tab", { name: "Fridge" }).click();
  await page.reload();
  await expect(chip("Dismiss Toast")).toContainText("+00:");
  expect(await beeps()).toBe(0); // nobody hears the same alarm twice
  await chip("Dismiss Toast").click();
  await expect(chip("Dismiss Toast")).toBeHidden();

  await chip("Timer Eggs").click();
  await dialog(page).getByRole("button", { name: "Extend Eggs" }).click();
  await expect(dialog(page).getByRole("listitem", { name: "Eggs" })).toContainText("02:");
  await dialog(page).getByRole("button", { name: "Pause Dough" }).click();
  await dialog(page).getByRole("button", { name: "Remove Eggs" }).click();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await chip("Timer Dough, paused").click(); // it keeps its time, and does not disappear by accident
  await dialog(page).getByRole("button", { name: "Remove Dough" }).click();
  await expect(bubble(page)).toBeHidden();
});

test("prepares, starts and pauses a countdown, and says when it is almost over", async ({ page }) => {
  await page.addInitScript(() => {
    const spoken: string[] = [];
    Object.assign(window, { spoken });
    window.speechSynthesis.speak = (speech) => void spoken.push(speech.text);
  });
  const beeps = await countBeeps(page);
  await page.goto("/");
  await page.getByRole("button", { name: "Timers" }).click();
  await dialog(page).getByRole("textbox", { name: "Seconds" }).fill("8");
  await dialog(page).getByRole("textbox", { name: "Warn at minute" }).fill("0.1");
  await dialog(page).getByRole("textbox", { name: "Name" }).fill("Tea");
  await dialog(page).getByRole("button", { name: "Prepare timer" }).click();
  const tea = dialog(page).getByRole("listitem", { name: "Tea" });
  await expect(tea).toContainText("00:08");
  await page.waitForTimeout(1500);
  await expect(tea).toContainText("00:08"); // it waits
  await dialog(page).getByRole("button", { name: "Start Tea" }).click();
  await expect(page.getByRole("alert")).toHaveText("Tea: 6 seconds");
  expect(await beeps()).toBe(2);
  await dialog(page).getByRole("button", { name: "Pause Tea" }).click();
  await page.waitForTimeout(6000);
  await expect(tea).toContainText(/00:0[456]/); // it would be over by now
  await dialog(page).getByRole("button", { name: "Start Tea" }).click();
  await expect(tea).toContainText("+00:0", { timeout: 10_000 });
  expect(await beeps()).toBe(8); // the end has six, and nobody hears the warning twice
  expect(await page.evaluate(() => (window as unknown as { spoken: string[] }).spoken.filter(Boolean))).toEqual([]); // the assistant is off
});

test("many timers stay in one line, and nothing covers them", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen");
  await request.post("/api/cooking/start", { data: { recipe_id: id } });
  const { session } = (await (await request.get("/api/cooking/active")).json()) as { session: { timers: { id: number }[] } };
  const broth = session.timers[1]?.id;
  await request.post(`/api/cooking/timers/${broth}`, { data: { action: "start" } });
  await request.post(`/api/cooking/timers/${broth}`, { data: { action: "adjust", delta_sec: -90 } }); // less than two minutes are left
  for (const name of ["Eggs", "Potatoes for tomorrow", "Rice", "Bread in the oven", "Tea", "Dough"]) {
    await request.post("/api/timers", { data: { name, seconds: 600 } });
  }
  for (const [width, height] of [[1024, 768], [390, 844]] as const) {
    await page.setViewportSize({ width, height });
    await page.goto("/");
    await expect(bubble(page).getByRole("button")).toHaveCount(6);
    const line = await bubble(page).boundingBox();
    const alert = await page.getByRole("alert").boundingBox();
    const nav = await page.getByRole("tablist").boundingBox();
    if (!line || !alert || !nav) throw new Error("something is missing");
    expect(line.height).toBeLessThanOrEqual(56);
    expect(line.x).toBeGreaterThanOrEqual(12);
    expect(line.x + line.width).toBeLessThanOrEqual(width - 12);
    expect(line.y + line.height).toBeLessThanOrEqual(nav.y);
    expect(alert.y + alert.height).toBeLessThanOrEqual(line.y);
    expect((await page.getByRole("tab", { name: "Home" }).boundingBox())?.width).toBeGreaterThan(24); // next to the dish on the stove
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  }
});
