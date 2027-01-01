import { type APIRequestContext, expect, test } from "@playwright/test";

import { addRecipe, emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

/** Both people ate ramen, 60 to 40. */
async function dinner(request: APIRequestContext) {
  const product = { category: "protein", stock_status: "have", default_unit: "g", quantity: 500, protein_100g: 10, fat_100g: 5, carbs_100g: 20 };
  await request.post("/api/fridge/products", { data: { ...product, name: "Ramen noodles", kcal_100g: 350 } });
  await request.post("/api/fridge/products", { data: { ...product, name: "Miso", kcal_100g: 200, fiber_100g: 5, fiber_source: "label" } });
  const recipe_id = await addRecipe(request, "Miso Ramen", [["Ramen noodles", 200, "g"], ["Miso", 100, "g"]]);
  await request.post("/api/cooking/start", { data: { recipe_id } });
  const date = new Date().toLocaleDateString("sv"); // YYYY-MM-DD, like the browser on the same computer
  await request.post("/api/cooking/finish", { data: { outcome: "completed", meal: { date, meal: "dinner", person1_percent: 60 } } });
}

test("unfolds a dish, and corrects it for one person or for both", async ({ page, request }) => {
  await dinner(request);
  await page.goto("/#macros");
  const summary = page.getByRole("group", { name: "Summary of Person 1" });
  await expect(summary).toContainText("1460 kcal left");
  const line = page.getByRole("button", { name: "Parts of Miso Ramen" });
  const parts = page.getByRole("group", { name: "Parts of Miso Ramen" });
  await expect(parts).toBeHidden();
  await line.click();
  await expect(parts.getByRole("button", { name: "Correct Miso" })).toHaveText("Miso60 of 100 g120");
  await expect(parts).toContainText("Fiber at least 3 g · unknown for 420 of 540 kcal");

  await parts.getByRole("button", { name: "Correct Miso" }).click();
  await page.getByRole("button", { name: "None of it" }).click();
  await expect(parts.getByRole("button", { name: "Correct Miso" })).toHaveText("Misoleft out0");
  await expect(summary).toContainText("1580 kcal left");

  await parts.getByRole("button", { name: "Correct Ramen noodles" }).click();
  await page.getByRole("textbox", { name: "Grams in the dish" }).fill("100");
  await page.getByRole("button", { name: "Save what was in the dish" }).click();
  await expect(summary).toContainText("1790 kcal left");
  const { quantity } = ((await (await request.get("/api/fridge/products")).json()) as { name: string; quantity: number }[]).find(({ name }) => name === "Ramen noodles") ?? {};
  expect(quantity).toBe(400);

  await parts.getByRole("button", { name: "Edit Miso Ramen" }).click();
  await page.getByRole("textbox", { name: "Percent of the dish" }).fill("30");
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(summary).toContainText("1895 kcal left");
  await line.click();
  await expect(parts).toBeHidden();

  await page.getByRole("radio", { name: "Person 2" }).click();
  await expect(page.getByRole("group", { name: "Summary of Person 2" })).toContainText("1780 kcal left"); // 40% of 100 g noodles and of the miso
  await line.click();
  await parts.getByRole("button", { name: "Open recipe" }).click();
  await expect(page.getByRole("heading", { name: "Miso Ramen" })).toBeVisible();
  await expect(page.getByText("200 g")).toBeVisible(); // the recipe has not changed
});

test("a snack of which nobody knows everything says so, and one tap completes it", async ({ page, request }) => {
  const product = { category: "bakery", stock_status: "have", default_unit: "g", quantity: 500, protein_100g: 10, fat_100g: 5, carbs_100g: 20 };
  for (const [name, kcal_100g] of [["Burger Buns", 250], ["Ketchup", 100], ["Gherkins", 20]] as const) {
    await request.post("/api/fridge/products", { data: { ...product, name, kcal_100g } });
  }
  const id = await addRecipe(request, "Small burger", [["Burger Buns", 1, "pcs"], ["Ketchup", 40, "g"], ["Pickles", 2, "pcs"]]);
  await page.goto(`/#cook/${id}`);
  for (const text of ["weight of a piece unknown", "not in the fridge", /^at least 20 kcal · 2 g protein per serving/]) await expect(page.getByText(text)).toBeVisible();

  await page.goto("/#macros");
  await page.getByRole("button", { name: "Add food to Snacks" }).click();
  await page.getByRole("radio", { name: "Recipe" }).click();
  await page.getByRole("radio", { name: "Small burger" }).click();
  await page.getByLabel("Percent of the dish").fill("100");
  await page.getByRole("button", { name: "Save food" }).click();
  const snacks = page.getByRole("group", { name: "Snacks" });
  await expect(snacks).toContainText("at least 40 kcal, 2 of 3 ingredients unknown");
  await snacks.getByRole("button", { name: "Parts of Small burger" }).click();
  const part = (name: string) => snacks.getByRole("button", { name: `Correct ${name}` });
  await expect(part("Burger Buns")).toHaveText("Burger Buns1 pcs · weight of a piece unknown?");

  await part("Burger Buns").click();
  await expect(page.getByRole("textbox", { name: "Grams in the dish" })).toBeFocused();
  await page.getByRole("textbox", { name: "Grams in the dish" }).fill("60");
  await page.getByRole("button", { name: "Save what was in the dish" }).click();
  await expect(part("Burger Buns")).toHaveText("Burger Buns60 of 60 g150");
  await expect(snacks).toContainText("at least 190 kcal, 1 of 3 ingredients unknown");

  await part("Pickles").click();
  await page.getByRole("textbox", { name: "Grams in the dish" }).fill("50");
  await page.getByRole("radio", { name: "Gherkins" }).click();
  await page.getByRole("button", { name: "Save what was in the dish" }).click();
  await expect(part("Gherkins")).toHaveText("Gherkins50 of 50 g10");
  await expect(snacks).not.toContainText("at least");

  await part("Gherkins").click();
  await page.getByRole("textbox", { name: "Grams in the dish" }).fill("20");
  await page.getByRole("button", { name: "Save what was in the dish" }).click();
  await expect(page.getByRole("alert")).toHaveText("Back in the fridge: 30 g Gherkins");
  await snacks.getByRole("button", { name: "Remove Small burger" }).click();
  await expect(page.getByRole("alert")).toHaveText("Back in the fridge: 60 g Burger Buns, 20 g Gherkins, 40 g Ketchup");
  await expect(snacks).not.toContainText("Small burger");
});

test("whose diary it is stays in sight", async ({ page, request }) => {
  await dinner(request);
  await page.setViewportSize({ width: 744, height: 700 });
  await page.goto("/#macros");
  const header = page.getByRole("group", { name: "Whose diary, and of which day" });
  await expect(page.getByRole("button", { name: "Add food to Snacks" })).toBeAttached();
  await page.getByRole("button", { name: "Add food to Snacks" }).scrollIntoViewIfNeeded();
  await expect(page.getByRole("button", { name: /^Previous month/ })).not.toBeInViewport();
  await expect(header).toBeInViewport({ ratio: 1 });
  await expect(header.getByRole("radio", { name: "Person 1" })).toBeChecked();
});

test("food that is not in the fridge has an AI star, in the recipe and in the diary", async ({ page, request }) => {
  const id = await addRecipe(request, "Roast", [["Brisket", 1000, "g"], ["Salt", 0, "g"]]);
  // There is no Gemini in these tests, so its estimate is added to the answer of the app.
  await page.route(`**/api/recipes/${id}`, async (route) => {
    const answer = await route.fetch();
    if (!answer.ok()) return route.fulfill({ response: answer }); // it is deleted after the test
    const recipe = await answer.json();
    recipe.ingredients[0].is_estimated = true;
    recipe.nutrition = { ...recipe.nutrition, kcal: 2200, protein: 190, source: "estimate", confidence: 80, missing: [] };
    await route.fulfill({ json: recipe });
  });
  await page.goto(`/#cook/${id}`);
  await expect(page.getByRole("img", { name: "The calories of Brisket are estimated" })).toBeVisible();
  await expect(page.getByRole("img", { name: "The calories of Salt are estimated" })).toBeHidden(); // "to taste"
  await expect(page.getByText("1100 kcal · 95 g protein per serving")).toBeVisible();
});
