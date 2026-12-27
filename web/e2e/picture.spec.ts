import { expect, type Page, test } from "@playwright/test";

import { addRecipe, emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

const picture = (page: Page) => page.getByRole("region", { name: "Picture of the day" });
const back = (page: Page) => page.getByRole("button", { name: "Back to the app" });
/** A place between the clock and the cards. */
const between = { x: 500, y: 90 };

test("a tap shows the picture with time, weather and memory, and another one brings the app back", async ({ page, request }) => {
  await request.post("/api/memories", { data: { text: "The goose at the lake" } });
  const task = (await (await request.post("/api/home/items", { data: { type: "task", title: "Soak beans" } })).json()) as { id: number };
  await page.goto("/");
  const beans = page.getByRole("checkbox", { name: "Soak beans" });
  await expect(beans).toBeVisible();
  await page.getByRole("timer").click(); // the time is not the picture
  await expect(picture(page)).toBeHidden();

  await page.mouse.click(between.x, between.y);
  await expect(picture(page).getByRole("timer")).toHaveText(/^\d\d:\d\d$/);
  await expect(picture(page).getByLabel("Weather")).toHaveText("8°C Cloudy");
  await expect(picture(page).getByText("Remember the goose?")).toBeVisible();
  await expect(picture(page).getByRole("button", { name: "0 events today" })).toBeVisible();
  await expect(beans).toBeHidden();
  await expect(page.getByRole("banner")).toBeVisible();
  await expect(page.getByRole("tab")).toHaveCount(5);

  await page.mouse.click(between.x, between.y);
  await expect(beans).toBeVisible();
  await expect(picture(page)).toBeHidden();
  for (const button of [picture(page).getByRole("button", { name: "1 open tasks" }), page.getByRole("tab", { name: "Home" })]) {
    await page.mouse.click(between.x, between.y);
    await button.click();
    await expect(beans).toBeVisible();
    await expect(picture(page)).toBeHidden();
  }
  await request.delete(`/api/home/items/${task.id}`);
});

test("the button below the memory shows another picture on all screens, and it stays", async ({ page, request, context }) => {
  await request.post("/api/memories", { data: { text: "The goose at the lake" } });
  const phone = await context.newPage();
  await Promise.all([page.goto("/"), phone.goto("/")]);
  const shown = (screen: Page) => screen.evaluate(() => document.querySelector<HTMLElement>("[style*='/api/home/background']")?.style.backgroundImage);
  await expect.poll(() => shown(page)).toContain("version=");
  await expect.poll(() => shown(phone)).toBe(await shown(page));
  const first = await shown(page);

  await page.mouse.click(between.x, between.y);
  const button = page.getByRole("button", { name: "Next picture" });
  const memory = await picture(page).getByText("Remember the goose?").boundingBox();
  const place = await button.boundingBox();
  expect(place && memory && place.y >= memory.y + memory.height && place.x < 100).toBe(true);
  await button.click();
  await expect.poll(() => shown(page)).not.toBe(first);
  const second = await shown(page);
  await expect.poll(() => shown(phone)).toBe(second);
  await expect(picture(page)).toBeVisible(); // the tap did not lead back to the app
  await page.reload();
  await expect.poll(() => shown(page)).toBe(second);

  await page.mouse.click(between.x, between.y);
  await page.route("**/api/home/background/next", (route) => route.fulfill({ status: 503, json: { detail: "no other picture" } }));
  await button.click();
  await expect(page.getByRole("alert")).toContainText("no other picture");
  await expect(button).toBeEnabled();
  expect(await shown(page)).toBe(second);
});

test("the picture comes when nobody touches the home screen for three minutes", async ({ page }) => {
  await page.clock.install();
  await page.goto("/");
  await expect(page.getByLabel("New task")).toBeVisible();
  await page.clock.fastForward("02:30");
  await page.getByLabel("New task").fill("Buy ice"); // somebody is there, and writes something
  await page.clock.fastForward("10:00");
  await expect(picture(page)).toBeHidden();
  await page.getByLabel("New task").fill("");
  await page.clock.fastForward("02:50");
  await expect(picture(page)).toBeHidden();
  await page.clock.fastForward("00:20");
  await expect(picture(page)).toBeVisible();
  await back(page).click();
  await expect(page.getByLabel("New task")).toBeVisible();

  await page.getByRole("button", { name: "All memories" }).click();
  await page.clock.fastForward("30:00");
  await expect(picture(page)).toBeHidden(); // a dialog is open
});

test("other tabs wait longer, come back as they were, and never disappear while a dish is on the stove", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen");
  for (let count = 0; count < 12; count++) await addRecipe(request, `Soup ${count}`);
  await page.clock.install();
  await page.goto("/#cook");
  const last = page.getByRole("link", { name: "Miso Ramen" });
  await last.scrollIntoViewIfNeeded();
  const place = async () => (await last.boundingBox())?.y;
  const before = await place();
  await page.clock.fastForward("14:00");
  await expect(picture(page)).toBeHidden();
  await page.clock.fastForward("01:10");
  await expect(picture(page)).toBeVisible();
  await expect(last).toBeHidden();
  await back(page).click();
  await expect(last).toBeVisible();
  expect(await place()).toBe(before);

  await request.post("/api/cooking/start", { data: { recipe_id: id } });
  const pill = page.getByRole("button", { name: "Open active cooking: Miso Ramen" });
  await expect(pill).toBeVisible();
  await page.clock.fastForward("40:00");
  await expect(picture(page)).toBeHidden();
  await page.getByRole("tab", { name: "Home" }).click();
  await expect(page.getByLabel("New task")).toBeVisible(); // only now do the minutes count
  await page.clock.fastForward("03:10");
  await expect(picture(page)).toBeVisible();
  await pill.click(); // stays in reach
  await expect(picture(page)).toBeHidden();
  await expect(page.getByText("Prep aromatics").first()).toBeVisible();
});
