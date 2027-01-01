import { expect, test } from "@playwright/test";

import { emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

test("logs food from the fridge and by hand, and removes it", async ({ page, request }) => {
  const tofu = { name: "Tofu", category: "protein", stock_status: "have", default_unit: "g", quantity: 400, kcal_100g: 144, protein_100g: 15, fat_100g: 8, carbs_100g: 2 };
  await request.post("/api/fridge/products", { data: tofu });
  await page.goto("/#macros");
  const summary = page.getByRole("group", { name: "Summary of Person 1" });
  await expect(summary).toContainText("2000 kcal left");

  await page.getByRole("button", { name: "Add food to Lunch" }).click();
  await page.getByRole("radio", { name: "Tofu" }).click();
  await expect(page.getByText("400 g at home. What you add here goes out of the fridge.")).toBeVisible();
  await page.getByLabel("Amount").fill("250");
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(summary).toContainText("1640 kcal left");
  const lunch = page.getByRole("group", { name: "Lunch" });
  await expect(lunch).toContainText("250 g · C 5 F 20 P 38");
  await expect(lunch).toContainText("Typed in · 100% sure");
  const left = async () => ((await (await request.get("/api/fridge/products")).json()) as { quantity: number }[])[0]?.quantity;
  expect(await left()).toBe(150);

  await page.getByRole("button", { name: "Add food to Snacks" }).click();
  await page.getByRole("radio", { name: "By hand" }).click();
  await page.getByLabel("Food name").fill("Croissant");
  await page.getByRole("textbox", { name: "Kcal" }).fill("2000");
  await page.getByRole("textbox", { name: "Fat g" }).fill("12g");
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(page.getByRole("alert")).toContainText("Fat: “12g” is not a number");
  await page.getByRole("textbox", { name: "Fat g" }).fill("12");
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(summary).toContainText("360 kcal over");
  await expect(page.getByRole("button", { name: /2360 kcal, over the goal/ })).toBeVisible();

  await page.getByRole("button", { name: "Edit Croissant" }).click();
  await page.getByRole("textbox", { name: "Kcal" }).fill("240");
  await page.getByRole("radio", { name: "Breakfast" }).click();
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(summary).toContainText("1400 kcal left");
  await expect(page.getByRole("group", { name: "Breakfast" })).toContainText("Croissant");

  // It was the other person, and two of them.
  await page.getByRole("button", { name: "Edit Croissant" }).click();
  await page.getByRole("radiogroup", { name: "Who ate it" }).getByRole("radio", { name: "Person 2" }).click();
  await page.getByLabel("Portion").fill("2 pieces");
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(summary).toContainText("1640 kcal left");
  await page.getByRole("radiogroup", { name: "Person" }).getByRole("radio", { name: "Person 2" }).click();
  await expect(page.getByRole("group", { name: "Breakfast" })).toContainText("2 pieces");
  await page.getByRole("button", { name: "Edit Croissant" }).click();
  await page.getByRole("button", { name: "Day before" }).click();
  await page.mouse.click(12, 400); // next to the dialog
  await expect(page.getByRole("alert")).toContainText("not saved yet"); // nobody has typed anything, but another day is a change, too
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(page.getByRole("group", { name: "Breakfast" })).not.toContainText("Croissant");

  await page.getByRole("radiogroup", { name: "Person" }).getByRole("radio", { name: "Person 1" }).click();
  await page.getByRole("button", { name: "Remove Tofu" }).click();
  await expect(lunch).not.toContainText("Tofu");
  expect(await left()).toBe(400);
});

const patties = {
  name: "Patties", category: "protein", stock_status: "have", default_unit: "g", quantity: 800, package_quantity: 400, pieces_per_package: 4,
  kcal_100g: 200, protein_100g: 16, fat_100g: 10, carbs_100g: 11,
};

test("another product begins with an empty amount and its own unit", async ({ page, request }) => {
  const milk = { ...patties, name: "Milk", default_unit: "ml", quantity: 1000, package_quantity: 1000, pieces_per_package: undefined };
  for (const data of [patties, milk]) await request.post("/api/fridge/products", { data });
  await page.goto("/#macros");
  await page.getByRole("button", { name: "Add food to Lunch" }).click();
  const [amount, packages] = [page.getByLabel("Amount"), page.getByRole("radio", { name: "Packages" })];
  await page.getByRole("radio", { name: "Patties" }).click();
  await packages.click();
  await amount.fill("2");
  await page.getByRole("radio", { name: "Milk" }).click();
  await expect(amount).toHaveValue("");
  await expect(packages).not.toBeChecked();
  await expect(page.getByRole("radio", { name: "ml" })).toBeChecked();
});

test("logs pieces of something that is weighed, and corrects them", async ({ page, request }) => {
  await request.post("/api/fridge/products", { data: patties });
  await page.goto("/#macros");
  await page.getByRole("button", { name: "Add food to Lunch" }).click();
  await page.getByRole("radio", { name: "Patties" }).click();
  const amount = page.getByLabel("Amount");
  await amount.fill("1");
  await page.getByRole("radio", { name: "Packages" }).click();
  await expect(page.getByText("= 400 g, 800 kcal")).toBeVisible();
  await page.getByRole("radio", { name: "Pieces" }).click();
  await amount.fill("2");
  await expect(page.getByText("= 200 g, 400 kcal")).toBeVisible();
  await page.getByRole("button", { name: "Save food" }).click();
  const lunch = page.getByRole("group", { name: "Lunch" });
  await expect(lunch).toContainText("2 pcs (200 g) · C 22 F 20 P 32");

  await page.getByRole("button", { name: "Edit Patties" }).click();
  await expect(amount).toHaveValue("2");
  await amount.fill("3");
  await expect(page.getByText("= 300 g, 600 kcal")).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Kcal" })).toHaveValue("600");
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(lunch).toContainText("3 pcs (300 g)");
  await expect(lunch).toContainText("Typed in · 100% sure");
  const [left] = await (await request.get("/api/fridge/products")).json();
  expect(left.quantity).toBe(500);
});

test("compares both people, changes a goal and looks at another day", async ({ page, request }) => {
  const croissant = { meal: "breakfast", name: "Croissant", macros: { kcal: 230, protein: 5, fat: 12, carbs: 26 } };
  await request.post("/api/macros/diary", { data: { ...croissant, date: "2026-11-05", person: "person2" } });
  await page.clock.setFixedTime(new Date("2026-12-25T12:00:00Z"));
  await page.goto("/#macros");
  await page.getByRole("radio", { name: "Both" }).click();
  await page.getByRole("button", { name: "Previous month" }).click();
  await page.getByRole("button", { name: /^November 5, nothing logged; 230 kcal, under the goal/ }).click();
  await expect(page.getByRole("heading", { name: "Diary · Thursday, Nov 5" })).toBeVisible();
  await expect(page.getByRole("group", { name: "Breakfast" })).toContainText("Person 2 · C 26 F 12 P 5");

  const summary = page.getByRole("group", { name: "Summary of Person 2" });
  await expect(page.getByText("26 g", { exact: true })).toBeVisible(); // carbs, without a goal
  await page.getByRole("button", { name: "Names & goals" }).click();
  const goals = page.getByRole("group", { name: "Goals of Person 2" });
  await goals.getByLabel("Kcal").fill("1,900");
  await goals.getByRole("button", { name: "Save goals" }).click();
  await expect(goals.getByRole("button", { name: "Save goals" })).toBeDisabled();
  await expect(summary).toContainText("230 of 1900 kcal");

  await goals.getByRole("radio", { name: "Carbs, fat and protein" }).click();
  await expect(goals.getByLabel("Kcal")).toBeHidden();
  await goals.getByLabel("Carbs g").fill("200");
  await goals.getByLabel("Fat g").fill("60");
  await goals.getByRole("button", { name: "Save goals" }).click();
  await expect(page.getByRole("alert")).toContainText("Protein g: enter a whole number");
  await goals.getByLabel("Protein g").fill("100");
  await expect(goals).toContainText("That is 1740 kcal a day.");
  await goals.getByRole("button", { name: "Save goals" }).click();
  await expect(summary).toContainText("230 of 1740 kcal");
  await expect(page.getByText("26 / 200 g")).toBeVisible();

  // 0 g is a goal like any other, also after opening the sheet again.
  await goals.getByLabel("Carbs g").fill("0");
  await goals.getByRole("button", { name: "Save goals" }).click();
  await expect(summary).toContainText("230 of 940 kcal");
  await page.reload();
  await page.getByRole("button", { name: "Names & goals" }).click();
  await expect(goals.getByLabel("Carbs g")).toHaveValue("0");
  await expect(goals.getByRole("button", { name: "Save goals" })).toBeDisabled();
  await goals.getByLabel("Carbs g").fill("12.5");
  await goals.getByRole("button", { name: "Save goals" }).click();
  await expect(page.getByRole("alert")).toContainText("Carbs g: enter a whole number");
  await goals.getByLabel("Carbs g").fill("0");
  await goals.getByLabel("Fat g").fill("50");
  await goals.getByRole("button", { name: "Save goals" }).click();
  await expect(goals).toContainText("That is 850 kcal a day.");
  await expect(goals.getByRole("button", { name: "Save goals" })).toBeDisabled();
});

test("asks for the names until it knows both", async ({ page }) => {
  await page.goto("/#macros");
  await page.getByLabel("Name of Person 1").fill("Alex");
  await page.getByLabel("Name of Person 2").fill("alex");
  await page.getByRole("button", { name: "Save names" }).click();
  await expect(page.getByRole("alert")).toContainText("the other person is already called Alex");
  await expect(page.getByRole("group", { name: "Summary of Alex" })).toBeVisible();
  await expect(page.getByLabel("Name of Person 1")).toBeHidden();
  await page.getByLabel("Name of Person 2").fill("Sam");
  await page.getByLabel("Name of Person 2").press("Enter");
  await expect(page.getByText("What are your names?")).toBeHidden();
  await expect(page.getByRole("radiogroup", { name: "Person" }).getByRole("radio", { name: "Sam" })).toBeVisible();

  await page.getByRole("button", { name: "Names & goals" }).click();
  const goals = page.getByRole("group", { name: "Goals of Sam" });
  await goals.getByLabel("Name").fill("Samira");
  await goals.getByRole("button", { name: "Save goals" }).click();
  await expect(page.getByRole("group", { name: "Goals of Samira" })).toBeVisible();
});

test("looks at an old month without changing the streak", async ({ page, request }) => {
  const now = new Date("2026-12-25T12:00:00Z");
  const log = (date: string, name: string, kcal: number) =>
    request.post("/api/macros/diary", { data: { date, person: "person1", meal: "dinner", name, macros: { kcal, protein: 5, fat: 12, carbs: 26 } } });
  await Promise.all(Array.from({ length: 35 }, (_, index) => log(new Date(now.getTime() - index * 86_400_000).toISOString().slice(0, 10), "Stew", 2000)));
  await log("2025-10-15", "Soup", 230);
  await page.clock.setFixedTime(now);
  await page.goto("/#macros");
  const streak = page.getByText("35", { exact: true });
  await expect(streak).toBeVisible();

  for (let month = 0; month < 14; month++) await page.getByRole("button", { name: "Previous month" }).click();
  const old = page.getByRole("button", { name: "October 15, 230 kcal, under the goal" });
  await expect(old).toBeVisible();
  await expect(streak).toBeVisible();
  await old.click();
  await page.getByRole("button", { name: "Remove Soup" }).click(); // too old for emptyKitchen
  await expect(page.getByText("Nothing logged on this day")).toBeVisible();
});

test("says of a recipe that nobody knows its calories, until the fridge does", async ({ page, request }) => {
  const noodles = { name: "Ramen noodles", amount: 200, unit: "g", store_category: "pantry" };
  const steps = [{ title: "Cook noodles", text: "Boil until al dente.", est_timer_sec: 180 }];
  await request.post("/api/recipes", { data: { title: "Miso Ramen", servings: 2, est_total_sec: 1500, steps, ingredients: [noodles] } });
  await page.goto("/#macros");
  await page.getByRole("button", { name: "Add food to Dinner" }).click();
  await page.getByRole("radio", { name: "Recipe" }).click();
  const ramen = page.getByRole("radio", { name: "Miso Ramen" });
  await expect(ramen).toContainText("Nobody knows its calories yet");

  const product = { name: "Ramen noodles", category: "pantry", stock_status: "have", default_unit: "g", kcal_100g: 350, protein_100g: 11, fat_100g: 2, carbs_100g: 70 };
  await request.post("/api/fridge/products", { data: product });
  await expect(ramen).toContainText("Not cooked yet");
  await ramen.click();
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(page.getByRole("group", { name: "Dinner" })).toContainText("350 kcal");
});

test("shows fiber only in the details, and knows it from what is unknown", async ({ page, request }) => {
  const product = { category: "bakery", stock_status: "have", default_unit: "g", kcal_100g: 200, protein_100g: 8, fat_100g: 2, carbs_100g: 40 };
  await request.post("/api/fridge/products", { data: { ...product, name: "Rye bread", fiber_100g: 9, fiber_source: "estimate" } });
  await page.goto("/#fridge");
  await expect(page.getByRole("group", { name: "Rye bread" })).toContainText("200 kcal · P 8 F 2 C 40");
  await expect(page.getByText(/fiber/i)).toHaveCount(0);
  await page.getByRole("button", { name: "Edit Rye bread" }).click();
  const field = page.getByRole("textbox", { name: "Fiber" });
  await expect(field).toHaveValue("9");
  await expect(page.getByText("fiber estimated")).toBeVisible();
  await field.fill("8,5");
  await expect(page.getByText("fiber estimated")).toBeHidden();
  await page.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("button", { name: "Save product" })).toBeHidden();
  const [bread] = (await (await request.get("/api/fridge/products")).json()) as { id: number; fiber_100g: number; fiber_source: string }[];
  expect(bread).toMatchObject({ fiber_100g: 8.5, fiber_source: "manual" });

  const date = new Date().toLocaleDateString("sv");
  await request.post("/api/macros/diary", { data: { date, person: "person1", meal: "lunch", product_id: bread?.id, amount: 200 } });
  await page.goto("/#macros");
  await expect(page.getByRole("button", { name: "Edit Rye bread" })).toContainText("C 80 F 4 P 16");
  await expect(page.getByText(/fiber/i)).toHaveCount(0);
  await page.getByRole("button", { name: "Edit Rye bread" }).click();
  const fiber = page.getByRole("textbox", { name: "Fiber g" });
  await expect(fiber).toHaveValue("17");
  await page.getByRole("button", { name: "Close", exact: true }).click();

  await page.getByRole("button", { name: "Add food to Snacks" }).click();
  await page.getByRole("radio", { name: "By hand" }).click();
  await page.getByRole("textbox", { name: "Food name" }).fill("Cookie");
  await page.getByRole("textbox", { name: "Kcal" }).fill("150");
  await page.getByRole("button", { name: "Save food" }).click();
  const cookie = page.getByRole("button", { name: "Edit Cookie" });
  for (const [before, after] of [["", "0"], ["0", "1"], ["1", "1"]] as const) {
    await cookie.click();
    await expect(fiber).toHaveValue(before); // empty means that nobody knows it, and 0 that it has none
    await fiber.fill(after);
    await page.getByRole("button", { name: "Save food" }).click();
    await expect(fiber).toBeHidden();
    await page.reload(); // the form keeps the values that it was opened with
  }
});
