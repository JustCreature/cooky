import { expect, test } from "@playwright/test";

import { emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

test("logs food from the fridge and by hand, and removes it", async ({ page, request }) => {
  const tofu = { name: "Tofu", category: "protein", stock_status: "have", default_unit: "g", kcal_100g: 144, protein_100g: 15, fat_100g: 8, carbs_100g: 2 };
  await request.post("/api/fridge/products", { data: tofu });
  await page.goto("/#macros");
  const summary = page.getByRole("group", { name: "Summary of You" });
  await expect(summary).toContainText("2000 kcal left");

  await page.getByRole("button", { name: "Add food to Lunch" }).click();
  await page.getByRole("radio", { name: "Tofu" }).click();
  await page.getByLabel("Amount").fill("250");
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(summary).toContainText("1640 kcal left");
  const lunch = page.getByRole("group", { name: "Lunch" });
  await expect(lunch).toContainText("250 g · C 5 F 20 P 38");

  await page.getByRole("button", { name: "Add food to Snacks" }).click();
  await page.getByRole("radio", { name: "By hand" }).click();
  await page.getByLabel("Food name").fill("Croissant");
  await page.getByRole("textbox", { name: "Kcal" }).fill("2000");
  await page.getByRole("button", { name: "Save food" }).click();
  await expect(summary).toContainText("360 kcal over");
  await expect(page.getByRole("button", { name: /2360 kcal, over the goal/ })).toBeVisible();

  await page.getByRole("button", { name: "Remove Croissant" }).click();
  await expect(summary).toContainText("1640 kcal left");
});

test("compares both people, changes a goal and looks at another day", async ({ page, request }) => {
  const croissant = { meal: "breakfast", name: "Croissant", macros: { kcal: 230, protein: 5, fat: 12, carbs: 26 } };
  await request.post("/api/macros/diary", { data: { ...croissant, date: "2026-11-05", person: "wife" } });
  await page.clock.setFixedTime(new Date("2026-12-25T12:00:00Z"));
  await page.goto("/#macros");
  await page.getByRole("radio", { name: "Both" }).click();
  await page.getByRole("button", { name: "Previous month" }).click();
  await page.getByRole("button", { name: /^November 5, nothing logged; 230 kcal, under the goal/ }).click();
  await expect(page.getByRole("heading", { name: "Diary · Thursday, Nov 5" })).toBeVisible();
  await expect(page.getByRole("group", { name: "Breakfast" })).toContainText("Wife · C 26 F 12 P 5");

  await page.getByRole("button", { name: "Goals" }).click();
  const goals = page.getByRole("group", { name: "Goals of Wife" });
  await goals.getByLabel("Kcal").fill("1900");
  await goals.getByRole("button", { name: "Save goals" }).click();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await expect(page.getByRole("group", { name: "Summary of Wife" })).toContainText("230 of 1900 kcal");
  const original = { kcal: 2000, protein: 120, fat: 65, carbs: 220 };
  await request.put("/api/household/wife", { data: { display_name: "Wife", goals: original } });
});
