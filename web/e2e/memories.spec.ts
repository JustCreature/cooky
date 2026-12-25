import { expect, test } from "@playwright/test";

import { emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));

test("tells a memory of the day", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByText("one of them comes back every day")).toBeVisible();
  await page.getByRole("button", { name: "All memories" }).click();
  await page.getByLabel("New memory").fill("The goose burned");
  await page.getByLabel("Date").fill("2021-12-25");
  await page.getByRole("button", { name: "Save memory" }).dblclick(); // an impatient second tap must not save it twice
  await expect(page.getByRole("dialog", { name: "Memories" })).toContainText("December 25, 2021");
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await expect(page.getByText("Remember the goose?")).toBeVisible();

  page.on("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "All memories" }).click();
  await page.getByRole("button", { name: "Delete memory: The goose burned" }).click();
  await expect(page.getByText("No memories yet")).toBeVisible();
});
