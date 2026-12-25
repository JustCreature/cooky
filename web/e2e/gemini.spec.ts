import { expect, test } from "@playwright/test";

test("creates a recipe from a wish, answers questions and copies the prompt", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/#cook");
  await page.getByLabel("What do you want to cook?").fill("ramen with tofu");
  await page.getByRole("button", { name: "Create recipe" }).click();
  await expect(page.getByRole("heading", { name: "Tofu Ramen" })).toBeVisible();

  await page.getByRole("button", { name: "Copy prompt" }).click();
  await expect(page.getByRole("alert")).toContainText("Copied");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain("Recipe: Tofu Ramen (2 servings)");

  await page.getByRole("button", { name: "Ask Gemini" }).click();
  await page.getByRole("button", { name: "How do I know it is done?" }).click();
  await expect(page.getByRole("log")).toContainText("You asked: How do I know it is done?");
  await page.getByLabel("Your question").fill("Too spicy?");
  await page.getByLabel("Your question").press("Enter");
  await expect(page.getByRole("log")).toContainText("You asked: Too spicy?");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("log")).toBeHidden();

  page.on("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "Delete recipe" }).click();
  await expect(page.getByText("No recipes yet")).toBeVisible();
});
