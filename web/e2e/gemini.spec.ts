import { expect, test } from "@playwright/test";

import { choose, emptyKitchen } from "./kitchen";

test.afterEach(({ request }) => emptyKitchen(request));

test("creates a recipe from a wish, answers questions and copies the prompt", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/#cook");
  await page.getByLabel("What do you want to cook?").fill("ramen with tofu");
  await page.getByRole("button", { name: "Create recipe" }).click();
  await expect(page.getByRole("heading", { name: "Tofu Ramen" })).toBeVisible();

  await choose(page, "Copy prompt");
  await expect(page.getByRole("alert")).toContainText("Copied");
  const copied = () => page.evaluate(() => navigator.clipboard.readText());
  expect(await copied()).toContain("Recipe: Tofu Ramen (2 servings)");

  // The prompt has the time that is left at the tap, not when the page was loaded.
  await page.getByRole("button", { name: "Start cooking" }).click();
  const broth = page.getByRole("group", { name: "Step 1" });
  await broth.getByRole("button", { name: "Start timer" }).click();
  await expect(broth.getByRole("timer")).toHaveText(/^04:5[0-7]$/);
  await choose(page, "Copy prompt");
  await expect.poll(copied).toMatch(/timer running, 29[0-7] seconds left/);

  await page.getByRole("button", { name: "Ask Gemini" }).click();
  await page.getByRole("button", { name: "How do I know it is done?" }).click();
  await expect(page.getByRole("log")).toContainText("You asked: How do I know it is done?");
  await page.getByLabel("Your question").fill("Too spicy?");
  await page.getByLabel("Your question").press("Enter");
  await expect(page.getByRole("log")).toContainText("You asked: Too spicy?");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("log")).toBeHidden();

  page.on("dialog", (dialog) => dialog.accept());
  await choose(page, "Stop cooking");
  await page.getByRole("button", { name: "Delete recipe" }).click();
  await expect(page.getByText("No recipes yet")).toBeVisible();
});

test("chooses the language of the kitchen", async ({ page }) => {
  await page.goto("/");
  const button = page.getByRole("button", { name: "Language of the kitchen" });
  await expect(button).toHaveAccessibleName(/English$/);
  await button.click();
  await page.getByRole("radio", { name: "Deutsch" }).click();
  await expect(page.getByRole("radio", { name: "Deutsch" })).toBeChecked();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await expect(button).toHaveAccessibleName(/Deutsch$/);
  await page.reload();
  await expect(button).toHaveAccessibleName(/Deutsch$/);
  await page.setViewportSize({ width: 390, height: 780 }); // the top bar of a phone is full
  await expect(button).toBeHidden();
  await page.getByRole("tab", { name: "Cook" }).click();
  await expect(button).toBeVisible();
});

test("chooses what the assistant is called", async ({ page, request }) => {
  await page.goto("/#cook");
  await expect(page.getByRole("switch", { name: "Assistant Jay" })).toBeVisible();
  await page.getByRole("button", { name: "Language of the kitchen" }).click();
  const name = page.getByRole("textbox", { name: "Name of the assistant" });
  await expect(name).toHaveValue("Jay");
  await expect(page.getByRole("button", { name: "Save the name" })).toBeDisabled();
  await name.fill("Max");
  await page.getByRole("button", { name: "Save the name" }).click();
  await expect(page.getByText("“Max, …” always reaches the assistant")).toBeVisible();
  await expect(page.getByRole("switch", { name: "Assistant Max", includeHidden: true })).toBeAttached();
  await request.put("/api/settings", { data: { language: "en", assistant_name: "Jay" } });
});

test("says why the language is missing", async ({ page }) => {
  await page.route("**/api/settings", (route) => route.fulfill({ status: 503, json: { detail: "The kitchen is closed" } }));
  await page.goto("/#cook");
  await page.getByRole("button", { name: "Language of the kitchen" }).click();
  await expect(page.getByText("Could not load the language: The kitchen is closed")).toBeVisible();
});

test("shows errors on top of the chat", async ({ page, request }) => {
  const created = await request.post("/api/recipes/generate", { data: { wish: "ramen with tofu" } });
  const { id } = (await created.json()) as { id: number };
  await page.route("**/api/recipes/*/ask", (route) => route.fulfill({ status: 503, json: { detail: "Gemini is overloaded" } }));
  await page.goto(`/#cook/${id}`);
  await choose(page, "Ask Gemini");
  await page.getByRole("button", { name: "What can I use instead?" }).click();
  const alert = page.getByRole("alert");
  await expect(alert).toHaveText("Gemini is overloaded");
  // Text and visibility checks do not notice when the dialog covers the message.
  const uncovered = await alert.evaluate((element) => {
    const { x, y, width, height } = element.getBoundingClientRect();
    return element.contains(document.elementFromPoint(x + width / 2, y + height / 2));
  });
  expect(uncovered).toBe(true);
  await expect(page.getByLabel("Your question")).toHaveValue("What can I use instead?");
  await request.delete(`/api/recipes/${id}`);
});
