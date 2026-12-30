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
