import { expect, type Locator, type Page, test } from "@playwright/test";

import { addRecipe, choose, closeMenu, emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true });
const top = async (what: Locator) => (await what.boundingBox())?.y ?? 0;
const names = Array.from({ length: 14 }, (_, at) => `Recipe ${at + 1}`);

/** Whether a finger can reach it, and nothing lies on top of it. */
const free = (what: Locator) =>
  what.evaluate((element) => {
    const { left, top, width, height } = element.getBoundingClientRect();
    return element.contains(document.elementFromPoint(left + width / 2, top + height / 2));
  });

test("the list and the parts of a recipe scroll on their own, and people can hide what they do not need", async ({ page, request }) => {
  for (const name of names) await addRecipe(request, name, Array.from({ length: 12 }, (_, at): [string, number, string] => [`Spice ${at + 1}`, 5, "g"]));
  await page.goto("/#cook");
  await page.getByRole("link", { name: "Recipe 14" }).click();
  const start = button(page, "Start cooking");
  const at = await top(start);
  const first = page.getByRole("link", { name: "Recipe 1", exact: true });
  await expect(first).not.toBeInViewport();
  await first.scrollIntoViewIfNeeded();
  expect(await top(start)).toBe(at); // only the list has moved
  await first.click();
  await expect(page.getByRole("heading", { name: "Recipe 1", exact: true })).toBeVisible();
  await expect(first).toBeInViewport(); // the list has kept its place

  const last = page.getByText("Spice 12");
  await expect(last).not.toBeInViewport();
  await last.scrollIntoViewIfNeeded();
  await expect(page.getByRole("group", { name: "Step 1" })).toBeInViewport();
  expect(await top(start)).toBe(at);

  await button(page, "Hide the details").click();
  await expect(page.getByRole("heading", { name: "Recipe 1", exact: true })).toBeHidden();
  await button(page, "Hide the list").click();
  await expect(first).toBeHidden();
  await page.reload();
  await expect(start).toBeVisible();
  await expect(first).toBeHidden();
  await expect(page.getByRole("heading", { name: "Recipe 1", exact: true })).toBeHidden();
  await button(page, "Show the list").click();
  await expect(first).toBeVisible();
  await button(page, "Show the details").click();
  await expect(page.getByRole("heading", { name: "Recipe 1", exact: true })).toBeVisible();
});

test("the buttons stay in one row, and the rest is behind three dots", async ({ page, request }) => {
  const recipe = await addRecipe(request, "Miso Ramen");
  await request.patch(`/api/recipes/${recipe}`, { data: { title: "Our Ramen" } });
  const dish = ((await (await request.post("/api/improvisations", { data: { title: "Salad" } })).json()) as { id: number }).id;
  for (const [width, height] of [[1024, 748], [768, 1004], [375, 667]] as const) {
    await page.setViewportSize({ width, height });
    for (const [id, main] of [[recipe, "Start cooking"], [dish, "Finish"]] as const) {
      await page.goto(`/#cook/${id}`);
      await page.reload(); // at its new size
      const more = button(page, "More");
      await expect(button(page, main)).toHaveText(main); // only the arrows are without words
      expect(await top(more)).toBe(await top(button(page, main)));
      const box = await more.boundingBox();
      expect((box?.x ?? width) + (box?.width ?? 0)).toBeLessThan(width - 12); // and does not push anything out of the page
      await more.click();
      await expect(page.getByRole("menuitem", { name: id === dish ? "Split or merge" : "Edit recipe" })).toBeVisible();
      await closeMenu(page);
    }
  }
  await page.goto(`/#cook/${recipe}`); // on a phone, the arrows are in the menu
  await choose(page, "Undo the last change");
  await expect(page.getByRole("heading", { name: "Miso Ramen" })).toBeVisible();
  await choose(page, "Lock recipe");
  await expect(page.getByRole("img", { name: "Locked" })).toBeVisible();
  await choose(page, "All recipes");
  await expect(page.getByRole("link", { name: "Miso Ramen" })).toBeVisible();
});

test("timers lie on top of the page and of dialogs, and nothing stays hidden under them", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen", Array.from({ length: 14 }, (_, at): [string, number, string] => [`Spice ${at + 1}`, 5, "g"]));
  await page.goto(`/#cook/${id}`);
  await expect(page.getByText("Spice 14")).toBeAttached();
  const main = page.getByRole("main");
  const before = await main.boundingBox();
  for (const name of ["Oven", "Eggs", "Rice", "Dough", "Tea", "Laundry"]) await request.post("/api/timers", { data: { name, seconds: 600 } });
  const bubble = page.getByRole("group", { name: "Running timers" });
  await expect(bubble.getByRole("button")).toHaveCount(6);
  expect(await main.boundingBox()).toEqual(before); // the page keeps its room

  const last = page.getByText("Spice 14");
  await last.scrollIntoViewIfNeeded();
  await last.hover();
  await page.mouse.wheel(0, 500);
  await expect.poll(() => free(last)).toBe(true);

  await button(page, "Start cooking").click();
  await button(page, "Finish").click();
  await expect(page.getByRole("dialog", { name: "Finish Miso Ramen" })).toBeVisible();
  expect(await free(button(page, "Finish without logging"))).toBe(true);
  expect(await free(bubble.getByRole("button", { name: "Timer Oven" }))).toBe(true);

  await page.setViewportSize({ width: 375, height: 667 });
  await page.reload();
  await button(page, "More").click();
  const items = page.getByRole("menuitem");
  await expect(items.first()).toBeVisible();
  const menu = await page.getByRole("menu").boundingBox();
  expect((menu?.y ?? 0) + (menu?.height ?? 0)).toBeLessThanOrEqual(await top(bubble));
  for (const item of await items.all()) {
    await item.scrollIntoViewIfNeeded();
    expect(await free(item)).toBe(true);
  }
});

test("without the details of a recipe or a dish, there is still a place for notes about another one", async ({ page, request }) => {
  const improvise = async (title: string) => ((await (await request.post("/api/improvisations", { data: { title } })).json()) as { id: number }).id;
  const note = page.getByRole("textbox", { name: "What do you do or add?" });
  const recipe = await addRecipe(request, "Miso Ramen");
  await page.goto(`/#cook/${recipe}`);
  await button(page, "Hide the details").click();
  const soup = await improvise("Soup");
  await page.goto(`/#cook/${soup}`);
  await expect(note).toBeVisible();

  await button(page, "Hide the details").click(); // here, that is what somebody wants
  await expect(note).toBeHidden();
  await page.reload();
  await expect(button(page, "Show the details")).toBeVisible();
  await expect(note).toBeHidden();
  await request.patch(`/api/recipes/${soup}`, { data: { ingredients: [{ name: "Leek", amount: 200, unit: "g" }] } });
  await page.goto(`/#cook/${await improvise("Salad")}`);
  await expect(note).toBeVisible();
  await page.goto(`/#cook/${recipe}`);
  await expect(button(page, "Show the details")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Miso Ramen", exact: true })).toBeHidden();
});

test("products and the shopping list scroll on their own", async ({ page, request }) => {
  const product = { category: "dairy", stock_status: "have", default_unit: "g", quantity: 100, kcal_100g: 100, protein_100g: 1, fat_100g: 1, carbs_100g: 1 };
  for (let at = 10; at < 24; at++) {
    await request.post("/api/fridge/products", { data: { ...product, name: `Cheese ${at}` } });
    await request.post("/api/shopping", { data: { name: `Thing ${at}` } });
  }
  await page.goto("/#fridge");
  const search = page.getByRole("textbox", { name: "Search products" });
  const add = page.getByRole("textbox", { name: "New shopping item" });
  const lastThing = page.getByRole("checkbox", { name: "Thing 23" });
  const lastCheese = page.getByText("Cheese 23");
  const firstCheese = page.getByText("Cheese 10");
  await expect(lastThing).not.toBeInViewport();
  await lastThing.scrollIntoViewIfNeeded();
  await expect(firstCheese).toBeInViewport();
  await expect(lastCheese).not.toBeInViewport();
  await lastCheese.scrollIntoViewIfNeeded();
  await expect(firstCheese).not.toBeInViewport();
  const quantity = page.getByRole("group", { name: "Filter by quantity" });
  for (const what of [lastThing, search, add, quantity]) await expect(what).toBeInViewport({ ratio: 1 });
});

test("the filters of the fridge are in one line, and several can be chosen", async ({ page, request }) => {
  const types = ["produce", "pantry", "dairy", "protein", "bakery", "frozen", "other"];
  for (const [at, category] of types.entries()) {
    const stock_status = at % 2 === 0 ? "have" : "low";
    await request.post("/api/fridge/products", { data: { category, stock_status, name: `Some ${category}`, default_unit: "g", kcal_100g: 100, protein_100g: 1, fat_100g: 1, carbs_100g: 1 } });
  }
  await page.setViewportSize({ width: 1024, height: 748 });
  await page.goto("/#fridge");
  const quantity = page.getByRole("group", { name: "Filter by quantity" });
  const type = page.getByRole("group", { name: "Filter by type" });
  const products = page.getByRole("group", { name: /^Some / });
  await expect(type.getByRole("checkbox")).toHaveCount(7);
  for (const one of await type.getByRole("checkbox").all()) {
    await expect(one).toBeInViewport({ ratio: 1 });
    expect(await top(one)).toBe(await top(quantity.getByRole("checkbox", { name: "Out" })));
  }
  await type.getByRole("checkbox", { name: "Dairy" }).click();
  await expect(products).toHaveCount(1);
  await type.getByRole("checkbox", { name: "Protein" }).click();
  await type.getByRole("checkbox", { name: "Bakery" }).click();
  await expect(products).toHaveCount(3);
  await quantity.getByRole("checkbox", { name: "Low" }).click(); // both groups count
  await expect(products).toHaveAccessibleName("Some protein");
  await page.getByRole("button", { name: "Show every type" }).click();
  await expect(products).toHaveCount(3); // the other group still counts
  await expect(type.getByRole("checkbox", { name: "Dairy" })).not.toBeChecked();
  await page.getByRole("button", { name: "Show every quantity" }).click();
  await expect(products).toHaveCount(7);

  await page.setViewportSize({ width: 390, height: 780 }); // there, the types slide sideways
  await page.reload(); // otherwise the page is being built anew while the test looks at it
  const other = type.getByRole("checkbox", { name: "Other" });
  await other.scrollIntoViewIfNeeded();
  await expect(other).toBeInViewport({ ratio: 0.95 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

test("the video stays when the list of videos scrolls, and a phone remembers the chosen platform", async ({ page }) => {
  const drops = Array.from({ length: 14 }, (_, at) => ({
    id: at + 1, platform: at === 13 ? "instagram" : "youtube", url: "https://youtu.be/x", video_id: "x", title: `Video ${at + 1}`, caption: "",
    has_video: false, download: "none", recipe: "none", sender: "Alex", created_at: "2026-12-25T17:42:00Z",
  }));
  await page.route("**/api/media", (route) => route.fulfill({ json: drops }));
  await page.route("https://www.youtube-nocookie.com/**", (route) => route.fulfill({ contentType: "text/html", body: "player" }));
  await page.goto("/#media/1");
  const last = page.getByRole("link", { name: "Video 13" });
  await expect(last).not.toBeInViewport();
  await last.scrollIntoViewIfNeeded();
  await expect(page.getByRole("heading", { name: "Video 1", exact: true })).toBeInViewport();
  await last.click();
  await expect(page.getByRole("heading", { name: "Video 13" })).toBeVisible();
  await expect(last).toBeInViewport(); // the list has kept its place

  await page.setViewportSize({ width: 390, height: 780 });
  await page.reload();
  await page.getByRole("radio", { name: "Instagram Reels" }).click();
  await expect(page.getByRole("heading", { name: "Video 14" })).toBeVisible();
});
