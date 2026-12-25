import { expect, test } from "@playwright/test";

import { emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

test("adds a product, filters it and runs out of it", async ({ page }) => {
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: "New product" });
  await form.getByLabel("Product name").fill("Free-range eggs");
  await form.getByRole("radio", { name: "Protein" }).click();
  await form.getByRole("radio", { name: "Pieces" }).click();
  await form.getByLabel("Kcal").fill("155");
  await form.getByLabel("Protein", { exact: true }).last().fill("12,6");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("alert")).toContainText("how much one piece weighs");
  await form.getByLabel("Grams per piece").fill("60g");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("alert")).toContainText("Grams per piece: “60g” is not a number");
  await form.getByLabel("Grams per piece").fill("60");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();

  const eggs = page.getByRole("group", { name: "Free-range eggs" });
  await expect(eggs).toContainText("155 kcal · P 12.6 F 0 C 0");
  await eggs.getByRole("radio", { name: "Out" }).click();
  await page.getByRole("radiogroup", { name: "Filter by stock" }).getByRole("radio", { name: "Have" }).click();
  await expect(eggs).toBeHidden();
  await page.getByRole("radiogroup", { name: "Filter by stock" }).getByRole("radio", { name: "Out" }).click();

  // Buying it again restocks the fridge.
  await eggs.getByRole("button", { name: "Put Free-range eggs on the shopping list" }).click();
  await page.getByRole("checkbox", { name: "Free-range eggs" }).click();
  await expect(eggs).toBeHidden(); // no longer "Out"
  await page.getByRole("radio", { name: "All" }).first().click();
  await expect(eggs.getByRole("radio", { name: "Have" })).toBeChecked();

  await page.getByRole("button", { name: "Clear bought items" }).click();
  await expect(page.getByText("Nothing to buy")).toBeVisible();
  page.on("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "Edit Free-range eggs" }).click();
  await page.getByRole("button", { name: "Delete product" }).click();
  await expect(eggs).toBeHidden();
});

test("something new from the shopping list lands in the fridge", async ({ page }) => {
  await page.goto("/#fridge");
  await page.getByLabel("New shopping item").fill("Miso paste");
  await page.getByLabel("New shopping item").press("Enter");
  await page.getByRole("checkbox", { name: "Miso paste" }).click();
  await expect(page.getByRole("group", { name: "Miso paste" })).toContainText("Add nutrition");
});
