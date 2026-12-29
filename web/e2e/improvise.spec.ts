import { type APIRequestContext, expect, type Page, test } from "@playwright/test";

import { addRecipe, choose, emptyKitchen } from "./kitchen";

const product = { category: "protein", stock_status: "have", default_unit: "g", quantity: 500, protein_100g: 10, fat_100g: 5, carbs_100g: 2 };

test.beforeEach(async ({ request }) => {
  await emptyKitchen(request);
  await request.post("/api/fridge/products", { data: { ...product, name: "Tofu", kcal_100g: 144 } });
  await request.post("/api/fridge/products", { data: { ...product, name: "Cream", kcal_100g: 300 } });
});
test.afterEach(({ request }) => emptyKitchen(request));

const quantities = async (request: APIRequestContext) => {
  const products = (await (await request.get("/api/fridge/products")).json()) as { name: string; quantity: number }[];
  return Object.fromEntries(products.map(({ name, quantity }) => [name, quantity]));
};

async function say(page: Page, note: string) {
  await page.getByRole("textbox", { name: "What do you do or add?" }).fill(note);
  await page.getByRole("button", { name: "Save note" }).click();
  await expect(page.getByRole("status", { name: "Looking for ingredients" })).toBeHidden();
}

const press = (page: Page, name: string) => page.getByRole("button", { name, exact: true }).click();
const nameOf = (page: Page) => page.getByRole("textbox", { name: "Name of this dish" });

test("pauses a dish, goes on with it, and writes its recipe in the end", async ({ page, request }) => {
  await page.goto("/#cook");
  await press(page, "New improvisation");
  await expect(page.getByText("IMPROVISATION · COOKING NOW")).toBeVisible();
  await expect(page.getByRole("button", { name: "Write the recipe" })).toBeDisabled(); // there is nothing to write

  await say(page, "I fry 200 g of tofu");
  await expect(page.getByRole("textbox", { name: "Amount of Tofu" })).toHaveValue("200");
  await expect(page.getByText("288 kcal", { exact: true })).toBeVisible();
  await request.post("/api/timers", { data: { name: "Tofu", seconds: 600 } });
  await say(page, "then some cream");
  await expect(nameOf(page)).toHaveValue("Creamy tofu"); // nobody has to think of a name
  await expect(page.getByText("288 kcal, without Cream")).toBeVisible();
  const cream = page.getByRole("textbox", { name: "Amount of Cream" });
  await expect(cream).toHaveValue("");
  await cream.fill("100");
  await cream.press("Enter");
  await expect(page.getByText("588 kcal", { exact: true })).toBeVisible();
  await expect(page.getByRole("list", { name: "Notes" }).getByRole("listitem")).toHaveText([/then some cream/, /⏱ Tofu: 10 minutes/, /I fry 200 g of tofu/]);

  await press(page, "Finish");
  await press(page, "Finish & log meal");
  await expect(page.getByRole("dialog", { name: "Is anything low or out?" })).toBeVisible();
  await press(page, "Done");
  await expect(page.getByText("IMPROVISATION · PAUSED")).toBeVisible();
  expect(await quantities(request)).toEqual({ Tofu: 300, Cream: 400 });

  await nameOf(page).fill("Tofu of the house");
  await nameOf(page).press("Enter");
  await say(page, "and 50 g more tofu"); // the diary and the fridge follow
  await expect(page.getByText("660 kcal", { exact: true })).toBeVisible();
  expect(await quantities(request)).toEqual({ Tofu: 250, Cream: 400 });

  await press(page, "Write the recipe");
  await press(page, "Open the recipe");
  await expect(page.getByRole("heading", { name: "Tofu of the house" })).toBeVisible();
  await expect(page.getByText("Fry 200 g of tofu.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Start cooking" })).toBeVisible();
  await page.getByRole("tab", { name: "Cook" }).click();
  const tile = page.getByRole("list", { name: "Improvisations" }).getByRole("link", { name: "Tofu of the house" });
  await expect(tile).toContainText("Paused");
  await expect(tile).toContainText("has a recipe");
  await tile.click();
  await page.getByRole("button", { name: "More", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Write it again" })).toBeEnabled();
  await page.keyboard.press("Escape");
  await press(page, "Continue");
  await expect(page.getByText("IMPROVISATION · COOKING NOW")).toBeVisible();
  await page.goto("/#macros");
  await expect(page.getByRole("button", { name: "Parts of Tofu of the house" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Open active cooking: Tofu of the house" })).toBeVisible();
});

test("keeps what somebody types while the note before it is being saved", async ({ page }) => {
  let saved = () => {};
  const waiting = new Promise<void>((resolve) => (saved = resolve));
  await page.route("**/notes", async (route) => {
    await waiting;
    await route.continue();
  });
  await page.goto("/#cook");
  await press(page, "New improvisation");
  const field = page.getByRole("textbox", { name: "What do you do or add?" });
  const save = page.getByRole("button", { name: "Save note" });
  await field.fill("100 g of tofu");
  await save.click();
  await field.fill("60 g of cream");
  saved();
  const notes = page.getByRole("list", { name: "Notes" }).getByRole("listitem");
  await expect(notes).toHaveText([/100 g of tofu/]);
  await expect(save).toBeEnabled();
  await expect(field).toHaveValue("60 g of cream");
  await save.click();
  await expect(notes).toHaveText([/60 g of cream/, /100 g of tofu/]);
  await expect(field).toHaveValue("");
});

test("cooks two dishes at the same time, splits one and puts them together", async ({ page, request }) => {
  await addRecipe(request, "Ramen");
  await page.goto("/#cook");
  await press(page, "New improvisation");
  await nameOf(page).fill("Dinner");
  await nameOf(page).press("Enter");
  await say(page, "100 g of tofu");
  await say(page, "60 g of cream");
  await expect(nameOf(page)).toHaveValue("Dinner");

  await choose(page, "Split or merge");
  await page.getByRole("checkbox", { name: "Cream", exact: true }).click();
  await page.getByRole("checkbox", { name: "60 g of cream" }).click();
  await page.getByRole("textbox", { name: "Name of the new dish" }).fill("Sauce");
  await press(page, "Split it off");
  await expect(nameOf(page)).toHaveValue("Sauce");
  await expect(page.getByText("180 kcal", { exact: true })).toBeVisible();
  await expect(page.getByRole("list", { name: "Notes" }).getByRole("listitem")).toHaveCount(1);

  await press(page, "Continue");
  await expect(page.getByText("IMPROVISATION · COOKING NOW")).toBeVisible();
  const list = page.getByRole("list", { name: "Improvisations" }).getByRole("link");
  await expect(list).toHaveText([/Sauce.*Cooking now/, /Dinner.*Paused/]);
  await page.getByRole("list", { name: "Improvisations" }).getByRole("link", { name: "Dinner" }).click();
  page.on("dialog", (dialog) => dialog.accept());
  await choose(page, "Split or merge");
  await press(page, "Merge with Sauce");
  await expect(page.getByText("324 kcal", { exact: true })).toBeVisible();
  await expect(list).toHaveText([/Dinner.*Cooking now/]);

  await page.getByRole("link", { name: "Ramen" }).click(); // a recipe takes its place on the stove
  await press(page, "Start cooking");
  await expect(list).toHaveText([/Dinner.*Paused/]);
  await page.getByRole("link", { name: "Dinner" }).click();
  await choose(page, "Delete improvisation");
  await expect(page.getByRole("link", { name: "Ramen" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Dinner" })).toBeHidden();
});
