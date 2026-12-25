import { expect, test } from "@playwright/test";

import { emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

test("sorts the shopping list in walking order", async ({ page, request }) => {
  for (const name of ["Cheese", "Candles"]) await request.post("/api/shopping", { data: { name } });
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Supermarkets" }).click();
  await page.getByLabel("New supermarket").fill("REWE");
  await page.getByRole("button", { name: "Add supermarket" }).click();
  await page.getByLabel("Next aisle").fill("Fruit");
  await page.getByRole("button", { name: "Add aisle", exact: true }).click();
  await expect(page.getByRole("button", { name: "Delete Fruit" })).toBeVisible();
  const chooser = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: "Add aisle photo" }).click();
  await (await chooser).setFiles("e2e/barcode.png");
  await page.getByRole("button", { name: "Visit Dairy earlier" }).click();
  await expect(page.getByRole("button", { name: "Visit Dairy earlier" })).toBeDisabled();
  await page.getByRole("button", { name: "Close", exact: true }).click();

  await page.getByRole("radio", { name: "REWE" }).click();
  await expect(page.getByRole("group", { name: "Dairy" })).toContainText("Cheese");
  await expect(page.getByRole("group", { name: "Somewhere else" })).toContainText("Candles");
  await page.getByRole("checkbox", { name: "Cheese" }).click();
  await expect(page.getByRole("group", { name: "Dairy" })).toHaveCount(0);
  await expect(page.getByRole("checkbox", { name: "Cheese" })).toBeChecked();
  await page.reload(); // this screen remembers the store
  await expect(page.getByRole("radio", { name: "REWE" })).toBeChecked();
});
