import { expect, type Page, test } from "@playwright/test";

import { addRecipe, emptyKitchen } from "./kitchen";

test.afterEach(({ request }) => emptyKitchen(request));

const red = "rgb(239, 68, 68)";
const dialog = (page: Page) => page.getByRole("dialog", { name: "Timers" });
const bubble = (page: Page) => page.getByRole("group", { name: "Running timers" });

/** Counts the beeps of the page. */
async function listen(page: Page) {
  await page.addInitScript(() => {
    const { start } = OscillatorNode.prototype;
    const counter = Object.assign(window, { beeps: 0 });
    OscillatorNode.prototype.start = function (...args) {
      counter.beeps++;
      return start.apply(this, args);
    };
  });
  return () => page.evaluate(() => (window as unknown as { beeps: number }).beeps);
}

test("runs countdowns and stopwatches next to everything else", async ({ page }) => {
  const beeps = await listen(page);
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
  await dialog(page).getByRole("button", { name: "Stop Dough" }).click();
  await dialog(page).getByRole("button", { name: "Remove Eggs" }).click();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await chip("Dismiss Dough").click(); // stopped, and somebody has read the time
  await expect(bubble(page)).toBeHidden();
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
