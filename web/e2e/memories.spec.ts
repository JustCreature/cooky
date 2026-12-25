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

  await page.getByRole("button", { name: "All memories" }).click();
  const chooser = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: "Add photo" }).click();
  await (await chooser).setFiles("e2e/camera.jpg");
  const memories = page.getByRole("dialog", { name: "Memories" });
  await expect(memories).toContainText("A menu at the sea");
  await expect(memories).toContainText("June 1, 2018"); // the camera wrote it into the photo
  await expect(memories.locator("img")).toBeVisible();
  await page.getByRole("button", { name: "Close", exact: true }).click();

  page.on("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "All memories" }).click();
  await page.getByRole("button", { name: "Delete memory: The goose burned" }).click();
  await page.getByRole("button", { name: "Delete memory: A menu at the sea" }).click();
  await expect(page.getByText("No memories yet")).toBeVisible();
});
