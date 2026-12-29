import { expect, type Locator, type Page, test } from "@playwright/test";

import { addRecipe, choose, emptyKitchen } from "./kitchen";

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
      const more = button(page, "More");
      await expect(button(page, main)).toHaveText(main); // only the arrows are without words
      expect(await top(more)).toBe(await top(button(page, main)));
      const box = await more.boundingBox();
      expect((box?.x ?? width) + (box?.width ?? 0)).toBeLessThan(width - 12); // and does not push anything out of the page
      await more.click();
      await expect(page.getByRole("menuitem", { name: id === dish ? "Split or merge" : "Edit recipe" })).toBeVisible();
      await page.getByLabel("Close menu").click({ position: { x: 5, y: height - 5 } });
      await expect(page.getByRole("menu")).toBeHidden();
    }
  }
  await page.goto(`/#cook/${recipe}`); // on a phone, the arrows are in the menu
  await choose(page, "Undo the last change");
  await expect(page.getByRole("heading", { name: "Miso Ramen" })).toBeVisible();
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
});
